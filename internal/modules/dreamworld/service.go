package dreamworld

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// Service 是梦境/南柯的领域入口。
//
// 官方把进行中的梦境人物存 tbl_dream_role、事件存 tbl_dream_record、商店
// 每期次数存 Redis; 本模块把三者合并进角色档 _dreamworld, 与梦境币、
// 梦内呓语 (角色档货币字段) 在同一次 roledata.Update 内落盘。
type Service struct {
	roles    *roledata.Service
	versions *dataver.Counter
	content  *Content
	log      *slog.Logger
	now      func() time.Time
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter, content *Content, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("dreamworld: roledata service is required")
	}
	if eco == nil {
		return nil, errors.New("dreamworld: economy service is required")
	}
	if versions == nil {
		return nil, errors.New("dreamworld: dataver counter is required")
	}
	if content == nil {
		return nil, errors.New("dreamworld: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	// eco 只用于构造期校验: 梦境币/梦内呓语是官方 CurrencyFactory 的
	// userid 绑定货币, 必须与 _dreamworld 在同一次 roledata.Update 内落账,
	// 因此这里不用 economy 的独立 Update 入口 (会拆成两个事务)。
	return &Service{
		roles:    roles,
		versions: versions,
		content:  content,
		log:      log,
		now:      func() time.Time { return time.Now().In(cstZone) },
	}, nil
}

// Content 暴露只读配表, 供测试/组合根使用。
func (s *Service) Content() *Content { return s.content }

// weekStart 返回本地时区本周一 00:00; 官方 initDreamConfig 按周日 23:59:59 过期。
func weekStart(now time.Time) time.Time {
	offset := (int(now.Weekday()) + 6) % 7
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return midnight.AddDate(0, 0, -offset)
}

// currentPeriod 复现官方 period 的单调递增: 每周 +1。
func currentPeriod(now time.Time) int64 {
	anchor, err := time.ParseInLocation("2006-01-02", periodAnchor, now.Location())
	if err != nil {
		anchor = now
	}
	weeks := int64(weekStart(now).Sub(weekStart(anchor)).Hours() / 24 / 7)
	if weeks < 0 {
		weeks = 0
	}
	return weeks + 1
}

// secondsToWeekEnd 是客户端 expired_time 要的剩余秒数 (Helper:sec3timeDsc)。
func secondsToWeekEnd(now time.Time) int64 {
	end := weekStart(now).AddDate(0, 0, 7)
	seconds := int64(end.Sub(now) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}

// DreamGoods 实现 GET /api/v5/get_dream_goods
// (DreamController::getDreamGoods → DreamShop::getDreamGoodsInfo)。
//
// 只有商店期数变化需要落盘重置本期次数; 其余 GET 走只读 Load, 避免每次
// 打开摘梦阁都编码并重写整份角色档。
func (s *Service) DreamGoods(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: listing goods for %q/%d", accountID, userID), err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	now := s.now()
	period := currentPeriod(now)
	if st.Period == period {
		return s.goodsPayload(role, st, now, period), nil
	}
	var data map[string]any
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.resetStage(period)
		data = s.goodsPayload(role, st, now, period)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: listing goods for %q/%d", accountID, userID), err)
	}
	return data, nil
}

func (s *Service) goodsPayload(role *roledata.Role, st *state, now time.Time, period int64) map[string]any {
	menpai := playerMenpai(role)
	rows := s.content.Goods()
	items := make([]any, 0, len(rows))
	for index := range rows {
		row := rows[index]
		left := st.remaining(row, period)
		status := 0
		if left <= 0 {
			status = 1
		} else if row.Menpai != "" && menpai != "" && row.Menpai != menpai {
			// 客户端文案: "你无需兑换你的师门武学"。
			status = 2
		}
		items = append(items, map[string]any{
			"onlyId": row.OnlyID,
			"id":     row.ID,
			"price":  row.Price,
			"number": row.Number,
			"count":  left,
			"state":  status,
		})
	}
	return map[string]any{
		"period":       period,
		"expired_time": secondsToWeekEnd(now),
		"dreamYiYu":    role.Currency("dreamYiYu"),
		"list":         items,
	}
}

// BuyDreamGoods 实现 POST /api/v5/buy_dream_goods
// (DreamController::buyDreamGoods → DreamShop::buyDreamGoods)。
func (s *Service) BuyDreamGoods(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	rawOnly, hasOnly := params["onlyId"]
	rawPeriod, hasPeriod := params["period"]
	if !hasOnly || !hasPeriod {
		return nil, fail(codeBusiness, "参数错误")
	}
	onlyID := number(rawOnly)
	clientPeriod := number(rawPeriod)
	if onlyID <= 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	transID := strings.TrimSpace(text(params["trans_id"]))
	claimKey := ""
	if transID != "" {
		claimKey = "buy:" + transID
	}

	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if claimKey != "" {
			if cached, ok := claimPayload(st.Claims, claimKey); ok {
				data = cached
				return nil
			}
		}
		now := s.now()
		period := currentPeriod(now)
		st.resetStage(period)
		if clientPeriod != period {
			return fail(codeExpired, "商品已过期")
		}
		row, ok := s.content.Good(onlyID)
		if !ok {
			return fail(codeBusiness, "商品不存在")
		}
		left := st.remaining(*row, period)
		if left <= 0 {
			return fail(codeBusiness, "已达上限，无法兑换")
		}
		if row.Type == 2 {
			menpai := playerMenpai(role)
			if row.Menpai != "" && menpai != "" && row.Menpai != menpai {
				return fail(codeBusiness, "少侠还未有资格兑换本门武学")
			}
			if st.OwnedSkills[row.ID] > 0 {
				return fail(codeBusiness, "少侠已拥有该武功，无需再次兑换")
			}
		}
		if role.Currency("dreamYiYu") < row.Price {
			return fail(codeBusiness, "梦内呓语不足，无法兑换！")
		}
		balance, err := role.SpendCurrency("dreamYiYu", row.Price)
		if err != nil {
			return fail(codeBusiness, "梦内呓语不足，无法兑换！")
		}
		st.recordPurchase(*row, period)
		if row.Type == 2 {
			st.OwnedSkills[row.ID] = 1
		}
		remaining := st.remaining(*row, period)
		data = map[string]any{
			"dreamYiYu": balance,
			"cost":      row.Price,
			"number":    row.Number,
			"onlyId":    row.OnlyID,
			"count":     remaining,
		}
		if claimKey != "" {
			putClaim(st.Claims, claimKey, data, now)
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: buying %d for %q/%d", onlyID, accountID, userID), err)
	}
	return data, nil
}

// DreamRole 实现 GET /api/v5/get_dream_role (DreamController::getDreamRole)。
// data 本身就是梦境人物整表; 没有/超过 3 天时按官方回 errcode 2。
func (s *Service) DreamRole(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: reading dream role for %q/%d", accountID, userID), err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if st.activeDream(now) {
		return copyObject(st.Dream.Attr), nil
	}
	// 只有确实有到期存档时才需要写回清理结果。
	if len(st.Dream.Attr) > 0 {
		err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
			st, err := loadState(role)
			if err != nil {
				return err
			}
			if len(st.Dream.Attr) > 0 && !st.activeDream(now) {
				st.expireDream()
				return saveState(role, st)
			}
			return nil
		})
		if err != nil {
			return nil, wrapf(fmt.Sprintf("dreamworld: expiring dream role for %q/%d", accountID, userID), err)
		}
	}
	return nil, fail(codeNoDream, "")
}

