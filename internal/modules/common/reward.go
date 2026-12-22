package common

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	maxRewardEntries  = 32
	maxRewardAmount   = int64(1_000_000_000_000)
	maxRewardIDLength = 128
	rewardItemKey     = "item"
)

// parsedReward 是经过校验的 deal_reward 载荷。
type parsedReward struct {
	RID      string
	TransID  string
	Currency map[string]int64
	Items    map[string]int64
}

// DealReward 实现 POST /api/v5/deal_reward (CommonController::reward)。
func (s *Service) DealReward(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	rewardType := textParam(params, "reward_type", "rewardType")
	action := textParam(params, "action_type", "actionType")
	if rewardType == "" || action == "" {
		return nil, fail(codeBusiness, "invalid param")
	}
	if boundedID(rewardType, maxRewardIDLength) == "" || !actionAllowed(action) {
		return nil, fail(codeBusiness, "wrong_type")
	}

	raw, hasPayload := params["reward_data"]
	if !hasPayload {
		raw = params["rewardData"]
		_, hasPayload = params["rewardData"]
	}
	var payload *parsedReward
	if hasPayload {
		parsed, err := parseRewardData(raw)
		if err != nil {
			return nil, err
		}
		payload = parsed
	}

	switch action {
	case "info":
		return s.rewardInfo(ctx, accountID, userID, rewardType, payload, params)
	case "receive":
		if payload == nil || payload.empty() {
			return nil, fail(codeBusiness, "没有奖励可以领取")
		}
		return s.receiveReward(ctx, accountID, userID, rewardType, payload)
	case "rollback":
		if payload == nil {
			return nil, fail(codeBusiness, "invalid param")
		}
		return s.rollbackReward(ctx, accountID, userID, rewardType, payload)
	}
	return nil, fail(codeBusiness, "wrong_type")
}

func actionAllowed(action string) bool {
	switch action {
	case "info", "receive", "rollback":
		return true
	}
	return false
}

// rewardInfo 返回还没领取的奖励内容; 官方从 tbl_reward_detail 汇总,
// 本模块以收到的 reward_data 或已存回执为准。
func (s *Service) rewardInfo(ctx context.Context, accountID string, userID int64, rewardType string, payload *parsedReward, params map[string]any) (map[string]any, error) {
	var out map[string]any
	rid := ""
	if payload != nil {
		rid = payload.RID
	} else {
		rid = textParam(params, "rid")
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	if rid != "" {
		key := receiptKey(rewardType, rid)
		if receipt := st.Rewards[key]; receipt != nil && !receipt.RolledBack {
			if data := decodeStored(receipt.Data); data != nil {
				return data, nil
			}
		}
	}
	if payload == nil {
		return nil, fail(codeBusiness, "你没有奖励可以领取")
	}
	out = payload.data()
	if out == nil {
		return nil, fail(codeBusiness, "你没有奖励可以领取")
	}
	return out, nil
}

// receiveReward 校验载荷后发放奖励; reward_type:rid (或 trans_id) 只发一次。
func (s *Service) receiveReward(ctx context.Context, accountID string, userID int64, rewardType string, payload *parsedReward) (map[string]any, error) {
	key := receiptKey(rewardType, payload.RID)
	var creditedYuanbao int64
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		receipt := st.Rewards[key]
		if receipt != nil && !receipt.RolledBack && receipt.Payload != "" {
			if replay := decodeStored(receipt.Payload); replay != nil {
				return replay, nil
			}
		}
		receiptCycle := int64(0)
		if receipt != nil {
			receiptCycle = receipt.Cycle
			if receipt.RolledBack {
				receiptCycle++
			}
		}
		entries := make([]rewardEntry, 0, len(payload.Currency)+len(payload.Items))
		for _, id := range sortedKeys(payload.Currency) {
			amount := payload.Currency[id]
			if amount <= 0 {
				continue
			}
			if id != wallet.AccountCurrency {
				if _, err := role.AddCurrency(id, amount, 0); err != nil {
					return nil, fail(codeBusiness, "领取失败")
				}
			}
			entries = append(entries, rewardEntry{Kind: "currency", ID: id, Amount: amount})
		}
		for _, id := range sortedKeys(payload.Items) {
			amount := payload.Items[id]
			if amount <= 0 {
				continue
			}
			if !grantRoleItem(role, id, amount) {
				return nil, fail(codeBusiness, "领取失败")
			}
			entries = append(entries, rewardEntry{Kind: "item", ID: id, Amount: amount})
		}
		if amount := payload.Currency[wallet.AccountCurrency]; amount > 0 {
			creditKey := fmt.Sprintf("%s:receive:%d:%s", key, receiptCycle, uniqueLedgerSuffix())
			if _, err := s.addCurrency(ctx, role, accountID, userID, wallet.AccountCurrency, amount, creditKey, "common reward"); err != nil {
				return nil, fail(codeBusiness, "领取失败")
			}
			creditedYuanbao = amount
		}
		out := payload.data()
		if receipt == nil {
			receipt = &rewardReceipt{}
			st.Rewards[key] = receipt
		}
		receipt.Payload = storeMap(out)
		receipt.Data = storeMap(out)
		receipt.Entries = entries
		receipt.RolledBack = false
		receipt.Cycle = receiptCycle
		receipt.At = s.now().Unix()
		return out, nil
	})
	if err != nil {
		if creditedYuanbao > 0 {
			s.rollbackLedgerCredit(ctx, accountID, userID, creditedYuanbao, key)
		}
		return nil, err
	}
	return result, nil
}

