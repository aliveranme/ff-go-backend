package miscextra

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// ExchangeYashi 实现 POST /api/v5/exchange_yashi_welfare_reward
// (YuekaController::exchangeYashiWelfareReward)。
func (s *Service) ExchangeYashi(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	giftID := number(params["id"])
	amount := number(params["number"])
	if amount <= 0 {
		amount = 1
	}
	exchangeType := number(params["type"])
	if exchangeType == 0 {
		exchangeType = 2
	}
	if exchangeType != 1 && exchangeType != 2 {
		return nil, fail(codeBusiness, "参数异常")
	}
	if giftID <= 0 {
		return nil, fail(codeBusiness, "参数异常")
	}

	cost := int64(0)
	goodsID := yashiNingshenGoods
	if exchangeType == 1 {
		good, ok := s.content.yashiGoods[giftID]
		if !ok {
			return nil, fail(codeBusiness, "该福利不存在")
		}
		cost = good.Cost * amount
		goodsID = good.GoodsID
	} else {
		cost = yashiNingshenPrice * amount
	}
	if cost <= 0 {
		return nil, fail(codeBusiness, "数据异常")
	}

	replayKey := ""
	for _, name := range []string{"trans_id", "transId", "requestId", "request_id"} {
		if value := strings.TrimSpace(text(params[name])); value != "" {
			replayKey = "yashi:" + value
			break
		}
	}

	var replayed map[string]any
	var response map[string]any
	var remaining int64
	var expired int64
	var version int64
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		version = currencyVersion(role)
		// 雅士兑换必须先过唯一特权账本的到期闸门：额度是种子值，没有雅士身份
		// 的账号不能直接消费（G2-43）。到期时间以 _shop.privilege 为准并回写镜像。
		expired = privilegeExpiry(role, "yashi_expired_time")
		st.Yashi.ExpiredTime = expired
		if expired <= s.now().Unix() {
			return fail(codeBusiness, "尚未拥有江湖雅士，请先申请或续费。")
		}
		if replayKey != "" {
			if cached, ok := st.Yashi.Claims[replayKey]; ok {
				replayed = decodeStored(cached.Payload)
			}
		}
		if replayed != nil {
			remaining = st.Yashi.Point
			return nil
		}
		if st.Yashi.Point < cost {
			return fail(codeBusiness, "可用额度不足")
		}
		st.Yashi.Point -= cost
		remaining = st.Yashi.Point
		response = map[string]any{
			"yashiWelfarePoint": remaining,
			"yashiExpiredTime":  expired,
			"currencyVersion":   version,
			"msg":               "已兑换 " + s.content.goodsName(goodsID) + "×" + fmt.Sprint(amount),
		}
		if replayKey != "" {
			st.Yashi.Claims[replayKey] = claim{At: s.now().Unix(), Payload: storeMap(response)}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if replayed != nil {
		return replayed, nil
	}
	// 只有真正扣款的分支才发货; 发货失败时把额度补回去, 避免"扣了额度没货"。
	if err := s.grantItem(ctx, accountID, userID, goodsID, amount); err != nil {
		revertErr := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
			st.Yashi.Point += cost
			if st.Yashi.Point > YashiMaxPoint {
				st.Yashi.Point = YashiMaxPoint
			}
			delete(st.Yashi.Claims, replayKey)
			return nil
		})
		if revertErr != nil {
			s.log.Error("miscextra: yashi refund failed", "account", accountID, "user", userID, "err", revertErr)
		}
		return nil, err
	}
	return response, nil
}

// JoinFamily 实现 POST /api/v5/join_family (SectBuildController::joinFamily)。
// 官方把门派写进角色档; 本模块复用 family.name 作为唯一权威, 并把
// _miscextra.sect.familyId 作为易物堂的兜底。
func (s *Service) JoinFamily(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	familyID := strings.TrimSpace(text(params["familyId"]))
	if familyID == "" {
		familyID = strings.TrimSpace(text(params["familyid"]))
	}
	if familyID == "" {
		familyID = strings.TrimSpace(text(params["family_id"]))
	}
	if _, ok := s.content.families[familyID]; !ok {
		return nil, fail(codeBusiness, "参数异常")
	}
	if familyID == "youxia" || familyID == "seclusion" {
		return nil, fail(codeBusiness, "参数异常")
	}
	if value := number(params["currencyVersion"]); value > 0 {
		// 只用于客户端版本比对, 服务端以角色档为准。
		_ = value
	}
	var version int64
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		version = currencyVersion(role)
		roleFamily := ""
		if family, ok := role.Doc["family"].(map[string]any); ok {
			roleFamily, _ = family["name"].(string)
		}
		if roleFamily == familyID && st.Sect.FamilyID == familyID {
			return nil
		}
		setFamily(role, familyID)
		st.Sect.FamilyID = familyID
		st.Sect.ExchangeDay = ""
		st.Sect.ExchangeTimesToday = 0
		st.Sect.Limit = 0
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"currencyVersion": version}, nil
}