// UploadDreamRole 实现 POST /api/v5/upload_dream_role
// (DreamController::uploadDreamRole)。没有进行中梦境时开启新 run 并回 addPijuan。
func (s *Service) UploadDreamRole(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	roleAttr, ok := object(params["roleAttr"])
	if !ok {
		return nil, fail(codeBusiness, "参数错误")
	}
	if len(roleAttr) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		addPijuan := int64(0)
		if !st.activeDream(now) {
			st.Dream.Run++
			// 官方 tbl_dream_role.floortimes 初始即授权第 1 层（角色从
			// cFloor=1/eFloor=1 开始），之后每次 AddFloorTimes +1。
			// 客户端进入第 2 层时才首次调用 dream_floor_complete，此时
			// cFloor=2 被记录后 floortimes 需达到 2 才能通过 CheckFloorRole(2)。
			st.Dream.FloorTimes = 1
			st.Dream.MaxFloor = 1
			st.Dream.LastAdvanceAt = 0
			st.Dream.Records = map[string]int64{}
			st.Dream.Replay = map[string]string{}
			st.resetTalents()
			// 官方事件按 tbl_dream_role.id 归属, 新梦境不会带走上一局待结算事件。
			st.Pending = nil
			addPijuan = pijuanFor(floorOf(roleAttr, dreamMaxFloor))
		}
		st.Dream.Attr = roleAttr
		st.Dream.UpdatedAt = now.Unix()
		data = map[string]any{"addPijuan": addPijuan}
		if err := saveState(role, st); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: uploading dream role for %q/%d", accountID, userID), err)
	}
	return data, nil
}

