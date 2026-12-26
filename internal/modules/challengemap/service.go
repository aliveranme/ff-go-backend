package challengemap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// itemResources 是 rsesources 里其实是服务端物品而非钱包币种的 id。
// 客户端 items_currency 把养真丹登记为物品 ygpill; 其余 rsesources
// (amartial/dmartial/ningshendan/...) 都在 wallet 币种表里。
var itemResources = map[string]struct{}{"ygpill": {}}

// Service 是挑战副本的领域入口。
//
// 官方把"进行中副本"放在 Redis hash、把次数放在 Redis、把领奖记录放在
// tbl_incident_log; 本服把三者在角色档的 _challengemap 里合并成一个状态,
// 与物品/货币在同一次 roledata.Update 内落盘。轶闻值沿用 gm 模块的
// _anecdote 字段, 货币/物品发放走 economy。
type Service struct {
	roles    *roledata.Service
	economy  *economy.Service
	versions *dataver.Counter
	content  *Content
	log      *slog.Logger
	now      func() time.Time
	mailer   Mailer

	// awardMu 串行化领奖: 角色档的 pending 闸门在 Update 内检查,
	// 而货币/物品发放是另一组账, 不能靠 roledata 的 per-role 锁覆盖。
	awardMu sync.Mutex
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter, content *Content, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("challengemap: roledata service is required")
	}
	if eco == nil {
		return nil, errors.New("challengemap: economy service is required")
	}
	if versions == nil {
		return nil, errors.New("challengemap: dataver counter is required")
	}
	if content == nil {
		return nil, errors.New("challengemap: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:    roles,
		economy:  eco,
		versions: versions,
		content:  content,
		log:      log,
		now:      time.Now,
	}, nil
}

// Anecdote 实现 GET /api/v5/get_user_anecdote。
// 跨游戏日 (05:00) 时补满; 无 _anecdote 字段的新角色按满值处理。
func (s *Service) Anecdote(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		value := loadAnecdote(role, s.now())
		saveAnecdote(role, value)
		data = map[string]any{"number": value.Number, "max_number": value.Max}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("challengemap: reading anecdote for %q/%d: %w", accountID, userID, err)
	}
	return data, nil
}

// Enter 实现 POST /api/v5/challengemap_enter。
// 官方只在真正扣料 (confirm_consume) 时写进入记录, enter 本身是只读查询。
func (s *Service) Enter(ctx context.Context, accountID string, userID int64, mapID string) (map[string]any, error) {
	role, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	def, ok := s.content.Map(mapID)
	if !ok {
		return nil, fail("配置参数错误")
	}
	now := s.now()
	if err := s.checkFestivalEntry(def, st, now); err != nil {
		return nil, err
	}
	anecdote := loadAnecdote(role, now)
	// 轶闻值是入场门槛；ExpendItem 含奇闻札记(challengelv*)时允许札记入场不扣点。
	if def.Strain > 0 && !def.NotebookConfigured() && anecdote.Number < def.Strain {
		return nil, fail(fmt.Sprintf("轶闻值不足（需要 %d，当前 %d）", def.Strain, anecdote.Number))
	}
	return map[string]any{
		"anecdote":     anecdote.Number,
		"consume_map":  def.ExpendPayload(),
		"anecdote_num": def.Strain,
		"map_id":       def.ID,
		"level":        def.Level,
		"sign":         def.SignPayload(),
	}, nil
}

// checkFestivalEntry 复现官方 enterChallengeMap 里的活动副本限制。
func (s *Service) checkFestivalEntry(def *mapDef, st *state, now time.Time) error {
	if def.Type != 2 {
		return nil
	}
	if start, ok := parseWindowsTime(def.StartTime); ok && now.Before(start) {
		return fail("该调查时间尚未开启，无法进行调查")
	}
	if end, ok := parseWindowsTime(def.EndTime); ok && now.After(end) {
		return fail("该调查时间已经结束，无法进行调查")
	}
	if def.Activity >= 0 && st.Total[def.ID] >= def.Activity {
		return fail("已达到最大调查次数，进入失败")
	}
	if def.Daily >= 0 && st.dailyCount(def.ID, now) >= def.Daily {
		return fail("已达到本日最大调查次数，进入失败")
	}
	if previous, ok := s.content.PreviousFestival(def); ok && st.Total[previous] <= 0 {
		return fail("请先通关上一个剧情，才能开始调查本剧情")
	}
	// 官方两条写死的临时进入条件。
	switch def.ID {
	case "hdfb1906":
		if st.Total["hdfb1903"] <= 0 {
			return fail("当前进入条件不符合，请准备充足后再次进行调查")
		}
	case "hdfb1907":
		if st.Total["hdfb1905"] <= 0 {
			return fail("当前进入条件不符合，请准备充足后再次进行调查")
		}
	}
	return nil
}

