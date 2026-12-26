package economy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// ItemAmount 是兑换/奖励清单里的一行。
type ItemAmount struct {
	ID  string
	Num int64
}

// ExchangeResult 是 special_item_exchange 的结果。
type ExchangeResult struct {
	TargetItems []ItemAmount
	DataVer     int64
}

// PropConsumeResult 是 consume_special_props 的结果。
type PropConsumeResult struct {
	ItemID          string
	Count           int64
	Rewards         []ItemAmount
	CurrencyVersion int64
	DataVer         int64
}

// YinpiaoResult 是 exchange_yinpiao 的结果。
type YinpiaoResult struct {
	GetYinpiao  int64
	NextYuanbao int64
	CostYB      int64
	DataVer     int64
	Cheque      bool
}

var errExchangeReplay = errors.New("economy: exchange replay")

// SpecialItemExchange 实现 special_item_exchange: 先整单校验兑换材料,
// 再原子地扣材料、发目标物品。清单为空时按 Python 返回空动作。
func (s *Service) SpecialItemExchange(ctx context.Context, accountID string, userID int64, exchange, target []ItemAmount) (ExchangeResult, error) {
	if len(exchange) == 0 && len(target) == 0 {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return ExchangeResult{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
		}
		return ExchangeResult{TargetItems: []ItemAmount{}, DataVer: roleDataVer(role)}, nil
	}
	exchange, err := normalizeItemAmounts(exchange)
	if err != nil {
		return ExchangeResult{}, err
	}
	target, err = normalizeItemAmounts(target)
	if err != nil {
		return ExchangeResult{}, err
	}
	if len(exchange) == 0 || len(target) == 0 {
		return ExchangeResult{}, fmt.Errorf("%w: exchange and target lists are both required", ErrInvalidRequest)
	}
	exchanging := map[string]bool{}
	for _, row := range exchange {
		exchanging[row.ID] = true
	}
	for _, row := range target {
		if exchanging[row.ID] {
			return ExchangeResult{}, fmt.Errorf("%w: %q appears in both exchange and target", ErrInvalidRequest, row.ID)
		}
	}
	// 只接受客户端 map result 表里登记过的确定性配方; 未命中回官方「非法」,
	// 不按上行清单凭空造物品。
	if _, ok := matchExchangeRecipe(exchange, target); !ok {
		return ExchangeResult{}, fmt.Errorf("%w: exchange list does not match a configured recipe", ErrInvalidRequest)
	}

	var result ExchangeResult
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		for _, row := range exchange {
			if role.ItemCount(row.ID) < row.Num {
				return fmt.Errorf("economy: exchanging %d %q (have %d): %w",
					row.Num, row.ID, role.ItemCount(row.ID), roledata.ErrInsufficientItem)
			}
		}
		for _, row := range exchange {
			if _, err := role.SpendItem(row.ID, row.Num); err != nil {
				return fmt.Errorf("economy: exchanging %d %q: %w", row.Num, row.ID, err)
			}
		}
		for _, row := range target {
			role.AddItem(row.ID, row.Num)
		}
		result = ExchangeResult{TargetItems: target, DataVer: bumpDataVer(role)}
		return nil
	})
	if err != nil {
		return ExchangeResult{}, err
	}
	return result, nil
}

// ConsumeSpecialProps 实现 consume_special_props: 开启礼盒, 按客户端
// breakThroughItems 表发对应续卷 (每盒 1 卷)。
func (s *Service) ConsumeSpecialProps(ctx context.Context, accountID string, userID int64, itemID string, number int64) (PropConsumeResult, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		itemID = defaultReel
	}
	if number < 1 {
		number = 1
	}
	if number > maxConsumeProps {
		return PropConsumeResult{}, fmt.Errorf("%w: consume count %d out of range", ErrExchangeLimit, number)
	}
	reward, ok := reelRewards[itemID]
	if !ok {
		return PropConsumeResult{}, fmt.Errorf("%w: %q is not a configured reel", ErrUnusableItem, itemID)
	}

	var result PropConsumeResult
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		if _, err := role.SpendItem(itemID, number); err != nil {
			return fmt.Errorf("economy: consuming %d of reel %q: %w", number, itemID, err)
		}
		role.AddItem(reward, number)
		version := roleCurrencyVersion(role) + 1
		role.SetInt(currencyVersionKey, version)
		result = PropConsumeResult{
			ItemID:          itemID,
			Count:           role.ItemCount(itemID),
			Rewards:         []ItemAmount{{ID: reward, Num: number}},
			CurrencyVersion: version,
			DataVer:         bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return PropConsumeResult{}, err
	}
	return result, nil
}

