package social

import (
	"context"
	"crypto/md5"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	// 每日师门声望上限: 官方 conf_swgoos_limit.upper 未随仓库分发, 沿用既有
	// 常量 500 (与 Python PRESTIGE_DAILY_CAP 一致) 作为服务端截断上限。
	prestigeDailyCap int64 = 500
	// 官方 MemberIntimacy: 每日亲密度上限 120, 亲密度总上限 20000。
	intimacyDailyCap int64 = 120
	intimacyTotalCap int64 = 20000
	// maxGiftNum 是对客户端 num 上行的私服加固上限 (官方客户端只发 1)。
	maxGiftNum int64 = 99
)

var (
	phonePattern  = regexp.MustCompile(`^\d{11}$`)
	idcardPattern = regexp.MustCompile(`^\d{17}[\dXx]$`)
	codePattern   = regexp.MustCompile(`^\d{4,6}$`)
)

// giftRequest 是 send_gift 的上行 (HttpManager.lua:2984)。
type giftRequest struct {
	ToUID       string
	Gift        string
	Num         int64
	AddIntimacy int64
	AddPrestige int64
}

// pendingGifts 读"from 送给我的礼物"。
func (s *Service) pendingGifts(ctx context.Context, accountID string, userID int64, from string) ([]giftItem, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role %q/%d: %w", accountID, userID, err)
	}
	st := socialOf(role)
	if from == "" {
		out := []giftItem{}
		for _, gifts := range st.GiftsIn {
			out = append(out, gifts...)
		}
		return out, nil
	}
	gifts := st.GiftsIn[from]
	if gifts == nil {
		// 客户端用 MapIsEmpty 判空: 必须是空数组而不是 null。
		gifts = []giftItem{}
	}
	return gifts, nil
}

// receiveGifts 收下礼物: 物品进档, 待收槽清空 (TeacherFamilyModule.lua:251-268 读 gainGifts)。
//
// 物品在角色锁之外经 economy 落账: economy 自己会拿同一把角色锁, 锁内重入会死锁。
func (s *Service) receiveGifts(ctx context.Context, accountID string, userID int64, from string) (map[string]any, error) {
	var gains []giftItem
	err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		if from == "" {
			for key, gifts := range st.GiftsIn {
				gains = append(gains, gifts...)
				st.GiftsIn[key] = []giftItem{}
			}
		} else {
			gains = append(gains, st.GiftsIn[from]...)
			st.GiftsIn[from] = []giftItem{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, gift := range gains {
		if gift.Gift == "" || gift.Num <= 0 {
			continue
		}
		if err := s.grantItem(ctx, accountID, userID, gift.Gift, gift.Num); err != nil {
			// 发不出去就把这一份放回待收槽, 客户端重试即可再领。
			_ = s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
				st.GiftsIn[gift.From] = append(st.GiftsIn[gift.From], gift)
				return nil
			})
			return nil, err
		}
	}
	rows := make([]map[string]any, 0, len(gains))
	for _, gift := range gains {
		rows = append(rows, map[string]any{
			"gift": gift.Gift, "num": gift.Num, "from_uid": gift.From,
		})
	}
	return map[string]any{"gainGifts": rows}, nil
}

// grantItem 落物品: 优先走 economy (本仓库的物品账入口), 未注入时直接写角色档。
func (s *Service) grantItem(ctx context.Context, accountID string, userID int64, itemID string, num int64) error {
	if num <= 0 {
		return nil
	}
	if s.economy != nil {
		if _, err := s.economy.AddItem(ctx, accountID, userID, itemID, num); err != nil {
			return fmt.Errorf("social: granting item %s x%d: %w", itemID, num, err)
		}
		return nil
	}
	if err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		role.AddItem(itemID, num)
		return nil
	}); err != nil {
		return fmt.Errorf("social: granting item %s x%d: %w", itemID, num, err)
	}
	return nil
}