// UploadFondDreamRole 实现 POST /api/v5/upload_fond_dream_role
// (DreamController::uploadFondDreamRole)。
func (s *Service) UploadFondDreamRole(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	roleAttr, ok := object(params["roleAttr"])
	if !ok || len(roleAttr) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		// 官方 getFondRoleAttr 用本周期开始时间与 status=4 记录的 create_time 比较。
		if st.Fond.Status == 4 && st.Fond.CreatedAt >= weekStart(now).Unix() {
			return fail(codeFondDone, "你近日才观摩过一局棋，先回去消化一下吧。")
		}
		if !st.activeFond(now) {
			st.Fond.Run++
			st.Fond.FloorTimes = 1
			st.Fond.MaxFloor = 1
			st.Fond.LastAdvanceAt = 0
			st.Fond.Records = map[string]int64{}
			st.Fond.Replay = map[string]string{}
			st.Fond.Status = 0
			st.Fond.CreatedAt = now.Unix()
			st.Fond.FinalAt = 0
		}
		st.Fond.Attr = roleAttr
		st.Fond.UpdatedAt = now.Unix()
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: uploading fond dream role for %q/%d", accountID, userID), err)
	}
	return map[string]any{}, nil
}

// Events 实现 GET /api/v5/get_event_record (DreamController::getRecordEvents)。
func (s *Service) Events(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: reading events for %q/%d", accountID, userID), err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	// 官方 getEventInfo 只查当前 status=0 梦境角色名下的事件; 没有进行中
	// 梦境时返回空列表和完整余额。
	if len(st.Dream.Attr) == 0 {
		return map[string]any{
			"params": eventParams(nil),
			"point":  role.Currency("dreamCoins"),
		}, nil
	}
	return map[string]any{
		"params": eventParams(st.Pending),
		"point":  role.Currency("dreamCoins") - st.pendingCost(),
	}, nil
}

// UploadEvents 实现 POST /api/v5/upload_event_record
// (DreamController::upRecordEvents)。官方在这里只做余额校验与落库,
// 真正扣币发生在 submitEventRecords (楼层/梦境结算时调用)。
func (s *Service) UploadEvents(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	rows := parseEvents(params["params"])
	if len(rows) > dreamEventBatchLimit {
		return nil, fail(codeBusiness, "参数错误")
	}
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			data = map[string]any{}
			return saveState(role, st)
		}
		now := s.now()
		// 官方 getEventInfo 只查当前 status=0 角色 (rid) 名下的事件；没有
		// 进行中梦境时，事件不会被任何请求读到，也不占用梦境币余额。
		active := st.activeDream(now)
		point := role.Currency("dreamCoins")
		if active {
			point -= st.pendingCost()
		}
		// 按 (type,id,count) 对待结算事件去重：网络重试/重复上报不会重复占用
		// 梦境币或重复解锁天赋（G7-502）。
		pendingKey := func(row eventRow) string {
			return fmt.Sprintf("%s|%d|%d", row.Type, row.ID, row.Count)
		}
		seen := make(map[string]struct{}, len(st.Pending))
		if active {
			for _, row := range st.Pending {
				seen[pendingKey(row)] = struct{}{}
			}
		}
		fresh := make([]eventRow, 0, len(rows))
		for _, row := range rows {
			key := pendingKey(row)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			fresh = append(fresh, row)
		}
		cost := eventCost(fresh)
		if cost == math.MaxInt64 || cost > point {
			return fail(codeBusiness, "梦境币不足")
		}
		if active && len(st.Pending)+len(fresh) > dreamPendingLimit {
			return fail(codeBusiness, "参数错误")
		}
		if active {
			for index := range fresh {
				fresh[index].At = now.Unix()
				st.Pending = append(st.Pending, fresh[index])
			}
			st.recordTalents(fresh)
		}
		data = map[string]any{"params": eventParams(rows)}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: uploading events for %q/%d", accountID, userID), err)
	}
	return data, nil
}