// sectEntry 是易物堂列表/兑换共用的一条可兑换项。
type sectEntry struct {
	ID         int64
	TitleText  string
	Content    string
	UnlockText string
	Unlocked   bool
	Cost       [][]any
	Gain       [][]any
}

// sectEntries 按建筑等级取货架并展开商品。
func (s *Service) sectEntries(role *roledata.Role) ([]sectEntry, *shelf, error) {
	board := s.content.shelfForLevel(buildLevel(role))
	if board == nil {
		return nil, nil, fail(codeBusiness, "服务器配置异常")
	}
	feats := featscount(role)
	entries := make([]sectEntry, 0, len(board.ShopList))
	for _, id := range board.ShopList {
		row, ok := s.content.commodities[id]
		if !ok {
			continue
		}
		unlocked := true
		for _, condition := range row.UnlockCondition {
			if len(condition) < 2 {
				unlocked = false
				continue
			}
			key := text(condition[0])
			need := number(condition[1])
			switch key {
			case "classlevel":
				if classLevel(feats) < need {
					unlocked = false
				}
			case "buildinglevel", "condilevel":
				// 官方条件形如 ["buildinglevel", level]; 需要哪栋建筑由商品配置
				// 决定, 本服只有易物堂等级可用, 按它保守判定。
				if buildLevel(role) < need {
					unlocked = false
				}
			default:
				// unionleave/factionstate 等没有可信数据源, 保守按未解锁。
				unlocked = false
			}
		}
		entries = append(entries, sectEntry{
			ID:         row.Commodity,
			TitleText:  row.TitleText,
			Content:    row.ContentText,
			UnlockText: row.UnlockText,
			Unlocked:   unlocked,
			Cost:       row.ConsList,
			Gain:       row.GetList,
		})
	}
	return entries, board, nil
}