// ConfirmConsume 实现 POST /api/v5/challengemap_confirm_consume。
//
// 官方在这里扣轶闻、写进入记录; 客户端上报的 consume_map 只进入审计记录,
// 因为客户端背包在本服是本地账。重复 confirm 视为响应丢失后的重试,
// 不再二次扣费 (官方没有该保护, 会在重试时重复扣点)。
func (s *Service) ConfirmConsume(ctx context.Context, accountID string, userID int64, mapID string, consume []consumeItem) (map[string]any, error) {
	def, ok := s.content.Map(mapID)
	if !ok {
		return nil, fail("配置参数错误")
	}
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		anecdote := loadAnecdote(role, s.now())

		// 同一张图已确认过且仍在进行中: 幂等重试（含札记免扣的 attempt）。
		if st.CurrentMap == mapID && st.Attempt.MapID == mapID {
			data = map[string]any{
				"map_id":      mapID,
				"consume_map": consumePayload(consume),
				"anecdote":    anecdote.Number,
				"msg":         "",
			}
			return nil
		}

		charged := false
		if def.Strain > 0 && !def.NotebookBypass(consume) {
			if anecdote.Number < def.Strain {
				return fail(fmt.Sprintf("当前所需消耗轶闻不足%d，无法开始", def.Strain))
			}
			anecdote.Number -= def.Strain
			charged = true
		}
		saveAnecdote(role, anecdote)
		st.CurrentMap = mapID
		st.Attempt = attempt{MapID: mapID, Strain: def.Strain, Charged: charged}
		st.Entered[mapID]++
		st.Consumed[mapID] = consumeMap(consume)
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"map_id":      mapID,
			"consume_map": consumePayload(consume),
			"anecdote":    anecdote.Number,
			"msg":         "",
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("challengemap: confirming entry into %q for %q/%d: %w", mapID, accountID, userID, err)
	}
	return data, nil
}

// Finish 实现 POST /api/v5/challengemap_finish。
//
// finish_type 1 正常结算: 必须有进行中的进入记录;
// finish_type 2 匆匆了事: 必须有历史通关、不得有进行中副本、type 3 不允许。
// 官方在 award 时才扣匆匆了事的轶闻, 这里保持一致。
func (s *Service) Finish(ctx context.Context, accountID string, userID int64, mapID string, finishType int64) (map[string]any, error) {
	def, ok := s.content.Map(mapID)
	if !ok {
		return nil, fail("配置参数错误")
	}
	if def.Type == 3 && finishType == 2 {
		return nil, fail("非法请求")
	}
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		if finishType == 2 {
			if s.inNonSweepTime(def, now) {
				return fail("目前活动期间不可使用匆匆了事")
			}
			if st.CurrentMap != "" {
				return fail("当前还有副本未探索完成，无法匆匆了事")
			}
			if !st.cleared(mapID) {
				return fail("该难度还没通关，不能匆匆了事")
			}
		} else if st.CurrentMap != mapID {
			return fail("非法请求")
		}
		awardID := def.AwardID
		if finishType == 2 {
			awardID = def.CleanID
			if awardID == "" {
				awardID = def.AwardID
			}
		}
		// 正常通关返还本次真正扣过的轶闻值（札记入场 Charged=false 不返）；
		// 匆匆了事没有经过 confirm_consume，不能凭空返点。
		anecdote := loadAnecdote(role, now)
		if finishType == 1 && st.Attempt.MapID == mapID && st.Attempt.Charged && st.Attempt.Strain > 0 {
			anecdote.Number += st.Attempt.Strain
			if anecdote.Number > anecdote.Max {
				anecdote.Number = anecdote.Max
			}
			saveAnecdote(role, anecdote)
			st.Attempt = attempt{}
		}
		st.Pending = pendingAward{MapID: mapID, FinishType: finishType, AwardID: awardID}
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"award_id":        awardID,
			"map_id":          mapID,
			"finish_type":     finishType,
			"anecdote":        anecdote.Number,
			"currencyVersion": s.versions.Next(),
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("challengemap: finishing %q for %q/%d: %w", mapID, accountID, userID, err)
	}
	return data, nil
}