// floorAdvanceInterval 是相邻楼层推进的最短间隔（秒）。
// 官方 PHP 只做 floortimes+1，没有楼层顺序/节流校验；这里在不改变官方
// 结算语义的前提下阻止"一次上报 1..40 层"直接伪造结算授权。
const floorAdvanceInterval int64 = 1

// checkFloorAdvance 校验客户端上报的新楼层必须是下一层，且相邻推进至少间隔 1 秒。
// floor <= maxFloor 的历史楼层由 Records 去重，这里放行以兼容重传。
func checkFloorAdvance(floor, maxFloor, lastAdvanceAt, now int64) error {
	if floor > maxFloor+1 {
		return fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	if floor > maxFloor && lastAdvanceAt > 0 && now-lastAdvanceAt < floorAdvanceInterval {
		return fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	return nil
}

// FloorComplete 实现 POST /api/v5/dream_floor_complete
// (DreamController::UpdateRewardFs; 官方每次调用都会结算待处理事件并 +floortimes)。
func (s *Service) FloorComplete(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	roleAttr, ok := object(params["roleAttr"])
	if !ok || len(roleAttr) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		if !st.activeDream(now) {
			return fail(codeBusiness, "上传梦境角色信息失败！")
		}
		floor := floorOf(roleAttr, dreamMaxFloor)
		key := fmt.Sprintf("%d:%d", st.Dream.Run, floor)
		if st.Dream.Records[key] > 0 {
			// HTTP 重试/客户端重复上传: 原样回放, 不再 +floortimes、不再结算事件。
			// 但官方 AddFloorTimes 每次都会把最新 roleAttr 写入存档，因此回放
			// 路径也要保存本次上传的 roleAttr（同层补传属性不得丢失）。
			st.Dream.Attr = roleAttr
			st.Dream.UpdatedAt = now.Unix()
			if cached := decodeStored(st.Dream.Replay[key]); cached != nil {
				data = cached
				return saveState(role, st)
			}
			data = map[string]any{
				"roleAttr":   []any{},
				"eventsInfo": eventParams(nil),
				"addPijuan":  pijuanFor(floor),
			}
			return saveState(role, st)
		}
		if err := checkFloorAdvance(floor, st.Dream.MaxFloor, st.Dream.LastAdvanceAt, now.Unix()); err != nil {
			return err
		}
		settled, err := st.settleEvents(role)
		if err != nil {
			return err
		}
		st.Dream.Attr = roleAttr
		st.Dream.FloorTimes++
		if floor > st.Dream.MaxFloor {
			st.Dream.MaxFloor = floor
			st.Dream.LastAdvanceAt = now.Unix()
		}
		st.Dream.Records[key] = 1
		st.Dream.UpdatedAt = now.Unix()
		data = map[string]any{
			"roleAttr":   []any{},
			"eventsInfo": eventParams(settled),
			"addPijuan":  pijuanFor(floor),
		}
		storeMap(st.Dream.Replay, key, data)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: completing floor for %q/%d", accountID, userID), err)
	}
	return data, nil
}

// FondFloorComplete 实现 POST /api/v5/fond_dream_floor_complete
// (DreamController::UpdateRewardFondFs; 官方不结算事件、不返 addPijuan)。
func (s *Service) FondFloorComplete(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	roleAttr, ok := object(params["roleAttr"])
	if !ok || len(roleAttr) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		if !st.activeFond(now) {
			return fail(codeBusiness, "上传梦境角色信息失败！")
		}
		floor := floorOf(roleAttr, s.content.MaxFloor(true, number(roleAttr["chessType"])))
		key := fmt.Sprintf("%d:%d", st.Fond.Run, floor)
		if st.Fond.Records[key] > 0 {
			st.Fond.Attr = roleAttr
			st.Fond.UpdatedAt = now.Unix()
			if cached := decodeStored(st.Fond.Replay[key]); cached != nil {
				data = cached
				return saveState(role, st)
			}
			data = map[string]any{"roleAttr": []any{}}
			return saveState(role, st)
		}
		if err := checkFloorAdvance(floor, st.Fond.MaxFloor, st.Fond.LastAdvanceAt, now.Unix()); err != nil {
			return err
		}
		st.Fond.Attr = roleAttr
		st.Fond.FloorTimes++
		if floor > st.Fond.MaxFloor {
			st.Fond.MaxFloor = floor
			st.Fond.LastAdvanceAt = now.Unix()
		}
		st.Fond.Records[key] = 1
		st.Fond.UpdatedAt = now.Unix()
		data = map[string]any{"roleAttr": []any{}}
		storeMap(st.Fond.Replay, key, data)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: completing fond floor for %q/%d", accountID, userID), err)
	}
	return data, nil
}