// ExchangeYinpiao 实现 exchange_yinpiao。
//
// type 为 yuanbao/2/3/gold 时按 10 银票/元宝兑换 (number 为花费元宝,
// <=0 时用弹窗默认 50 银票所需数量, 但至少 1 元宝); 其余按票据兑换,
// 必须真的持有并消耗一张票据, 因此重放不会白送银票。
// 带 nonce 的请求按 nonce 幂等 (客户端网络重试复用同一请求体)。
func (s *Service) ExchangeYinpiao(ctx context.Context, accountID string, userID int64, number int64, kind, nonce string) (YinpiaoResult, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	nonce = strings.TrimSpace(nonce)
	if isYuanbaoExchange(kind) {
		return s.exchangeYuanbao(ctx, accountID, userID, number, nonce)
	}
	return s.exchangeCheque(ctx, accountID, userID, number, kind, nonce)
}

func isYuanbaoExchange(kind string) bool {
	switch kind {
	case "yuanbao", "2", "3", "gold":
		return true
	default:
		return false
	}
}

func (s *Service) exchangeYuanbao(ctx context.Context, accountID string, userID int64, number int64, nonce string) (YinpiaoResult, error) {
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	var (
		result YinpiaoResult
		raced  exchangeAck
		replay bool
	)
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
		}
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if nonce != "" {
			if ack, ok := st.Exchanges[nonce]; ok {
				raced = ack
				replay = true
				return errExchangeReplay
			}
		}

		balance, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), wallet.AccountCurrency)
		if err != nil {
			return fmt.Errorf("economy: reading yuanbao balance: %w", err)
		}
		cost := number
		if cost <= 0 {
			cost = min(balance, yinpiaoDialogNum/yinpiaoPerYuanbao)
		}
		if cost <= 0 {
			return fmt.Errorf("economy: yuanbao exchange with no yuanbao: %w", wallet.ErrInsufficientFunds)
		}
		if cost > maxYuanbaoPerExchange {
			return fmt.Errorf("%w: cost %d yuanbao exceeds single exchange limit", ErrExchangeLimit, cost)
		}
		if balance < cost {
			return fmt.Errorf("economy: spending %d yuanbao (balance %d): %w", cost, balance, wallet.ErrInsufficientFunds)
		}
		add, ok := mulInt64(cost, yinpiaoPerYuanbao)
		if !ok {
			return fmt.Errorf("%w: yinpiao amount overflow", ErrInvalidRequest)
		}
		current := role.Currency("yinpiao")
		if next, overflow := addInt64(current, add); overflow || next < 0 {
			return fmt.Errorf("%w: yinpiao balance overflow", ErrInvalidRequest)
		}

		key, err := idempotencyKey()
		if err != nil {
			return err
		}
		if nonce != "" {
			key = "economy:exchange:" + accountID + ":" + roleBucket(userID) + ":" + nonce
		}
		debited, err := s.ledger.DebitInTx(ctx, tx.SQL, wallet.Entry{
			IdempotencyKey: key,
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       wallet.AccountCurrency,
			Amount:         cost,
			Reference:      "economy:exchange_yinpiao",
		})
		if err != nil {
			return fmt.Errorf("economy: spending %d yuanbao: %w", cost, err)
		}
		if debited.Replayed {
			// 钱包流水命中同一 nonce 的历史扣款 (角色档 ack 可能已被裁剪):
			// 不能再次发银票; 补回 ack 并回放结果。
			if nonce != "" {
				st.Exchanges[nonce] = exchangeAck{Get: add, Next: CurrencyCostYB, Cost: cost, At: time.Now().Unix()}
				pruneExchangeAcks(&st)
				if err := saveState(role, st); err != nil {
					return err
				}
			}
			result = YinpiaoResult{
				GetYinpiao:  add,
				NextYuanbao: CurrencyCostYB,
				CostYB:      cost,
				DataVer:     roleDataVer(role),
			}
			return tx.Save(ctx, role)
		}

		if _, err := role.AddCurrency("yinpiao", add, 0); err != nil {
			return fmt.Errorf("economy: granting %d yinpiao: %w", add, err)
		}
		role.SetInt(wallet.AccountCurrency, debited.Balance)
		// 客户端把 next_yuanbao 当作"下一次兑换的花费"(HomelandModule.lua),
		// 而不是余额; 返回下一次弹窗默认价, 否则二次点击会把余额当成本兑光。
		nextCost := CurrencyCostYB
		if nonce != "" {
			st.Exchanges[nonce] = exchangeAck{Get: add, Next: nextCost, Cost: cost, At: time.Now().Unix()}
			pruneExchangeAcks(&st)
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		result = YinpiaoResult{
			GetYinpiao:  add,
			NextYuanbao: nextCost,
			CostYB:      cost,
			DataVer:     bumpDataVer(role),
		}
		return tx.Save(ctx, role)
	})
	if errors.Is(err, errExchangeReplay) {
		if replay {
			role, loadErr := s.roles.Load(ctx, accountID, userID)
			if loadErr != nil {
				return YinpiaoResult{}, loadErr
			}
			return replayYinpiao(raced, roleDataVer(role), false), nil
		}
	}
	if err != nil {
		return YinpiaoResult{}, err
	}
	return result, nil
}