// Award 实现 POST /api/v5/challengemap_award。
//
// 发放规则: 官方用客户端上报的 award_list 记录本地物品, 服务端资源
// (rsesources) 才是服务端发放的货币/物品。本服不信任上行的物品列表,
// 只把它擦干净后回显/审计, 真实价值按配表 rsesources 发放。
func (s *Service) Award(ctx context.Context, accountID string, userID int64, req awardRequest) (map[string]any, error) {
	def, ok := s.content.Map(req.MapID)
	if !ok {
		return nil, fail("配置参数错误")
	}
	if req.Type != 1 && req.Type != 2 {
		return nil, fail("参数错误")
	}

	s.awardMu.Lock()
	defer s.awardMu.Unlock()

	now := s.now()
	if req.FinishType == 2 {
		if s.inNonSweepTime(def, now) {
			return nil, fail("目前活动期间不可使用匆匆了事")
		}
		if def.Type == 3 {
			return nil, fail("非法请求")
		}
	}

	// 背包满转邮件：先确认有邮箱投递能力，再提交状态，避免状态已结算却发不出邮件。
	mailItems := localAwardItems(req.AwardList)
	if req.Type == 2 && len(mailItems) > 0 && s.mailer == nil {
		return nil, fail("邮件发送失败，请先整理背包")
	}

	resources := awardResources(def, req.FinishType)
	// 先原子占住 pending（一次 finish 只结算一次），后续发奖失败则回滚状态。
	var rollback awardRollback
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if req.FinishType == 2 {
			if st.CurrentMap != "" {
				return fail("当前还有副本未探索完成，无法匆匆了事")
			}
			if !st.cleared(req.MapID) {
				return fail("该难度还没通关，不能匆匆了事")
			}
		} else if st.CurrentMap != req.MapID {
			return fail("非法请求")
		}
		if st.Pending.MapID != req.MapID || st.Pending.FinishType != req.FinishType {
			return fail("非法请求")
		}
		anecdote := loadAnecdote(role, now)
		if req.FinishType == 2 && def.Strain > 0 {
			if anecdote.Number < def.Strain {
				return fail(fmt.Sprintf("当前所需消耗轶闻不足%d，无法开始", def.Strain))
			}
		}
		rollback = awardRollback{
			mapID:            req.MapID,
			finishType:       req.FinishType,
			pending:          st.Pending,
			currentMap:       st.CurrentMap,
			attempt:          st.Attempt,
			awardedBefore:    st.Awarded[req.MapID],
			finishedBefore:   st.Finished[req.MapID],
			anecdoteDeducted: 0,
			defType:          def.Type,
		}
		if def.Type == 2 {
			counter := st.Daily[req.MapID]
			rollback.dailyBefore = counter
			rollback.totalBefore = st.Total[req.MapID]
		}
		if req.FinishType == 2 && def.Strain > 0 {
			anecdote.Number -= def.Strain
			saveAnecdote(role, anecdote)
			rollback.anecdoteDeducted = def.Strain
		}
		st.Awarded[req.MapID]++
		if req.FinishType == 1 {
			st.Finished[req.MapID]++
			if def.Type == 2 {
				st.bumpFinishTimes(req.MapID, now)
			}
			st.CurrentMap = ""
			st.Attempt = attempt{}
		}
		st.Pending = pendingAward{}
		return saveState(role, st)
	})
	if err != nil {
		return nil, fmt.Errorf("challengemap: awarding %q for %q/%d: %w", req.MapID, accountID, userID, err)
	}
	compensate := func(cause error) (map[string]any, error) {
		s.rollbackAward(ctx, accountID, userID, rollback)
		return nil, cause
	}

	if req.Type == 2 && len(mailItems) > 0 {
		if _, mailErr := s.mailer.Deliver(ctx, accountID, userID, "挑战副本奖励",
			"背包已满，奖励已通过江湖邮驿发放。", mailItems); mailErr != nil {
			return compensate(fail("邮件发送失败，请先整理背包"))
		}
	}
	awardList, err := s.grantResources(ctx, accountID, userID, resources, req.AwardList)
	if err != nil {
		return compensate(err)
	}
	anecdote := int64(0)
	if role, err := s.roles.Load(ctx, accountID, userID); err == nil {
		anecdote = loadAnecdote(role, now).Number
	}
	msg := ""
	if req.Type == 2 {
		msg = "背包已满，奖励已通过江湖邮驿发放。"
	}
	return map[string]any{
		"award_list":      awardList,
		"msg":             msg,
		"map_id":          req.MapID,
		"isEmail":         boolInt(req.Type == 2),
		"anecdote":        anecdote,
		"currencyVersion": s.versions.Next(),
	}, nil
}