// Settlement 实现 POST /api/v5/dreamworld_complete
// (DreamController::settlementDream)。eFloor 必须已由楼层结算授权,
// 否则官方按作弊回 errcode -2 并废弃本次梦境。
func (s *Service) Settlement(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	roleAttr, ok := object(params["roleAttr"])
	if !ok || len(roleAttr) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	rewardParams, ok := object(params["rewardParams"])
	if !ok {
		return nil, fail(codeBusiness, "参数错误")
	}
	floor := settlementFloor(roleAttr)
	if floor <= 0 {
		return nil, fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	sig := signature(roleAttr, rewardParams)

	var data map[string]any
	cheat := false
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if floor > dreamMaxFloor {
			// 官方 CheckFloorRole 先执行 UPDATE status=3 再回 -2，本次梦境被废弃。
			st.expireDream()
			cheat = true
			return saveState(role, st)
		}
		// 回放键带上 run: 官方每个新梦境是一条新的 tbl_dream_role 记录,
		// 上一局同层同签名的结算结果不能回放到本局, 否则本局既不校验楼层
		// 也不会被清掉。
		claimKey := fmt.Sprintf("dream:%d:%d:%s", st.Dream.Run, floor, sig)
		if _, duplicate := st.Settlements[claimKey]; duplicate {
			// 客户端以 errcode==1 表示"梦境角色信息重复上传"并按幂等处理；
			// 不再回放 reward（否则会二次弹结算并把 loc_attrTab 经验重复加给
			// 角色，G7-452）。同一签名且带 roleAttr 才走到这里。
			return fail(codeBusiness, "梦境角色信息重复上传")
		}
		if st.Dream.FloorTimes < floor || st.Dream.MaxFloor < floor {
			// 官方 CheckFloorRole: 标记作弊并废弃本次梦境; 状态先落盘再回 -2。
			st.expireDream()
			cheat = true
			return saveState(role, st)
		}
		now := s.now()
		settled, err := st.settleEvents(role)
		if err != nil {
			return err
		}
		payload := newRewardPayload()
		if exp := s.content.FloorExp(false, floor, 0); exp > 0 {
			payload.LocAttr["1"] = exp
		}
		// 官方 addDreamCoins: 结算时把天赋 "天随人愿" 文案里的额外梦内呓语
		// 记进 net_attrTab[10] 并真正入账 (每日上限 300)。
		bonus := s.content.TalentYiyuBonus(st.unlockedTalentIDs())
		if granted := s.grantCurrency(role, st, "dreamYiYu", bonus, now, true); granted > 0 {
			payload.NetAttr["10"] = granted
		}
		data = map[string]any{
			"eventsInfo": eventParams(settled),
			"reward":     payload.toMap(),
		}
		st.expireDream()
		if floor > st.WakingPoint {
			st.WakingPoint = floor
		}
		if floor > st.MaxFloor {
			st.MaxFloor = floor
		}
		// festival 的醒梦堂读取角色档同名字段 (见 festival/handlers_spend.go)。
		role.SetInt("wakingPoint", st.WakingPoint)
		role.SetInt("maxFloor", st.MaxFloor)
		putClaim(st.Settlements, claimKey, data, now)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: settling dream for %q/%d", accountID, userID), err)
	}
	if cheat {
		return nil, fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	return data, nil
}

// FondSettlement 实现 POST /api/v5/fond_dreamworld_complete
// (DreamController::settlementFondDream)。独立进度, 绝不更新醒梦点数。
func (s *Service) FondSettlement(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	roleAttr, ok := object(params["roleAttr"])
	if !ok || len(roleAttr) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	rewardParams, ok := object(params["rewardParams"])
	if !ok {
		return nil, fail(codeBusiness, "参数错误")
	}
	chessType := normalizeChessType(number(roleAttr["chessType"]))
	maxFloor := s.content.MaxFloor(true, chessType)
	floor := settlementFloor(roleAttr)
	if floor <= 0 {
		return nil, fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	sig := signature(roleAttr, rewardParams)

	var data map[string]any
	cheat := false
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if floor > maxFloor {
			cheat = true
			if st.Fond.Status == 0 && len(st.Fond.Attr) > 0 {
				st.Fond.Attr = nil
				st.Fond.FloorTimes = 0
				st.Fond.MaxFloor = 0
				st.Fond.Records = map[string]int64{}
				st.Fond.Replay = map[string]string{}
				st.Fond.Status = 3
				return saveState(role, st)
			}
			return nil
		}
		claimKey := fmt.Sprintf("fond:%d:%d:%s", st.Fond.Run, floor, sig)
		if _, duplicate := st.Settlements[claimKey]; duplicate {
			// 同梦境界结算：重复请求回 errcode=1（客户端幂等分支），不回放 reward。
			return fail(codeBusiness, "梦境角色信息重复上传")
		}
		if st.Fond.FloorTimes < floor || st.Fond.MaxFloor < floor {
			// 官方 CheckFloorRole(type 2) 的 UPDATE 带 status=0 条件: 已通关的
			// status=4 记录必须原样保留, 否则本周最终奖励锁会被降级绕过。
			cheat = true
			if st.Fond.Status == 0 && len(st.Fond.Attr) > 0 {
				st.Fond.Attr = nil
				st.Fond.FloorTimes = 0
				st.Fond.MaxFloor = 0
				st.Fond.Records = map[string]int64{}
				st.Fond.Replay = map[string]string{}
				st.Fond.Status = 3
				return saveState(role, st)
			}
			return nil
		}
		now := s.now()
		payload := newRewardPayload()
		if exp := s.content.FloorExp(true, floor, chessType); exp > 0 {
			payload.LocAttr["1"] = exp
		}
		// 官方 SettlementFondDreamRecord 在把 is_final==1 转成 status=4 后
		// unset 掉该字段, 回应里只保留奖励桶。
		reward := payload.toMap()
		final := floor >= s.content.FinalFloor(chessType)
		data = map[string]any{"reward": reward}
		st.Fond.Attr = nil
		st.Fond.FloorTimes = 0
		st.Fond.MaxFloor = 0
		st.Fond.Records = map[string]int64{}
		st.Fond.Replay = map[string]string{}
		if final {
			st.Fond.Status = 4
			st.Fond.FinalAt = now.Unix()
		} else {
			st.Fond.Status = 1
		}
		putClaim(st.Settlements, claimKey, data, now)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: settling fond dream for %q/%d", accountID, userID), err)
	}
	if cheat {
		return nil, fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	return data, nil
}

// WebReward 实现 POST /api/v5/get_web_reward (DreamController::getDreamReward)。
// 客户端会重发同一请求时带 trans_id; 同 trans_id 只发一次并原样回放。
func (s *Service) WebReward(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.reward(ctx, accountID, userID, params, false)
}

// FondReward 实现 POST /api/v5/get_fond_dream_reward
// (DreamController::getFondDreamReward); 与 get_web_reward 同参数同内容表。
func (s *Service) FondReward(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.reward(ctx, accountID, userID, params, true)
}

func (s *Service) reward(ctx context.Context, accountID string, userID int64, params map[string]any, fond bool) (map[string]any, error) {
	rawRewardType, hasRewardType := params["rewardType"]
	rewardType := number(rawRewardType)
	if !hasRewardType || rawRewardType == nil || (rewardType != 1 && rewardType != 2 && rewardType != 3 && rewardType != 4) {
		return nil, fail(codeBusiness, "参数错误")
	}
	rewardID := text(params["rewardId"])
	if strings.TrimSpace(rewardID) == "" {
		rewardID = text(params["rewardIds"])
	}
	rewardID = strings.TrimSpace(rewardID)
	if rewardID == "" {
		return nil, fail(codeBusiness, "参数错误")
	}
	roleAttr, ok := object(params["roleAttr"])
	if !ok {
		return nil, fail(codeBusiness, "参数错误")
	}
	if strings.TrimSpace(text(roleAttr["menpaiId"])) == "" ||
		number(roleAttr["lv"]) == 0 || number(roleAttr["qiMax"]) == 0 || number(roleAttr["neiliMax"]) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	transID := strings.TrimSpace(text(params["trans_id"]))
	claimKey := ""
	if transID != "" {
		tag := "dream"
		if fond {
			tag = "fond"
		}
		claimKey = fmt.Sprintf("rw:%s:%s", tag, transID)
	}

	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if claimKey != "" {
			if cached, ok := claimPayload(st.Claims, claimKey); ok {
				data = cached
				return nil
			}
		}
		now := s.now()
		payload := newRewardPayload()
		switch rewardType {
		case 4:
			// 官方 dream_reward_wxrule 不在仓库; 按客户端语义把梦境人物已学武学提升一级。
			skill := skillFromAttr(roleAttr)
			if skill == "" {
				skill = skillFromAttr(role.Doc)
			}
			if skill == "" {
				return fail(codeBusiness, "参数错误")
			}
			payload.Skill = append(payload.Skill, map[string]any{
				"skillType":  30,
				"skillId":    skill,
				"skillValue": 1,
			})
		case 2:
			// rewardId 是楼层; 官方 getDreamAppoint 对超出配置层数的 rid 取最后
			// 一层配置 (不返回空奖励)。
			floor := number(rewardID)
			if floor <= 0 {
				return fail(codeBusiness, "参数错误")
			}
			chessType := normalizeChessType(number(roleAttr["chessType"]))
			maxFloor := s.content.MaxFloor(fond, chessType)
			if maxFloor > 0 && floor > maxFloor {
				floor = maxFloor
			}
			if exp := s.content.FloorExp(fond, floor, chessType); exp > 0 {
				payload.LocAttr["1"] = exp
			}
		default:
			expanded, found := s.content.ExpandReward(rewardID)
			if !found {
				return fail(codeBusiness, "参数错误")
			}
			payload = expanded
		}
		payload.NetAttr = s.grantNetCurrencies(role, st, payload.NetAttr, now, fond)
		data = payload.toMap()
		if claimKey != "" {
			putClaim(st.Claims, claimKey, data, now)
		}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: granting web reward for %q/%d", accountID, userID), err)
	}
	return data, nil
}

// grantNetCurrencies 发放 net_attrTab 里的服务端货币 (7 dreamCoins / 10 dreamYiYu),
// 其余属性不动。返回值是实际发放后的表 (官方 addDreamCoins 同样用实际值替换)。
func (s *Service) grantNetCurrencies(role *roledata.Role, st *state, net map[string]int64, now time.Time, fond bool) map[string]int64 {
	grants := map[string]int64{}
	for _, entry := range []struct {
		key      string
		currency string
	}{{"7", "dreamCoins"}, {"10", "dreamYiYu"}} {
		amount := net[entry.key]
		if amount <= 0 {
			delete(net, entry.key)
			continue
		}
		delete(net, entry.key)
		if granted := s.grantCurrency(role, st, entry.currency, amount, now, !fond); granted > 0 {
			grants[entry.key] = granted
		}
	}
	for key, value := range grants {
		net[key] = value
	}
	return net
}

// grantCurrency 入账并返回实际发放量。enforceDaily=true 复现官方 addDreamCoins
// dtype=1 的每日上限; 南柯奖励走 dtype=2, 官方不套用该上限。
func (s *Service) grantCurrency(role *roledata.Role, st *state, currency string, amount int64, now time.Time, enforceDaily bool) int64 {
	allowed := amount
	if enforceDaily {
		allowed = st.dailyAllow(currency, amount, now)
	}
	if allowed <= 0 {
		return 0
	}
	if _, err := role.AddCurrency(currency, allowed, 0); err != nil {
		s.log.Error("dreamworld: granting currency", "currency", currency, "amount", allowed, "err", err)
		return 0
	}
	if enforceDaily {
		st.recordDaily(currency, allowed)
	}
	return allowed
}

// copyObject 复制角色人物表, 避免应答补 dataVer 时污染存档里的 roleAttr。
func copyObject(source map[string]any) map[string]any {
	out := make(map[string]any, len(source)+1)
	for key, value := range source {
		out[key] = value
	}
	return out
}

// decodeStored 解出之前原样存下的应答 JSON。
func decodeStored(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil
	}
	return payload
}

// storeMap 把应答原样存成 JSON, 供重试回放。
func storeMap(target map[string]string, key string, payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	target[key] = string(raw)
	if len(target) <= 200 {
		return
	}
	for candidate := range target {
		if candidate != key {
			delete(target, candidate)
			return
		}
	}
}

// cstZone 统一使用官方 UTC+8 时区做日切（G7-512）。
var cstZone = time.FixedZone("CST", 8*3600)