func (s *Service) exchangeCheque(ctx context.Context, accountID string, userID int64, number int64, kind, nonce string) (YinpiaoResult, error) {
	key, amount, err := chequeExchange(number, kind)
	if err != nil {
		return YinpiaoResult{}, err
	}

	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return YinpiaoResult{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	st, err := loadState(role)
	if err != nil {
		return YinpiaoResult{}, err
	}
	if nonce != "" {
		if ack, ok := st.Exchanges[nonce]; ok {
			return replayYinpiao(ack, roleDataVer(role), true), nil
		}
	}
	if role.ItemCount(key) < 1 {
		return YinpiaoResult{}, fmt.Errorf("economy: cheque %q not owned: %w", key, roledata.ErrInsufficientItem)
	}

	var result YinpiaoResult
	var raced exchangeAck
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if nonce != "" {
			if ack, ok := st.Exchanges[nonce]; ok {
				raced = ack
				return errExchangeReplay
			}
		}
		if _, err := role.SpendItem(key, 1); err != nil {
			return fmt.Errorf("economy: consuming cheque %q: %w", key, err)
		}
		if _, err := role.AddCurrency("yinpiao", amount, 0); err != nil {
			return fmt.Errorf("economy: granting %d yinpiao: %w", amount, err)
		}
		if nonce != "" {
			// 票据兑换没有"下一次元宝花费"; 回 0 而不是元宝余额。
			st.Exchanges[nonce] = exchangeAck{Get: amount, Next: 0, Cost: 0, At: time.Now().Unix()}
			pruneExchangeAcks(&st)
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		result = YinpiaoResult{
			GetYinpiao:  amount,
			NextYuanbao: 0,
			Cheque:      true,
			DataVer:     bumpDataVer(role),
		}
		return nil
	})
	if errors.Is(err, errExchangeReplay) {
		return replayYinpiao(raced, roleDataVer(role), true), nil
	}
	if err != nil {
		return YinpiaoResult{}, err
	}
	return result, nil
}