// SendGift 实现 send_gift: 每日每个对象一次, 礼物进对方待收槽。
//
// 私服加固 (官方 PHP 采信客户端 addIntimacy/addPrestige):
//   - 亲密度/声望由服务端按 fgTemplate 门派礼物表与种子重算, 不再采信上行;
//   - 每日亲密度 120 / 总亲密度 20000 / 每日声望 500 截断;
//   - 扣减送礼人背包并拒绝自送、拒绝超过上限的 num;
//   - 送礼人角色档、收礼人角色档与钱包声望在同一 SQLite 事务提交。
func (s *Service) SendGift(ctx context.Context, accountID string, userID int64, req giftRequest) (map[string]any, error) {
	to := strings.TrimSpace(req.ToUID)
	gift := strings.TrimSpace(req.Gift)
	if to == "" {
		return nil, fail("收礼人不存在")
	}
	if gift == "" {
		return nil, fail("礼物不存在")
	}
	if !s.content.giftKnown(gift) {
		return nil, fail("没有这件礼物")
	}
	toID, err := strconv.ParseInt(to, 10, 64)
	if err != nil || toID <= 0 {
		return nil, fail("收礼人不存在")
	}
	if toID == userID {
		return nil, fail("不能给自己送礼")
	}
	num := req.Num
	if num < 1 {
		num = 1
	}
	if num > maxGiftNum {
		return nil, fail("礼物数量异常")
	}
	recipientAccount, recipientID, ok := s.recipient(ctx, accountID, to)
	if !ok {
		return nil, fail("对方不在本服")
	}
	recipientExists := false
	if _, loadErr := s.roles.Load(ctx, recipientAccount, recipientID); loadErr == nil {
		recipientExists = true
	} else if recipientAccount != accountID {
		// 显式解析到别的账号但角色不存在。
		return nil, fail("对方不在本服")
	}
	senderID := roledata.Identity{AccountID: accountID, UserID: userID}
	writers := []roledata.Identity{senderID}
	var recipientIdentity roledata.Identity
	if recipientExists {
		recipientIdentity = roledata.Identity{AccountID: recipientAccount, UserID: recipientID}
		if recipientIdentity != senderID {
			writers = append(writers, recipientIdentity)
		}
	}

	day := s.today()
	uid := strconv.FormatInt(userID, 10)
	now := s.now().Unix()
	var payload map[string]any
	err = s.roles.InTransaction(ctx, writers, func(tx *roledata.Transaction) error {
		sender, err := tx.Load(ctx, senderID)
		if err != nil {
			return err
		}
		st := socialOf(sender)
		s.ensureGroup(sender, st)
		if st.SentGiftDay[to] == day {
			return failCode(2, "您今日已对TA送过一次礼物了。")
		}
		if recipientExists {
			recipient, err := tx.Load(ctx, recipientIdentity)
			if err != nil {
				return fail("对方不在本服")
			}
			recipientState := socialOf(recipient)
			rFamily := firstNonEmpty(familyName(recipient), familyName(sender))
			return s.applyGiftTx(ctx, tx, accountID, senderID, sender, st, recipient, recipientState, to, uid, gift, num, rFamily, day, now, &payload)
		}
		// 默认同门的 NPC 舍友没有独立角色档: 只需校验其确实在本人同门名单里。
		isNPC := false
		for _, member := range st.Group {
			if member.UserID == recipientID {
				isNPC = true
				break
			}
		}
		if !isNPC {
			return fail("对方不在本服")
		}
		return s.applyGiftTx(ctx, tx, accountID, senderID, sender, st, nil, nil, to, uid, gift, num, familyName(sender), day, now, &payload)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// applyGiftTx 在事务内完成送礼结算。recipient/recipientState 可为 nil (NPC 舍友)。
func (s *Service) applyGiftTx(
	ctx context.Context, tx *roledata.Transaction,
	accountID string, senderID roledata.Identity,
	sender *roledata.Role, st *socialState,
	recipient *roledata.Role, recipientState *socialState,
	to, uid, gift string, num int64, family, day string, now int64,
	payload *map[string]any,
) error {
	if sender.ItemCount(gift) < num {
		return fail("你没有该物品")
	}
	addIntimacy, addPrestige := s.giftReward(gift, family, senderID.UserID, parseUID(to), day)

	if st.IntimacyDay != day {
		st.IntimacyDay = day
		st.IntimacyGot = map[string]int64{}
	}
	current := st.Intimacy[to]
	if _, recorded := st.Intimacy[to]; !recorded {
		current = baseIntimacy(st, to)
	}
	got := st.IntimacyGot[to]
	allowedIntimacy := addIntimacy
	if rem := intimacyDailyCap - got; allowedIntimacy > rem {
		allowedIntimacy = rem
	}
	if rem := intimacyTotalCap - current; allowedIntimacy > rem {
		allowedIntimacy = rem
	}
	if allowedIntimacy < 0 {
		allowedIntimacy = 0
	}
	totalIntimacy := current + allowedIntimacy
	if allowedIntimacy > 0 {
		st.IntimacyGot[to] = got + allowedIntimacy
	}
	st.Intimacy[to] = totalIntimacy

	if st.PrestigeDay != day {
		st.PrestigeDay = day
		st.PrestigeGot = 0
	}
	allowedPrestige := addPrestige
	if rem := prestigeDailyCap - st.PrestigeGot; allowedPrestige > rem {
		allowedPrestige = rem
	}
	if allowedPrestige < 0 {
		allowedPrestige = 0
	}
	st.PrestigeGot += allowedPrestige

	if _, err := sender.SpendItem(gift, num); err != nil {
		return fail("你没有该物品")
	}
	st.SentGiftDay[to] = day

	if recipientState != nil {
		recipientState.Intimacy[uid] = totalIntimacy
		recipientState.GiftsIn[uid] = append(recipientState.GiftsIn[uid], giftItem{
			Gift: gift, Num: num, From: uid, TS: now,
		})
	}

	balance, err := s.balanceInTx(ctx, tx, accountID, senderID.UserID, "prestige")
	if err != nil {
		return err
	}
	if allowedPrestige > 0 {
		result, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
			IdempotencyKey: idKey("prestige", "gift", day, to),
			AccountID:      accountID,
			RoleID:         roleBucket(senderID.UserID),
			Currency:       "prestige",
			Amount:         allowedPrestige,
			Reference:      "social",
		})
		if err != nil {
			return fmt.Errorf("social: crediting prestige: %w", err)
		}
		balance = result.Balance
	}

	if err := storeState(sender, socialKey, st); err != nil {
		return err
	}
	if err := tx.Save(ctx, sender); err != nil {
		return err
	}
	if recipient != nil && recipientState != nil {
		if err := storeState(recipient, socialKey, recipientState); err != nil {
			return err
		}
		if err := tx.Save(ctx, recipient); err != nil {
			return err
		}
	}
	*payload = map[string]any{
		"addIntimacy":   allowedIntimacy,
		"addPrestige":   allowedPrestige,
		"totalIntimacy": totalIntimacy,
		"intimacy":      totalIntimacy,
		"prestige":      balance,
		"totalPrestige": balance,
	}
	return nil
}

// giftReward 按官方 fgTemplate 门派礼物表重算送礼收益:
// 期望礼物 +20 声望与 random(30,70) 亲密度, 其它礼物 +5 声望。
// 客户端本地随机挑选期望礼物; 服务端按 (sender,to,day,family) 做确定性挑选,
// 响应里的 addIntimacy/addPrestige 才是最终生效值。
func (s *Service) giftReward(gift, family string, senderID, recipientID int64, day string) (int64, int64) {
	list := s.content.familyGiftList(family)
	if len(list) == 0 {
		return 0, 5
	}
	sum := md5.Sum([]byte(fmt.Sprintf("gift|%d|%d|%s|%s", senderID, recipientID, day, family)))
	best := list[int(sum[0])%len(list)]
	if gift != best {
		return 0, 5
	}
	return int64(30 + int(sum[1])%41), 20
}

func parseUID(text string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	return n
}

// baseIntimacy 返回未写入 Intimacy 账时的基线 (默认同门 3000, 其余 0)。
func baseIntimacy(st *socialState, to string) int64 {
	if st == nil {
		return 0
	}
	target := parseUID(to)
	for _, member := range st.Group {
		if member.UserID == target {
			if member.Intimacy > 0 {
				return member.Intimacy
			}
			return groupIntimacy
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// balanceInTx 在调用方事务内读钱包余额。
func (s *Service) balanceInTx(ctx context.Context, tx *roledata.Transaction, accountID string, userID int64, currency string) (int64, error) {
	value, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), currency)
	if err != nil {
		return 0, fmt.Errorf("social: reading %s balance: %w", currency, err)
	}
	return value, nil
}

// applyPrestige 增减师门声望 (唯一账本是钱包), 返回落账后的余额。
func (s *Service) applyPrestige(ctx context.Context, accountID string, userID int64, delta int64, tag string) (int64, error) {
	if delta > 0 {
		if err := s.credit(ctx, "prestige-"+tag, accountID, userID, "prestige", delta, "social"); err != nil {
			return 0, err
		}
	} else if delta < 0 {
		if err := s.debit(ctx, "prestige-"+tag, accountID, userID, "prestige", -delta, "social"); err != nil {
			return 0, err
		}
	}
	return s.balance(ctx, accountID, userID, "prestige")
}

// roleFamily 读角色师门名 (读不到返回空, 头衔按全门派下发)。
func (s *Service) roleFamily(ctx context.Context, accountID string, userID int64) string {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return ""
	}
	return familyName(role)
}

// UserIntimacy 实现 get_user_intimacy (TeacherFamilyModule:509 读 intimacyList[userid])。
func (s *Service) UserIntimacy(ctx context.Context, accountID string, userID int64, to string) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	st := socialOf(role)
	value, recorded := st.Intimacy[to]
	if !recorded {
		value = baseIntimacy(st, to)
	}
	return map[string]any{"userid": to, "intimacy": value, "total": value}, nil
}