// rollbackReward 反向执行已记录的发放明细; 重复回滚直接成功。
func (s *Service) rollbackReward(ctx context.Context, accountID string, userID int64, rewardType string, payload *parsedReward) (map[string]any, error) {
	key := receiptKey(rewardType, payload.RID)
	var debitedYuanbao int64
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		receipt := st.Rewards[key]
		if receipt == nil {
			return nil, fail(codeBusiness, "回滚失败")
		}
		if receipt.RolledBack {
			return map[string]any{}, nil
		}
		for _, entry := range receipt.Entries {
			if entry.Amount <= 0 {
				continue
			}
			switch entry.Kind {
			case "currency":
				if entry.ID == wallet.AccountCurrency {
					continue
				}
				if _, err := role.SpendCurrency(entry.ID, entry.Amount); err != nil {
					return nil, fail(codeBusiness, "回滚失败")
				}
			case "item":
				if _, err := role.SpendItem(entry.ID, entry.Amount); err != nil {
					return nil, fail(codeBusiness, "回滚失败")
				}
			}
		}
		for _, entry := range receipt.Entries {
			if entry.Kind != "currency" || entry.ID != wallet.AccountCurrency || entry.Amount <= 0 {
				continue
			}
			rollbackKey := fmt.Sprintf("%s:rollback:%d:%s", key, receipt.Cycle, uniqueLedgerSuffix())
			if _, err := s.spendCurrency(ctx, role, accountID, userID, wallet.AccountCurrency, entry.Amount, rollbackKey, "common reward rollback"); err != nil {
				return nil, fail(codeBusiness, "回滚失败")
			}
			debitedYuanbao = entry.Amount
		}
		receipt.RolledBack = true
		receipt.Payload = ""
		receipt.At = s.now().Unix()
		return map[string]any{}, nil
	})
	if err != nil {
		if debitedYuanbao > 0 {
			if _, creditErr := s.ledger.Credit(ctx, wallet.Entry{
				IdempotencyKey: s.walletKey(key+":rollback:refund:"+uniqueLedgerSuffix(), accountID, userID, wallet.AccountCurrency, "credit"),
				AccountID:      accountID,
				RoleID:         roleBucket(userID),
				Currency:       wallet.AccountCurrency,
				Amount:         debitedYuanbao,
				Reference:      "common reward rollback refund",
			}); creditErr != nil {
				s.log.Error("common: refunding reward rollback", "err", boundedMessage(creditErr))
			}
		}
		return nil, err
	}
	return result, nil
}