// SectSupportShop 实现 POST /api/v5/get_sect_supportShop
// (SectBuildController::getSectSupportShop → SectBuilding::getSectSupportShop)。
func (s *Service) SectSupportShop(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	familyID := sectFamilyID(params)
	if _, ok := s.content.families[familyID]; !ok || familyID == "youxia" || familyID == "seclusion" {
		return nil, fail(codeBusiness, "参数异常")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		current := familyOf(role, st)
		if current == "" || current != familyID {
			return fail(codeBusiness, "需要加入门派才能进入")
		}
		entries, board, err := s.sectEntries(role)
		if err != nil {
			return err
		}
		today := gameDay(s.now())
		if st.Sect.ExchangeDay != today {
			st.Sect.ExchangeDay = today
			st.Sect.ExchangeTimesToday = 0
		}
		st.Sect.FamilyID = familyID
		st.Sect.Limit = board.PurchaseCount
		list := make([]any, 0, len(entries))
		for _, entry := range entries {
			stateValue := int64(0)
			unlockText := entry.UnlockText
			if entry.Unlocked {
				stateValue = 1
				unlockText = ""
			}
			list = append(list, map[string]any{
				"id":          entry.ID,
				"state":       stateValue,
				"titleText":   entry.TitleText,
				"contentText": entry.Content,
				"unlockText":  unlockText,
			})
		}
		data = map[string]any{
			"exchangeLimit": board.PurchaseCount,
			"exchangeTimes": st.Sect.ExchangeTimesToday,
			"list":          list,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// BuySectSupportGoods 实现 POST /api/v5/buy_sect_supportGoods
// (SectBuildController::buySectSupportGoods → SectBuilding::buySectSupportGoods)。
//
// 成本逐币种钱包扣款、收益入账与角色档次数状态在同一个 SQLite 事务里提交
// (roledata.InTransaction + wallet.*InTx), 任一币种失败整单回滚, 不会出现
// 部分扣料或扣了料却没记次数。
func (s *Service) BuySectSupportGoods(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	familyID := sectFamilyID(params)
	goodsID := number(params["id"])
	if _, ok := s.content.families[familyID]; !ok || familyID == "youxia" || familyID == "seclusion" {
		return nil, fail(codeBusiness, "参数异常")
	}
	if goodsID <= 0 {
		return nil, fail(codeBusiness, "参数异常")
	}

	id := roledata.Identity{AccountID: accountID, UserID: userID}
	var payload map[string]any
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return fmt.Errorf("miscextra: loading role for sect shop: %w", err)
		}
		st, err := loadState(role)
		if err != nil {
			return err
		}
		current := familyOf(role, st)
		if current == "" || current != familyID {
			return fail(codeBusiness, "需要加入门派才能进入")
		}
		entries, board, err := s.sectEntries(role)
		if err != nil {
			return err
		}
		var entry *sectEntry
		for index := range entries {
			if entries[index].ID == goodsID {
				entry = &entries[index]
				break
			}
		}
		if entry == nil {
			return fail(codeBusiness, "兑换项不存在")
		}
		if !entry.Unlocked {
			return fail(codeBusiness, "该兑换项尚未解锁")
		}
		today := gameDay(s.now())
		times := st.Sect.ExchangeTimesToday
		if st.Sect.ExchangeDay != today {
			times = 0
		}
		if times >= board.PurchaseCount {
			return fail(codeBusiness, "本日兑换次数已达上限")
		}

		// 先校验全部材料余额, 不够一点不扣 (官方 isEnough 逐条预检)。
		for _, cost := range entry.Cost {
			if len(cost) < 2 {
				continue
			}
			currency := text(cost[0])
			need := number(cost[1])
			if need <= 0 {
				continue
			}
			have, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), currency)
			if err != nil {
				return err
			}
			if have < need {
				return fail(codeBusiness, currencyLabel(currency)+"不足")
			}
		}

		sequence := times + 1
		costList := make([]any, 0, len(entry.Cost))
		for _, cost := range entry.Cost {
			if len(cost) < 2 {
				continue
			}
			currency := text(cost[0])
			need := number(cost[1])
			if need > 0 {
				key := fmt.Sprintf("miscextra:sect:%s:%d:%s:%d:%d", accountID, userID, familyID, goodsID, sequence)
				key += ":" + currency
				if _, err := s.ledger.DebitInTx(ctx, tx.SQL, wallet.Entry{
					IdempotencyKey: key,
					AccountID:      accountID,
					RoleID:         roleBucket(userID),
					Currency:       currency,
					Amount:         need,
					Reference:      "sect support goods",
				}); err != nil {
					if errors.Is(err, wallet.ErrInsufficientFunds) {
						return fail(codeBusiness, currencyLabel(currency)+"不足")
					}
					return fmt.Errorf("miscextra: debiting %s: %w", currency, err)
				}
			}
			costList = append(costList, map[string]any{"id": currency, "number": need})
		}

		gainList := make([]any, 0, len(entry.Gain))
		currencies := make([]any, 0, len(entry.Gain))
		for _, gain := range entry.Gain {
			if len(gain) < 2 {
				continue
			}
			currency := text(gain[0])
			if currency != "renown" && currency != "donate" {
				continue
			}
			amount := number(gain[1])
			var balance int64
			if amount > 0 {
				key := fmt.Sprintf("miscextra:sect-gain:%s:%d:%s:%d:%d:%s", accountID, userID, familyID, goodsID, sequence, currency)
				result, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
					IdempotencyKey: key,
					AccountID:      accountID,
					RoleID:         roleBucket(userID),
					Currency:       currency,
					Amount:         amount,
					Reference:      "sect support goods",
				})
				if err != nil {
					return fmt.Errorf("miscextra: crediting %s: %w", currency, err)
				}
				balance = result.Balance
			} else {
				balance, err = s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), currency)
				if err != nil {
					return err
				}
			}
			gainList = append(gainList, map[string]any{"id": currency, "number": amount})
			currencies = append(currencies, map[string]any{"id": currency, "number": balance})
		}

		if st.Sect.ExchangeDay != today {
			st.Sect.ExchangeDay = today
			st.Sect.ExchangeTimesToday = 0
		}
		st.Sect.FamilyID = familyID
		st.Sect.Limit = board.PurchaseCount
		st.Sect.ExchangeTimesToday++
		st.Sect.ExchangeTimes++
		if err := saveState(role, st); err != nil {
			return err
		}
		if err := tx.Save(ctx, role); err != nil {
			return err
		}
		payload = map[string]any{
			"gainList":   gainList,
			"costList":   costList,
			"currencies": currencies,
			"msg":        "已兑换「" + entry.TitleText + "」",
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// sectFamilyID 从官方参数名 familyId (兼容 family_id) 取门派 id。
func sectFamilyID(params map[string]any) string {
	familyID := strings.TrimSpace(text(params["familyId"]))
	if familyID == "" {
		familyID = strings.TrimSpace(text(params["family_id"]))
	}
	return familyID
}

// privilegeExpiry 读取商店模块特权账本 (_shop.privilege.<key>) 的到期时间。
// 只读，不写他人状态。
func privilegeExpiry(role *roledata.Role, key string) int64 {
	shop, ok := role.Doc["_shop"].(map[string]any)
	if !ok {
		return 0
	}
	privilege, ok := shop["privilege"].(map[string]any)
	if !ok {
		return 0
	}
	value := number(privilege[key])
	if value < 0 {
		return 0
	}
	return value
}