// awardRollback 保存一次 award 认领前的状态，发奖失败时逆序恢复。
type awardRollback struct {
	mapID            string
	finishType       int64
	pending          pendingAward
	currentMap       string
	attempt          attempt
	awardedBefore    int64
	finishedBefore   int64
	anecdoteDeducted int64
	defType          int64
	dailyBefore      dailyCounter
	totalBefore      int64
}

// rollbackAward 在发奖/邮件失败后恢复 pending 与计数，客户端可安全重试。
func (s *Service) rollbackAward(ctx context.Context, accountID string, userID int64, rb awardRollback) {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.Pending = rb.pending
		st.CurrentMap = rb.currentMap
		st.Attempt = rb.attempt
		if rb.awardedBefore > 0 {
			st.Awarded[rb.mapID] = rb.awardedBefore
		} else {
			delete(st.Awarded, rb.mapID)
		}
		if rb.finishedBefore > 0 {
			st.Finished[rb.mapID] = rb.finishedBefore
		} else {
			delete(st.Finished, rb.mapID)
		}
		if rb.defType == 2 && rb.finishType == 1 {
			if rb.dailyBefore.Count > 0 || rb.dailyBefore.Day != "" {
				st.Daily[rb.mapID] = rb.dailyBefore
			} else {
				delete(st.Daily, rb.mapID)
			}
			if rb.totalBefore > 0 {
				st.Total[rb.mapID] = rb.totalBefore
			} else {
				delete(st.Total, rb.mapID)
			}
		}
		if rb.anecdoteDeducted > 0 {
			anecdote := loadAnecdote(role, s.now())
			anecdote.Number += rb.anecdoteDeducted
			if anecdote.Number > anecdote.Max {
				anecdote.Number = anecdote.Max
			}
			saveAnecdote(role, anecdote)
		}
		return saveState(role, st)
	})
	if err != nil {
		s.log.Error("challengemap: rolling back award claim", "account", accountID, "user", userID, "map", rb.mapID, "err", err)
	}
}

// awardResources 返回本次领奖发放的服务端资源。匆匆了事只发最基础的一档
// （配表 rsesources 第一条），正常通关才发整档。
func awardResources(def *mapDef, finishType int64) []resource {
	resources := def.Resources()
	if finishType == 2 && len(resources) > 1 {
		return resources[:1]
	}
	return resources
}

// localAwardItems 取客户端上报的本地物品奖励（type=1），背包满时转邮件。
func localAwardItems(list []awardItem) []mailbox.SystemItem {
	out := make([]mailbox.SystemItem, 0, len(list))
	for _, item := range list {
		if item.Type != 1 || item.ID == "" || item.Num <= 0 {
			continue
		}
		out = append(out, mailbox.SystemItem{ID: item.ID, Num: item.Num})
	}
	return out
}

// grantResources 按配表发放服务端资源, 返回回显给客户端的 award_list。
func (s *Service) grantResources(ctx context.Context, accountID string, userID int64, resources []resource, client []awardItem) ([]map[string]any, error) {
	awardList := make([]map[string]any, 0, len(client)+len(resources))
	for _, item := range client {
		awardList = append(awardList, map[string]any{"type": item.Type, "id": item.ID, "num": item.Num})
	}
	for _, res := range resources {
		if _, isItem := itemResources[res.ID]; isItem {
			if _, err := s.economy.AddItem(ctx, accountID, userID, res.ID, res.Num); err != nil {
				return nil, fmt.Errorf("challengemap: granting item %q: %w", res.ID, err)
			}
		} else {
			if _, err := s.economy.GrantCurrencies(ctx, accountID, userID, []economy.CurrencyDelta{{Currency: res.ID, Amount: res.Num}}); err != nil {
				if errors.Is(err, wallet.ErrUnknownCurrency) {
					if _, itemErr := s.economy.AddItem(ctx, accountID, userID, res.ID, res.Num); itemErr != nil {
						return nil, fmt.Errorf("challengemap: granting resource %q: %w", res.ID, itemErr)
					}
				} else {
					return nil, fmt.Errorf("challengemap: granting currency %q: %w", res.ID, err)
				}
			}
		}
		awardList = append(awardList, map[string]any{"type": 3, "id": res.ID, "num": res.Num})
	}
	return awardList, nil
}