// rollbackLedgerCredit 在角色存档失败后回冲已经入账的元宝。
func (s *Service) rollbackLedgerCredit(ctx context.Context, accountID string, userID int64, amount int64, key string) {
	if amount <= 0 {
		return
	}
	if _, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: s.walletKey(key+":receive:undo:"+uniqueLedgerSuffix(), accountID, userID, wallet.AccountCurrency, "debit"),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "common reward undo",
	}); err != nil {
		s.log.Error("common: undoing reward credit", "err", boundedMessage(err))
	}
}

func receiptKey(rewardType, rid string) string {
	return rewardType + "|" + rid
}

// parseRewardData 校验客户端/后台传入的 reward_data。
func parseRewardData(raw any) (*parsedReward, error) {
	if text, ok := raw.(string); ok {
		var decoded any
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		if err := decoder.Decode(&decoded); err != nil {
			return nil, fail(codeBusiness, "invalid param")
		}
		raw = decoded
	}
	object, ok := raw.(map[string]any)
	if !ok || object == nil {
		return nil, fail(codeBusiness, "invalid param")
	}
	out := &parsedReward{Currency: map[string]int64{}, Items: map[string]int64{}}
	out.RID = textParam(object, "rid", "reward_id", "rewardId")
	out.TransID = textParam(object, "trans_id", "transId")
	if out.RID == "" {
		out.RID = out.TransID
	}
	if out.RID == "" || len(out.RID) > maxRewardIDLength || boundedID(out.RID, maxRewardIDLength) == "" {
		return nil, fail(codeBusiness, "invalid param")
	}
	if value, ok := object["currency"]; ok {
		entries, err := parseRewardEntries(value)
		if err != nil {
			return nil, err
		}
		out.Currency = entries
	}
	for _, name := range []string{"item", "items", "goods"} {
		value, ok := object[name]
		if !ok {
			continue
		}
		entries, err := parseRewardEntries(value)
		if err != nil {
			return nil, err
		}
		for id, amount := range entries {
			out.Items[id] = amount
		}
	}
	return out, nil
}

// empty 表示载荷只有 rid, 没有任何可发放内容。
func (p *parsedReward) empty() bool {
	return p == nil || (len(p.Currency) == 0 && len(p.Items) == 0)
}

func parseRewardEntries(raw any) (map[string]int64, error) {
	object, ok := raw.(map[string]any)
	if !ok || object == nil {
		return nil, fail(codeBusiness, "invalid param")
	}
	if len(object) > maxRewardEntries {
		return nil, fail(codeBusiness, "invalid param")
	}
	out := make(map[string]int64, len(object))
	var total int64
	for rawID, rawAmount := range object {
		id := boundedID(rawID, 64)
		if id == "" {
			return nil, fail(codeBusiness, "invalid param")
		}
		amount, ok := toInt64(rawAmount)
		if !ok {
			return nil, fail(codeBusiness, "invalid param")
		}
		if amount < 0 {
			amount = -amount
		}
		if amount <= 0 || amount > maxRewardAmount {
			return nil, fail(codeBusiness, "invalid param")
		}
		if total > math.MaxInt64-amount {
			return nil, fail(codeBusiness, "invalid param")
		}
		total += amount
		out[id] = amount
	}
	return out, nil
}

// data 转回官方 getRewardInfo 的 {rid,currency{,item}} 形态。
func (p *parsedReward) data() map[string]any {
	if p == nil {
		return nil
	}
	out := map[string]any{"rid": p.RID}
	if len(p.Currency) > 0 {
		currency := make(map[string]any, len(p.Currency))
		for id, amount := range p.Currency {
			currency[id] = amount
		}
		out["currency"] = currency
	}
	if len(p.Items) > 0 {
		items := make(map[string]any, len(p.Items))
		for id, amount := range p.Items {
			items[id] = amount
		}
		out[rewardItemKey] = items
	}
	return out
}

func sortedKeys(values map[string]int64) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
