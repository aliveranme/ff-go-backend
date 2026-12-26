package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// currencyItems 是官方物品表里"本身是货币"的 itemId。
// 与 wallet.currencies / fz_api/store.py 的 CURRENCIES 保持一致:
// 这些 id 必须入货币账, 不能塞进背包。
var currencyItems = map[string]struct{}{
	"amartial": {}, "bmartial": {}, "cmartial": {}, "dmartial": {},
	"jinchanzhu": {}, "canyechoice": {}, "canyechoice2": {}, "liujinye": {},
	"skillUpItem01": {}, "skillUpItem02": {}, "skillUpItem03": {}, "skillUpItem04": {},
	"skillUpItem05": {}, "skillUpItem06": {}, "skillUpItem07": {}, "skillUpItem08": {},
	"zongheng": {}, "ningshendan": {}, "yinpiao": {}, "yuanbao": {}, "bianpao": {}, "miyao": {},
	"jiaozi": {}, "prewxplus": {}, "tenyearscoin": {}, "tenyearscoin2": {},
	"meditateenergy": {}, "cangwuling": {}, "jiaochangcoin": {},
	"money": {}, "mingbi": {}, "gbpoint": {}, "renown": {}, "reputation": {}, "donate": {},
	"sgbpoint": {}, "gongxian": {}, "gongxiandian": {},
	"bmaterials1": {}, "bmaterials2": {}, "bmaterials3": {},
	"bmaterials4": {}, "bmaterials5": {}, "bmaterials6": {},
	"meiyu": {}, "prestige": {},
	"duobaoling": {}, "jianghuling": {}, "wuxueminglu": {},
	"yirenitem1": {}, "baifangmingtie": {},
	"xiangnang": {}, "baiduo": {}, "fukuyaoshi": {}, "haoyuntongbao": {},
	"dreamCoins": {}, "dreamYiYu": {},
	"spcl":    {},
	"molizhu": {}, "zhounianqin_jf": {}, "zhounianqin_cz": {}, "zjjifen": {}, "zhenpinquan1": {},
}

// roleBucket 是钱包的角色级币种分桶键。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// balance 读取某币种余额。元宝的真源是钱包, 其它币种在角色档。
func (s *Service) balance(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string) (int64, error) {
	if currency == wallet.AccountCurrency {
		return s.ledger.Balance(ctx, accountID, roleBucket(userID), currency)
	}
	return role.Currency(currency), nil
}

// addCurrency 入账某币种（元宝走钱包, 并同步角色档镜像）。
func (s *Service) addCurrency(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string, amount int64, key, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, role, accountID, userID, currency)
	}
	if currency == wallet.AccountCurrency {
		result, err := s.ledger.Credit(ctx, wallet.Entry{
			IdempotencyKey: s.walletKey(key, accountID, userID, currency, "credit"),
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       currency,
			Amount:         amount,
			Reference:      reference,
		})
		if err != nil {
			return 0, fmt.Errorf("activity: crediting %d %s: %w", amount, currency, err)
		}
		role.SetInt(currency, result.Balance)
		return result.Balance, nil
	}
	return role.AddCurrency(currency, amount, 0)
}

// spendCurrency 扣某币种; 余额不足时返回 ErrInsufficientToken/ErrInsufficientYuanbao。
func (s *Service) spendCurrency(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string, amount int64, key, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, role, accountID, userID, currency)
	}
	if currency == wallet.AccountCurrency {
		have, err := s.balance(ctx, role, accountID, userID, currency)
		if err != nil {
			return 0, err
		}
		if have < amount {
			return 0, failf(codeBusiness, ErrInsufficientYuanbao, "元宝不足（需要 %d，现有 %d）", amount, have)
		}
		result, err := s.ledger.Debit(ctx, wallet.Entry{
			IdempotencyKey: s.walletKey(key, accountID, userID, currency, "debit"),
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       currency,
			Amount:         amount,
			Reference:      reference,
		})
		if err != nil {
			return 0, fmt.Errorf("activity: spending %d %s: %w", amount, currency, err)
		}
		role.SetInt(currency, result.Balance)
		return result.Balance, nil
	}
	left, err := role.SpendCurrency(currency, amount)
	if err != nil {
		return 0, failf(codeBusiness, ErrInsufficientToken, "%s不足（需要 %d）", s.displayCurrency(currency), amount)
	}
	return left, nil
}

// displayCurrency 返回客户端币种名。
func (s *Service) displayCurrency(currency string) string {
	return s.content.currencyMeta(currency).Name
}

// walletKey 生成幂等键; key 为空时按时间生成（仅用于不会重放的入账）。
func (s *Service) walletKey(key, accountID string, userID int64, currency, direction string) string {
	if key != "" {
		return key
	}
	return fmt.Sprintf("activity:%s:%s:%d:%s:%d", direction, accountID, userID, currency, time.Now().UnixNano())
}

// shopReward 构造 A1 发货条目: `id` 是商品表键（客户端 fromNetworkGrantGoods 用）。
func (s *Service) shopReward(gid string, num int64) map[string]any {
	good, ok := s.content.storeGood(gid)
	if !ok {
		return nil
	}
	if num < 1 {
		num = 1
	}
	return map[string]any{
		"id": gid, "num": num, "number": num,
		"name": good.Name, "itemId": good.ItemID, "icon": good.Icon,
		"type": 1, "itype": good.IType,
	}
}