// UpdateIntimacy 实现 update_user_intimacy: 双向累加并受每日/总上限约束。
//
// 官方 MemberIntimacy::updateUserIntimate 规则:
//   - 每日已达上限返回 errcode 2, 总上限返回 errcode 3;
//   - 正向增量截断到剩余每日/总上限; 负向增量不低于 0。
//
// 本人与对方角色档在同一 SQLite 事务中更新, 任一失败一起回滚。
func (s *Service) UpdateIntimacy(ctx context.Context, accountID string, userID int64, to string, delta int64, event string) (map[string]any, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return nil, fail("目标不存在")
	}
	toID, err := strconv.ParseInt(to, 10, 64)
	if err != nil || toID <= 0 {
		return nil, fail("目标不存在")
	}
	if toID == userID {
		return nil, fail("不能与自己增加亲密度")
	}
	senderID := roledata.Identity{AccountID: accountID, UserID: userID}
	writers := []roledata.Identity{senderID}
	var recipientIdentity roledata.Identity
	recipientExists := false
	if recipientAccount, recipientID, ok := s.recipient(ctx, accountID, to); ok {
		if _, loadErr := s.roles.Load(ctx, recipientAccount, recipientID); loadErr == nil {
			recipientExists = true
			recipientIdentity = roledata.Identity{AccountID: recipientAccount, UserID: recipientID}
			if recipientIdentity != senderID {
				writers = append(writers, recipientIdentity)
			}
		}
	}
	uid := strconv.FormatInt(userID, 10)
	day := s.day()
	var payload map[string]any
	err = s.roles.InTransaction(ctx, writers, func(tx *roledata.Transaction) error {
		sender, err := tx.Load(ctx, senderID)
		if err != nil {
			return err
		}
		st := socialOf(sender)
		s.ensureGroup(sender, st)
		if st.IntimacyDay != day {
			st.IntimacyDay = day
			st.IntimacyGot = map[string]int64{}
		}
		current, recorded := st.Intimacy[to]
		if !recorded {
			current = baseIntimacy(st, to)
		}
		got := st.IntimacyGot[to]
		allowed := delta
		if delta > 0 {
			if got >= intimacyDailyCap {
				return failCode(2, "亲密度达到每日上限！")
			}
			if current >= intimacyTotalCap {
				return failCode(3, "亲密度达到总上限！")
			}
			if rem := intimacyDailyCap - got; allowed > rem {
				allowed = rem
			}
			if rem := intimacyTotalCap - current; allowed > rem {
				allowed = rem
			}
		} else if delta < 0 {
			if allowed < -current {
				allowed = -current
			}
		}
		total := current + allowed
		st.Intimacy[to] = total
		if allowed > 0 {
			st.IntimacyGot[to] = got + allowed
		}
		if err := storeState(sender, socialKey, st); err != nil {
			return err
		}
		if err := tx.Save(ctx, sender); err != nil {
			return err
		}
		if recipientExists {
			recipient, err := tx.Load(ctx, recipientIdentity)
			if err != nil {
				return err
			}
			recipientState := socialOf(recipient)
			recipientState.Intimacy[uid] = total
			if err := storeState(recipient, socialKey, recipientState); err != nil {
				return err
			}
			if err := tx.Save(ctx, recipient); err != nil {
				return err
			}
		}
		payload = map[string]any{
			"userid": to, "intimacy": total, "total": total,
			"add": allowed, "event": event, "clientIntimacy": total,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Prestige 实现 get_user_prestige (FamilyPrestige / TeacherLayer:refreshPrestige 读 total/title)。
//
// 头衔: 客户端 __updateNoramlTitle 自己按 rank==0 的 shengwangtouxian 计算普通头衔,
// __updateOnlyTitle 只接受 rank!=0 的服务器唯一头衔。服务端当前没有 rank!=0 头衔持有账,
// 因此明确返回空数组, 不再下发 rank==0 列表 (避免客户端把服务器头衔过滤掉)。
func (s *Service) Prestige(ctx context.Context, accountID string, userID int64, menpai string) (map[string]any, error) {
	total, err := s.balance(ctx, accountID, userID, "prestige")
	if err != nil {
		return nil, err
	}
	if menpai == "" {
		menpai = s.roleFamily(ctx, accountID, userID)
	}
	return map[string]any{
		"total": total, "prestige": total, "num": 0,
		"title": []any{}, "menpai": menpai, "rank": 1,
		"weiwang": 0, "list": []any{},
	}, nil
}

// AddPrestige 实现 add_user_prestige: 每日声望上限服务端截断入账, 状态与钱包同事务。
func (s *Service) AddPrestige(ctx context.Context, accountID string, userID int64, add int64, event, menpai string) (map[string]any, error) {
	if add < 0 {
		return nil, fail("参数有误！")
	}
	day := s.today()
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	var payload map[string]any
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return err
		}
		st := socialOf(role)
		if st.PrestigeDay != day {
			st.PrestigeDay = day
			st.PrestigeGot = 0
		}
		previous := st.PrestigeGot
		allowed := add
		if rem := prestigeDailyCap - previous; allowed > rem {
			allowed = rem
		}
		if allowed < 0 {
			allowed = 0
		}
		st.PrestigeGot += allowed
		balance, err := s.balanceInTx(ctx, tx, accountID, userID, "prestige")
		if err != nil {
			return err
		}
		if allowed > 0 {
			result, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
				IdempotencyKey: idKey("prestige", "add", day, previous, event, allowed),
				AccountID:      accountID,
				RoleID:         roleBucket(userID),
				Currency:       "prestige",
				Amount:         allowed,
				Reference:      "social",
			})
			if err != nil {
				return fmt.Errorf("social: crediting prestige: %w", err)
			}
			balance = result.Balance
		}
		if err := storeState(role, socialKey, st); err != nil {
			return err
		}
		if err := tx.Save(ctx, role); err != nil {
			return err
		}
		resolvedMenpai := menpai
		if resolvedMenpai == "" {
			resolvedMenpai = familyName(role)
		}
		payload = map[string]any{
			"num": allowed, "total": balance, "title": []any{},
			"upper": st.PrestigeGot >= prestigeDailyCap, "event": event,
			"todayGet": st.PrestigeGot, "menpai": resolvedMenpai,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// GroupRank 实现 get_group_rank: 返回本人与默认同门成员, 按声望降序、uid 升序。
// 单机没有真实同门排行服务, 默认同门 (NPC) 声望按 0 处理, 仅提供完整成员列表。
func (s *Service) GroupRank(ctx context.Context, accountID string, userID int64) ([]any, error) {
	total, err := s.balance(ctx, accountID, userID, "prestige")
	if err != nil {
		return nil, err
	}
	type rankRow struct {
		userID   string
		name     string
		prestige int64
	}
	rows := make([]rankRow, 0, 6)
	if err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		s.ensureGroup(role, st)
		rows = append(rows, rankRow{userID: strconv.FormatInt(userID, 10), name: roleName(role, userID), prestige: total})
		for _, member := range st.Group {
			if member.UserID == userID {
				continue
			}
			rows = append(rows, rankRow{
				userID: strconv.FormatInt(member.UserID, 10),
				name:   member.Name,
			})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].prestige != rows[j].prestige {
			return rows[i].prestige > rows[j].prestige
		}
		return rows[i].userID < rows[j].userID
	})
	out := make([]any, 0, len(rows))
	for index, row := range rows {
		out = append(out, map[string]any{
			"userid":   row.userID,
			"name":     row.name,
			"kongfu":   0,
			"prestige": strconv.FormatInt(row.prestige, 10),
			"total":    row.prestige,
			"rank":     index + 1,
		})
	}
	return out, nil
}