// IsCustoms 实现 POST /api/v5/challengemap_is_customs。
// 官方把"有进行中副本"和"没通关"都作为 errcode=1 拒绝, 客户端只认 errcode。
func (s *Service) IsCustoms(ctx context.Context, accountID string, userID int64, mapID string) (map[string]any, error) {
	if _, ok := s.content.Map(mapID); !ok {
		return nil, fail("配置参数错误")
	}
	_, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st.CurrentMap != "" {
		return nil, fail("当前还有副本未探索完成，无法匆匆了事")
	}
	if !st.cleared(mapID) {
		return nil, fail("该难度还没通关，不能匆匆了事")
	}
	return map[string]any{}, nil
}

// Unfinished 实现官方 GET /api/v5/challengemap_unfinished。
// status: 0=无未完成副本, 1=有未完成, 2=限时活动图已过期。
func (s *Service) Unfinished(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	status := int64(0)
	if st.CurrentMap != "" && st.Attempt.Charged {
		status = 1
		if def, ok := s.content.Map(st.CurrentMap); ok && def.Type == 2 {
			if start, end, ok := parseActivityWindow(def); ok {
				now := s.now()
				if now.Before(start) || now.After(end) {
					status = 2
				}
			}
		}
	}
	return map[string]any{"status": status}, nil
}

func parseActivityWindow(def *mapDef) (time.Time, time.Time, bool) {
	const layout = "2006-01-02 15:04:05"
	start, err := time.ParseInLocation(layout, def.StartTime, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	end, err := time.ParseInLocation(layout, def.EndTime, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	return start, end, true
}

// AbortEntry 实现补丁端点 POST /api/v5/challengemap_abort_entry。
//
// 只回滚"confirm 扣过轶闻、但客户端入场失败"的本次消耗。正常战斗失败/
// 主动退出走官方 challengemap_leave (dailymisc 模块), 不退款。
func (s *Service) AbortEntry(ctx context.Context, accountID string, userID int64, mapID string) (map[string]any, error) {
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if mapID == "" {
			mapID = st.CurrentMap
		}
		var refund int64
		anecdote := loadAnecdote(role, s.now())
		if mapID != "" && st.Attempt.MapID == mapID && st.Attempt.Charged {
			refund = st.Attempt.Strain
			anecdote.Number += refund
			if anecdote.Number > anecdote.Max {
				anecdote.Number = anecdote.Max
			}
			saveAnecdote(role, anecdote)
		}
		st.CurrentMap = ""
		st.Attempt = attempt{}
		st.Pending = pendingAward{}
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"map_id":   mapID,
			"refund":   refund,
			"anecdote": anecdote.Number,
			"msg":      "",
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("challengemap: aborting entry for %q/%d: %w", accountID, userID, err)
	}
	return data, nil
}

// Reenter 实现 GET /api/v5/reenter_challengemap。
func (s *Service) Reenter(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st.CurrentMap == "" {
		return nil, fail("非法请求")
	}
	def, ok := s.content.Map(st.CurrentMap)
	if !ok {
		return nil, fail("非法请求")
	}
	return map[string]any{
		"challengemap": map[string]any{
			"map_id": def.ID,
			"level":  def.Level,
			"name":   def.Name,
		},
	}, nil
}

// inNonSweepTime 对应官方 isInNonSweepTime。
func (s *Service) inNonSweepTime(def *mapDef, now time.Time) bool {
	start, end, ok := def.nonSweepWindow()
	if !ok {
		return false
	}
	return !now.Before(start) && !now.After(end)
}

func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, *state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("challengemap: loading role %q/%d: %w", accountID, userID, err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, nil, fmt.Errorf("challengemap: loading role %q/%d: %w", accountID, userID, err)
	}
	return role, st, nil
}

func consumePayload(items []consumeItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"id": item.ID, "num": item.Num})
	}
	return out
}

func consumeMap(items []consumeItem) map[string]int64 {
	out := make(map[string]int64, len(items))
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		out[item.ID] = item.Num
	}
	return out
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