// grantGood 按商品表键真发奖励。
//
// 商品键与 itemId 两种入参都接受（与 Python 的 _grant_shop 一致）: 先按商品键查,
// 查不到再按 itemId 反查。未知商品直接回业务错误, 绝不假装成功。
func (s *Service) grantGood(ctx context.Context, role *roledata.Role, accountID string, userID int64, gid string, num int64, key, reference string) error {
	if num <= 0 {
		return failf(codeBusiness, ErrInvalidRequest, "奖励数量无效")
	}
	good, ok := s.content.storeGood(gid)
	if !ok {
		for id, candidate := range s.content.Store {
			if candidate.ItemID == gid {
				gid, good, ok = id, candidate, true
				break
			}
		}
	}
	if !ok {
		return failf(codeBusiness, ErrUnknownGoods, "奖励商品不存在（%s）", gid)
	}
	switch {
	case gid == "400017" || good.ItemID == "yxjianghuling1":
		_, err := s.addCurrency(ctx, role, accountID, userID, "jianghuling", num, key, reference)
		return err
	case gid == "400003" || good.ItemID == "accpoint":
		return grantFistResource(role, "accpoint", num)
	case gid == "400008" || good.ItemID == "characterPoint":
		return grantFistResource(role, "characterPoint", num)
	}
	if _, isCurrency := currencyItems[good.ItemID]; isCurrency {
		_, err := s.addCurrency(ctx, role, accountID, userID, good.ItemID, num, key, reference)
		return err
	}
	role.AddItem(good.ItemID, num)
	return nil
}

// grantFistResource 把固身元气/特性见解写进拳脚账。
//
// fist 模块的 state 以 JSON 字符串存在角色档 `_fist`, 这里保留未知字段,
// 只递增目标数值字段。拳脚模块目前没有对外的发放 API, 又没有独立表,
// 因此在同一次 roledata.Update 内做最小写入（doc.go 记录了该耦合）。
func grantFistResource(role *roledata.Role, key string, num int64) error {
	doc := map[string]any{}
	if raw := role.String("_fist"); raw != "" {
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil {
			return fmt.Errorf("activity: decoding fist state: %w", ErrCorruptState)
		}
	}
	current := number(doc[key])
	if n, ok := doc[key].(json.Number); ok {
		current, _ = n.Int64()
	}
	doc[key] = current + num
	encoded, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("activity: encoding fist state: %w", err)
	}
	role.SetString("_fist", string(encoded))
	return nil
}

// ownedItem 返回角色背包里某物品数量。
func ownedItem(role *roledata.Role, itemID string) int64 {
	return role.ItemCount(itemID)
}

// spendItem 扣除角色背包物品; 不足时回 ErrInsufficientItem。
func spendItem(role *roledata.Role, itemID string, num int64) (int64, error) {
	left, err := role.SpendItem(itemID, num)
	if err != nil {
		return 0, failf(codeBusiness, ErrInsufficientItem, "数量不足（需要 %d）", num)
	}
	return left, nil
}

// cur 构造 `{id,name,count}` 形态的币种对象。
func (s *Service) cur(id, name string, count int64) map[string]any {
	return map[string]any{"id": id, "name": name, "count": count}
}

// rewardGoods 构造仅用于显示的 `{id=商品表键,num}`。
func rewardGoods(gid string, num int64) map[string]any {
	if num < 1 {
		num = 1
	}
	return map[string]any{"id": gid, "num": num}
}

// emailParam 读取官方 is_email/isEmail 参数 (数字 0/1 或布尔)。
func emailParam(params map[string]any) bool {
	for _, key := range []string{"is_email", "isEmail"} {
		value, ok := params[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case bool:
			return typed
		case float64:
			return typed != 0
		case int:
			return typed != 0
		case int64:
			return typed != 0
		case json.Number:
			if parsed, err := typed.Int64(); err == nil {
				return parsed != 0
			}
		case string:
			return strings.TrimSpace(typed) == "1" || strings.EqualFold(strings.TrimSpace(typed), "true")
		}
	}
	return false
}

// grantGoodWithEmail 按 is_email 走官方发货通道: 货币/属性/月卡类仍直接入账,
// 普通物品在 is_email=true 时经江湖游驿邮件发放。
func (s *Service) grantGoodWithEmail(ctx context.Context, role *roledata.Role, accountID string, userID int64, gid string, num int64, key, reference string, isEmail bool) (bool, error) {
	if !isEmail || s.mail == nil {
		return false, s.grantGood(ctx, role, accountID, userID, gid, num, key, reference)
	}
	switch gid {
	case "400017", "400003", "400008":
		return false, s.grantGood(ctx, role, accountID, userID, gid, num, key, reference)
	}
	good, ok := s.content.storeGood(gid)
	if !ok {
		for id, candidate := range s.content.Store {
			if candidate.ItemID == gid {
				gid, good, ok = id, candidate, true
				break
			}
		}
	}
	if !ok {
		return false, failf(codeBusiness, ErrUnknownGoods, "奖励商品不存在（%s）", gid)
	}
	if _, currency := currencyItems[good.ItemID]; currency || good.IType == 8 {
		return false, s.grantGood(ctx, role, accountID, userID, gid, num, key, reference)
	}
	switch good.ItemID {
	case "yxjianghuling1", "accpoint", "characterPoint":
		return false, s.grantGood(ctx, role, accountID, userID, gid, num, key, reference)
	}
	if _, err := s.mail.Deliver(ctx, accountID, userID, "活动奖励",
		"物品已达上限，已发放至邮箱，请及时领取。",
		[]mailbox.SystemItem{{ID: good.ItemID, Num: num}}); err != nil {
		return false, fmt.Errorf("activity: mailing %q: %w", good.ItemID, err)
	}
	return true, nil
}