// UserGroup 实现 get_user_group: 裸数组, 元素 {userid,name,sex,lv}。
func (s *Service) UserGroup(ctx context.Context, accountID string, userID int64) ([]any, error) {
	var rows []any
	err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		s.ensureGroup(role, st)
		rows = make([]any, 0, len(st.Group))
		for _, member := range st.Group {
			looks, age := member.Looks, member.Age
			if looks <= 0 || age <= 0 {
				if npc, ok := s.content.NPCByName(member.Name); ok {
					if looks <= 0 {
						looks = npc.Looks
					}
					if age <= 0 {
						age = npc.Age
					}
				}
			}
			rows = append(rows, map[string]any{
				"userid": member.UserID, "name": member.Name,
				"sex": member.Sex, "lv": member.Lv,
				"looks": looks, "age": age,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AllIntimacy 实现 get_all_intimacy: 裸数组, 每个同门一条 (缺一条客户端会 assert)。
func (s *Service) AllIntimacy(ctx context.Context, accountID string, userID int64) ([]any, error) {
	var rows []any
	err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		s.ensureGroup(role, st)
		rows = make([]any, 0, len(st.Group))
		for _, member := range st.Group {
			key := strconv.FormatInt(member.UserID, 10)
			value := member.Intimacy
			if recorded, ok := st.Intimacy[key]; ok {
				value = recorded
			}
			rows = append(rows, map[string]any{"userid": member.UserID, "intimacy": value})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// WishList 实现 get_wish_list/{type}: type=2 是"查看别人的愿", 其余是自己的。
//
// 别人的愿需要全局 uid → 角色索引; 没有索引时回空数组 (面板显示"暂时没有祈福"),
// 见 doc.go 的缺口清单。
func (s *Service) WishList(ctx context.Context, accountID string, userID int64, which string) ([]any, error) {
	if which == "2" {
		return []any{}, nil
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	st := socialOf(role)
	rows := make([]any, 0, len(st.Wishes))
	for _, wish := range st.Wishes {
		rows = append(rows, map[string]any{
			"record_id":    wish.RecordID,
			"wish_type":    wish.WishType,
			"wish_id":      wish.WishID,
			"create_time":  formatTime(wish.CreateTS),
			"wished_times": wish.WishedTimes,
			"total_wish":   wish.TotalWish,
			"userid":       strconv.FormatInt(userID, 10),
		})
	}
	return rows, nil
}

// wishRequest 是 upload_wish_data 的上行 (PrayTreeLayer.lua:170-172)。
type wishRequest struct {
	WishID    string
	WishType  string
	WishValue int64
	Menpai    string
	Lv        int64
	Sex       string
	Looks     int64
	Portrait  string
	Yueka     bool
}

// UploadWish 实现 upload_wish_data: 客户端表里没有的 wish_id 直接拒绝 (改包防护)。
func (s *Service) UploadWish(ctx context.Context, accountID string, userID int64, req wishRequest) (map[string]any, error) {
	wishID := strings.TrimSpace(req.WishID)
	known, ok := s.content.prayItem(wishID)
	if !ok {
		return nil, fail("祈福物品不存在")
	}
	wishType := strings.TrimSpace(req.WishType)
	if wishType == "" {
		wishType = known.Type
	}
	value := req.WishValue
	if value <= 0 {
		value = known.Value
	}
	uid := strconv.FormatInt(userID, 10)
	now := s.now().Unix()
	var recordID, total int64
	err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		recordID = (now%1000000)*1000 + randomSuffix()
		total = int64(len(st.Wishes)) + 1
		st.Wishes = append(st.Wishes, wishRecord{
			RecordID:    recordID,
			WishID:      wishID,
			WishType:    wishType,
			Value:       value,
			Tape:        known.Tape,
			CreateTS:    now,
			WishedUsers: []string{},
			TotalWish:   total,
			UserID:      uid,
			Name:        roleName(role, userID),
			RealMenpai:  familyName(role),
			Lv:          role.Int("lv"),
			Sex:         defaultSex(role.String("sex")),
			Looks:       role.Int("looks"),
			Portrait:    req.Portrait,
			Yueka:       req.Yueka,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"total_wish": total, "record_id": recordID, "wish_type": wishType}, nil
}

// RecordWish 实现 record_wished_data: 同一 uid 只能祝福一次。
func (s *Service) RecordWish(ctx context.Context, accountID string, userID int64, recordID int64, owner string) (map[string]any, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, fail("该祈福已不存在")
	}
	ownerAccount, ownerID, ok := s.recipient(ctx, accountID, owner)
	if !ok {
		return nil, fail("该祈福已不存在")
	}
	uid := strconv.FormatInt(userID, 10)
	var times int64
	err := s.mutateSocial(ctx, ownerAccount, ownerID, func(_ *roledata.Role, st *socialState) error {
		for i := range st.Wishes {
			wish := &st.Wishes[i]
			if wish.RecordID != recordID {
				continue
			}
			for _, wished := range wish.WishedUsers {
				if wished == uid {
					return fail("你已经祝福过TA了")
				}
			}
			wish.WishedUsers = append(wish.WishedUsers, uid)
			wish.WishedTimes++
			times = wish.WishedTimes
			return nil
		}
		return fail("该祈福已不存在")
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"record_id": recordID, "wished_times": times, "userid": owner}, nil
}

// AddQixiRecord 实现 add_qixi_record: uploadStr 是"天数;左npc;右npc;等级;文本键"整串。
func (s *Service) AddQixiRecord(ctx context.Context, accountID string, userID int64, uploadStr string, ratio int64) (map[string]any, error) {
	parts := make([]string, 0, 6)
	for _, part := range strings.Split(uploadStr, ";") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) < 5 {
		return nil, fail("数据格式有误")
	}
	day, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || day <= 0 {
		day = 1
	}
	if ratio < 0 {
		ratio = 0
	}
	if day > 7 {
		day = 7
	}
	row := qixiRecord{Day: day, Info: strings.Join(parts[:5], ";"), Ratio: ratio}
	var total int64
	if err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		for int64(len(st.Qixi)) < day {
			st.Qixi = append(st.Qixi, []qixiRecord{})
		}
		st.Qixi[day-1] = append(st.Qixi[day-1], row)
		for _, entries := range st.Qixi {
			total += int64(len(entries))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	levels, _ := strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 64)
	return map[string]any{
		"day": day, "levels": levels, "record": row, "total": total,
	}, nil
}

// QixiRecords 实现 get_qixi_record: 按天分页的二维数组 (QiXiUtil:createResultDataList)。
func (s *Service) QixiRecords(ctx context.Context, accountID string, userID int64) ([][]qixiRecord, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	st := socialOf(role)
	if st.Qixi == nil {
		return [][]qixiRecord{}, nil
	}
	return st.Qixi, nil
}

// RealnameSend 实现 realname_send: 安全桩, 不真的发短信, 只回 60 秒有效期。
func (s *Service) RealnameSend(phone string) (map[string]any, error) {
	phone = strings.TrimSpace(phone)
	if !phonePattern.MatchString(phone) {
		return nil, fail("手机号格式有误")
	}
	return map[string]any{
		"expired_time": s.now().Unix() + 60,
		"phone":        phone,
	}, nil
}

// RealnameAuth 实现 realname_auth: 只做格式/生日校验, 不接公安实名接口 (安全桩)。
func (s *Service) RealnameAuth(ctx context.Context, accountID string, userID int64, name, idcard, phone, code string) (map[string]any, error) {
	name = strings.TrimSpace(name)
	idcard = strings.TrimSpace(idcard)
	phone = strings.TrimSpace(phone)
	code = strings.TrimSpace(code)
	if name == "" {
		return nil, fail("请填写正确的姓名")
	}
	if !idcardPattern.MatchString(idcard) {
		return nil, fail("请填写正确的身份证号码")
	}
	if !phonePattern.MatchString(phone) {
		return nil, fail("请填写正确的手机号码")
	}
	if !codePattern.MatchString(code) {
		return nil, fail("请填写正确的验证码")
	}
	adult, ok := adultFromIDCard(idcard, s.now())
	if !ok {
		return nil, fail("请填写正确的身份证号码")
	}
	record := realnameRecord{
		Name: name, IDCard: idcard, Phone: phone, IsAdult: adult, TS: s.now().Unix(),
	}
	if err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		st.Realname = &record
		return nil
	}); err != nil {
		return nil, err
	}
	label := "未成年"
	if adult {
		label = "成年"
	}
	return map[string]any{"isadult": label, "adult": adult, "name": name}, nil
}

// adultFromIDCard 按身份证出生日期判断是否成年; 生日段非法时 ok=false。
func adultFromIDCard(idcard string, now time.Time) (bool, bool) {
	year, err := strconv.Atoi(idcard[6:10])
	if err != nil {
		return false, false
	}
	month, err := strconv.Atoi(idcard[10:12])
	if err != nil {
		return false, false
	}
	day, err := strconv.Atoi(idcard[12:14])
	if err != nil {
		return false, false
	}
	birth := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if birth.Year() != year || int(birth.Month()) != month || birth.Day() != day {
		return false, false
	}
	now = now.UTC()
	age := now.Year() - birth.Year()
	if now.Month() < birth.Month() || (now.Month() == birth.Month() && now.Day() < birth.Day()) {
		age--
	}
	return age >= 18, true
}

// formatTime 回带空格的时间串: 客户端 string.split(create_time," ")[1] 会崩在纯数字上。
func formatTime(unix int64) string {
	return time.Unix(unix, 0).Format("2006-01-02 15:04:05")
}

func defaultSex(sex string) string {
	sex = strings.TrimSpace(sex)
	if sex == "" {
		return "男"
	}
	return sex
}