// chequeExchange 解析票据兑换: type 命中票据键时优先, 否则按 number 索引
// homemoney200/1500/2500/5000 (越界取第一档)。
func chequeExchange(number int64, kind string) (string, int64, error) {
	order := []string{"homemoney200", "homemoney1500", "homemoney2500", "homemoney5000"}
	amounts := map[string]int64{
		"homemoney200":  200,
		"homemoney1500": 1500,
		"homemoney2500": 2500,
		"homemoney5000": 5000,
	}
	if amount, ok := amounts[kind]; ok {
		return kind, amount, nil
	}
	idx := int64(0)
	if number >= 0 && number < int64(len(order)) {
		idx = number
	}
	key := order[idx]
	return key, amounts[key], nil
}

func replayYinpiao(ack exchangeAck, dataVer int64, cheque bool) YinpiaoResult {
	// 兼容旧存档里 next=余额 的凭据: 元宝兑换统一回下一次弹窗花费,
	// 票据兑换回 0 (客户端不读, 但不能是余额)。
	next := int64(0)
	if !cheque {
		next = CurrencyCostYB
	}
	return YinpiaoResult{
		GetYinpiao:  ack.Get,
		NextYuanbao: next,
		CostYB:      ack.Cost,
		DataVer:     dataVer,
		Cheque:      cheque,
	}
}

// refundYuanbao 在角色档写入失败时把已扣的元宝退回钱包。
func (s *Service) refundYuanbao(ctx context.Context, accountID string, userID int64, cost int64) error {
	if cost <= 0 {
		return nil
	}
	_, err := s.applyAccountCurrency(ctx, accountID, userID, cost)
	return err
}

// pruneExchangeAcks 只保留最近的凭据, 避免状态无限增长。
func pruneExchangeAcks(st *econState) {
	if len(st.Exchanges) <= maxExchangeAcks {
		return
	}
	type entry struct {
		key string
		at  int64
	}
	entries := make([]entry, 0, len(st.Exchanges))
	for key, ack := range st.Exchanges {
		entries = append(entries, entry{key: key, at: ack.At})
	}
	// 简单选择排序不需要, 只删除最旧的一批。
	for len(st.Exchanges) > maxExchangeAcks {
		oldest := 0
		for i := range entries {
			if entries[i].at < entries[oldest].at {
				oldest = i
			}
		}
		delete(st.Exchanges, entries[oldest].key)
		entries = append(entries[:oldest], entries[oldest+1:]...)
	}
}

// normalizeItemAmounts 校验并合并兑换清单: 条目数、数量与重复 id。
func normalizeItemAmounts(rows []ItemAmount) ([]ItemAmount, error) {
	if len(rows) > maxExchangeEntries {
		return nil, fmt.Errorf("%w: too many exchange entries", ErrExchangeLimit)
	}
	merged := map[string]int64{}
	order := make([]string, 0, len(rows))
	for _, row := range rows {
		id := strings.TrimSpace(row.ID)
		if id == "" {
			return nil, fmt.Errorf("%w: empty item id in exchange list", ErrInvalidRequest)
		}
		if row.Num <= 0 || row.Num > maxExchangeNum {
			return nil, fmt.Errorf("%w: item %q amount %d out of range", ErrExchangeLimit, id, row.Num)
		}
		if _, ok := merged[id]; !ok {
			order = append(order, id)
		}
		next, overflow := addInt64(merged[id], row.Num)
		if overflow || next > maxExchangeNum {
			return nil, fmt.Errorf("%w: item %q total amount out of range", ErrExchangeLimit, id)
		}
		merged[id] = next
	}
	out := make([]ItemAmount, 0, len(order))
	for _, id := range order {
		out = append(out, ItemAmount{ID: id, Num: merged[id]})
	}
	return out, nil
}

func mulInt64(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a == math.MinInt64 || b == math.MinInt64 {
		return 0, false
	}
	result := a * b
	if result/b != a {
		return 0, false
	}
	return result, true
}
