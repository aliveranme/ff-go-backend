package economy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	// DefaultItemLimit 对应 fz_api/items_currency.py 的 DEFAULT_LIMIT:
	// 客户端资源表没有给这些服务端物品登记上限, 缺省按 99 回给 limit。
	DefaultItemLimit int64 = 99

	// DefaultCurrencyVersion 对应客户端 Role.lua 的 currencyVersion 初值。
	DefaultCurrencyVersion int64 = 1

	// CurrencyCostYB 是元宝兑换银票弹窗显示的价格:
	// ceil(YINPIAO_DIALOG_NUM / YINPIAO_PER_YUANBAO) = ceil(50 / 10)。
	CurrencyCostYB int64 = 5

	// CurrencyLimitUnknown 是缺省 limitNumber。Python 读不到货币管理表时同样回 -1;
	// 客户端把它直接拼进 "number/limitNumber" 文本, 所以必须是数字。
	CurrencyLimitUnknown int64 = -1

	currencyVersionKey = "currencyVersion"
	grantLogKey        = "_economyGrants"
)

// Service 是经济模块的领域入口: 物品账在角色档, 元宝账在钱包。
type Service struct {
	roles  *roledata.Service
	ledger *wallet.Ledger
}

// NewService 构造经济服务; 两个依赖都必须非空。
func NewService(roles *roledata.Service, ledger *wallet.Ledger) *Service {
	return &Service{roles: roles, ledger: ledger}
}

// Item 是客户端 getItemCount/addItemCount 认的一条服务端物品。
// DataVer 来自角色档的 dataVer 字段 (缺省 1), 只用于响应回显。
type Item struct {
	ItemID  string
	Count   int64
	Limit   int64
	DataVer int64
}

// ItemMap 是服务端物品表快照。
type ItemMap struct {
	Items   []Item
	DataVer int64
}

// CurrencyDelta 是一次货币增减请求; Amount 为负表示扣除。
type CurrencyDelta struct {
	Currency string
	Amount   int64
}

// CurrencyView 是 view_currency_by_type 的领域结果。
type CurrencyView struct {
	Currency        string
	Number          int64
	LimitNumber     int64
	CostYB          int64
	Yuanbao         int64
	CurrencyVersion int64
	DataVer         int64
}

// CurrencyEntry 是 add_currency_* 应答里的 {value,count,desc} 对象。
// Value 是客户端上报的变动量, Count 是落账后的余额。
type CurrencyEntry struct {
	Value int64  `json:"value"`
	Count int64  `json:"count"`
	Desc  string `json:"desc"`
}

// CurrencyUpdate 是 update_currency_by_type 的领域结果。
type CurrencyUpdate struct {
	First           string
	Balances        map[string]int64
	CurrencyVersion int64
	ZJJiFen         int64
	DataVer         int64
}

// CurrencyGrant 是批量加货币 (add_currency_by_type) 的结果。
type CurrencyGrant struct {
	Balances map[string]int64
	DataVer  int64
}

// CurrencyNumberResult 是 add_currency_number 的结果。
type CurrencyNumberResult struct {
	Entries map[string]CurrencyEntry
	DataVer int64
}

// Item 返回某件服务端物品的当前数量; 不在档里时数量为 0。
func (s *Service) Item(ctx context.Context, accountID string, userID int64, itemID string) (Item, error) {
	itemID, err := cleanItemID(itemID)
	if err != nil {
		return Item{}, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return Item{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	return itemFromRole(role, itemID), nil
}

// ItemMap 返回角色档里全部物品堆, 按 itemId 排序。
//
// 容器顺序与 roledata 文档一致 (items → equips → ckitems → storage),
// 同一 itemId 只取最先命中的容器, 与 roledata.Role.ItemCount 语义一致。
func (s *Service) ItemMap(ctx context.Context, accountID string, userID int64) (ItemMap, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return ItemMap{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	counts := itemCounts(role)
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	items := make([]Item, 0, len(ids))
	dataVer := roleDataVer(role)
	for _, id := range ids {
		items = append(items, Item{
			ItemID:  id,
			Count:   counts[id],
			Limit:   DefaultItemLimit,
			DataVer: dataVer,
		})
	}
	return ItemMap{Items: items, DataVer: dataVer}, nil
}

// AddItem 增减服务端物品并返回新数量; delta < 0 时不够则返回包装了
// roledata.ErrInsufficientItem 的错误且不改档。
//
// 钱包注册表里的货币键 (skillUpItemNN/amartial/money 等) 写角色档货币字段,
// 不进 items 堆叠 (否则客户端查无物品模板, 武学/续卷系统也扣不到)。
func (s *Service) AddItem(ctx context.Context, accountID string, userID int64, itemID string, delta int64) (Item, error) {
	itemID, err := cleanItemID(itemID)
	if err != nil {
		return Item{}, err
	}
	if delta == 0 {
		return s.Item(ctx, accountID, userID, itemID)
	}
	if IsKnownCurrency(itemID) {
		return s.addCurrencyItem(ctx, accountID, userID, itemID, delta)
	}

	var item Item
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		if delta < 0 {
			if _, err := role.SpendItem(itemID, -delta); err != nil {
				return fmt.Errorf("economy: spending %d of item %q: %w", -delta, itemID, err)
			}
		} else {
			role.AddItem(itemID, delta)
		}
		item = itemFromRole(role, itemID)
		return nil
	})
	if err != nil {
		return Item{}, fmt.Errorf("economy: updating item %q for %q/%d: %w", itemID, accountID, userID, err)
	}
	return item, nil
}

// addCurrencyItem 把以物品形态上报的货币增减写到角色档货币字段;
// 元宝仍走账号钱包 (mutateCurrencies 的单一事务)。
func (s *Service) addCurrencyItem(ctx context.Context, accountID string, userID int64, currency string, delta int64) (Item, error) {
	if currency == wallet.AccountCurrency {
		balances, _, dataVer, err := s.mutateCurrencies(ctx, accountID, userID, mutation{
			deltas: []CurrencyDelta{{Currency: currency, Amount: delta}},
		})
		if err != nil {
			return Item{}, fmt.Errorf("economy: updating item %q for %q/%d: %w", currency, accountID, userID, err)
		}
		return Item{ItemID: currency, Count: balances[currency], Limit: DefaultItemLimit, DataVer: dataVer}, nil
	}
	var item Item
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		var next int64
		var err error
		if delta < 0 {
			next, err = role.SpendCurrency(currency, -delta)
		} else {
			next, err = role.AddCurrency(currency, delta, 0)
		}
		if err != nil {
			return fmt.Errorf("economy: changing currency %q: %w", currency, err)
		}
		item = Item{ItemID: currency, Count: next, Limit: DefaultItemLimit, DataVer: roleDataVer(role)}
		return nil
	})
	if err != nil {
		return Item{}, fmt.Errorf("economy: updating item %q for %q/%d: %w", currency, accountID, userID, err)
	}
	return item, nil
}

// SpendItem 扣除 count 件物品, 语义是 AddItem(-count)。
func (s *Service) SpendItem(ctx context.Context, accountID string, userID int64, itemID string, count int64) (Item, error) {
	if count < 0 {
		if count == math.MinInt64 {
			return Item{}, fmt.Errorf("economy: item count overflow: %w", ErrInvalidRequest)
		}
		count = -count
	}
	if count == 0 {
		return s.Item(ctx, accountID, userID, itemID)
	}
	return s.AddItem(ctx, accountID, userID, itemID, -count)
}

// CurrencyView 读取货币余额。元宝读账号钱包, 其它币种读角色档。
func (s *Service) CurrencyView(ctx context.Context, accountID string, userID int64, currency string) (CurrencyView, error) {
	currency = strings.TrimSpace(currency)
	if currency == "" {
		return CurrencyView{}, fmt.Errorf("economy: empty currency name: %w", ErrInvalidRequest)
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return CurrencyView{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	yuanbao, err := s.accountBalance(ctx, accountID, userID)
	if err != nil {
		return CurrencyView{}, err
	}

	number := role.Currency(currency)
	if currency == wallet.AccountCurrency {
		number = yuanbao
	}
	return CurrencyView{
		Currency:        currency,
		Number:          number,
		LimitNumber:     CurrencyLimitUnknown,
		CostYB:          CurrencyCostYB,
		Yuanbao:         yuanbao,
		CurrencyVersion: roleCurrencyVersion(role),
		DataVer:         roleDataVer(role),
	}, nil
}

// UpdateCurrencies 实现 update_currency_by_type: action 为 add/remove,
// 多个币种按请求顺序结算。addType 命中派遣奖励形态时 120 秒内只发一次,
// 重复请求返回包装了 ErrDuplicateGrant 的错误 (官方 errcode 2)。
func (s *Service) UpdateCurrencies(ctx context.Context, accountID string, userID int64, action string, deltas []CurrencyDelta, addType string) (CurrencyUpdate, error) {
	if len(deltas) == 0 {
		return CurrencyUpdate{}, fmt.Errorf("economy: empty currency request: %w", ErrInvalidRequest)
	}
	sign, err := actionSign(action)
	if err != nil {
		return CurrencyUpdate{}, err
	}

	changes := make([]CurrencyDelta, 0, len(deltas))
	for _, delta := range deltas {
		currency, err := normalizeCurrency(delta.Currency)
		if err != nil {
			return CurrencyUpdate{}, err
		}
		amount, ok := scaleAmount(delta.Amount, sign)
		if !ok {
			return CurrencyUpdate{}, fmt.Errorf("economy: currency %q amount overflow: %w", currency, ErrInvalidRequest)
		}
		changes = append(changes, CurrencyDelta{Currency: currency, Amount: amount})
	}

	balances, version, dataVer, err := s.mutateCurrencies(ctx, accountID, userID, mutation{
		deltas:       changes,
		bumpVersion:  true,
		grantAddType: strings.TrimSpace(addType),
		grantSign:    sign,
	})
	if err != nil {
		return CurrencyUpdate{}, err
	}

	update := CurrencyUpdate{
		First:           changes[0].Currency,
		Balances:        balances,
		CurrencyVersion: version,
		DataVer:         dataVer,
	}
	if sign > 0 {
		if balance, ok := balances["zjjifen"]; ok {
			update.ZJJiFen = balance
		}
	}
	return update, nil
}

// GrantCurrencies 实现 add_currency_by_type: 每个条目按绝对值入账,
// 0 视作 1。元宝走钱包, 其它币种写角色档。
func (s *Service) GrantCurrencies(ctx context.Context, accountID string, userID int64, grants []CurrencyDelta) (CurrencyGrant, error) {
	changes := make([]CurrencyDelta, 0, len(grants))
	for _, grant := range grants {
		currency, err := normalizeCurrency(grant.Currency)
		if err != nil {
			return CurrencyGrant{}, err
		}
		amount := grant.Amount
		if amount < 0 {
			if amount == math.MinInt64 {
				return CurrencyGrant{}, fmt.Errorf("economy: currency %q amount overflow: %w", currency, ErrInvalidRequest)
			}
			amount = -amount
		}
		if amount == 0 {
			amount = 1
		}
		changes = append(changes, CurrencyDelta{Currency: currency, Amount: amount})
	}
	if len(changes) == 0 {
		return CurrencyGrant{}, fmt.Errorf("economy: empty currency request: %w", ErrInvalidRequest)
	}

	balances, _, dataVer, err := s.mutateCurrencies(ctx, accountID, userID, mutation{deltas: changes})
	if err != nil {
		return CurrencyGrant{}, err
	}
	return CurrencyGrant{Balances: balances, DataVer: dataVer}, nil
}

// GrantCurrencyNumbers 实现 add_currency_number: 带符号入账, 应答里
// Value 原样回显客户端上报的变动量, Count 是落账后的余额。
func (s *Service) GrantCurrencyNumbers(ctx context.Context, accountID string, userID int64, changes []CurrencyDelta) (CurrencyNumberResult, error) {
	if len(changes) == 0 {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return CurrencyNumberResult{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
		}
		return CurrencyNumberResult{Entries: map[string]CurrencyEntry{}, DataVer: roleDataVer(role)}, nil
	}

	applied := make([]CurrencyDelta, 0, len(changes))
	requested := make(map[string]int64, len(changes))
	for _, change := range changes {
		currency, err := normalizeCurrency(change.Currency)
		if err != nil {
			return CurrencyNumberResult{}, err
		}
		applied = append(applied, CurrencyDelta{Currency: currency, Amount: change.Amount})
		requested[currency] = change.Amount
	}

	balances, _, dataVer, err := s.mutateCurrencies(ctx, accountID, userID, mutation{deltas: applied})
	if err != nil {
		return CurrencyNumberResult{}, err
	}

	entries := make(map[string]CurrencyEntry, len(balances))
	for currency, balance := range balances {
		entries[currency] = CurrencyEntry{Value: requested[currency], Count: balance}
	}
	return CurrencyNumberResult{Entries: entries, DataVer: dataVer}, nil
}

// guajiRewardMax / guajiDailyCap 对应参考实现里师门挂机奖励的白名单与贡献点日上限。
var guajiRewardMax = map[string]int64{
	"prestige":     5000,
	"yinpiao":      1000000,
	"gongxiandian": 4000,
}

const guajiDailyCap int64 = 4000

// GrantGuajiRewards 处理 add_currency_number 的 addType=guajiTask 分支:
// 白名单校验、师门贡献日上限、以及掌门令生效时师门声望 +10%。
func (s *Service) GrantGuajiRewards(
	ctx context.Context,
	accountID string,
	userID int64,
	changes []CurrencyDelta,
	recordID string,
) (map[string]any, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("economy: empty guaji reward: %w", ErrInvalidRequest)
	}
	recordID = strings.TrimSpace(recordID)
	if len(recordID) > 120 {
		recordID = ""
	}
	now := time.Now()
	day := now.Add(-5 * time.Hour).Format("20060102")
	var payload map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if recordID != "" {
			if previous, ok := st.GuajiAwards[recordID]; ok && previous != nil {
				replay := make(map[string]any, len(previous))
				for key, value := range previous {
					replay[key] = value
				}
				replay["today_point"] = int64Value(ensureMap(ensureMap(role.Doc, "_shop"), "devote")["today"])
				replay["daily_cap"] = guajiDailyCap
				payload = replay
				return nil
			}
		}
		shop := ensureMap(role.Doc, "_shop")
		privilege := ensureMap(shop, "privilege")
		devote := ensureMap(shop, "devote")
		if text(devote["day"]) != day {
			devote["day"] = day
			devote["today"] = int64(0)
		}
		today := int64Value(devote["today"])
		shimenActive := int64Value(privilege["shimenbuff1_expired_time"]) > now.Unix()
		entries := make(map[string]any, len(changes))
		buff := map[string]any{}
		for _, change := range changes {
			limit, ok := guajiRewardMax[change.Currency]
			if !ok {
				return fmt.Errorf("economy: unsupported guaji currency %q: %w", change.Currency, ErrInvalidRequest)
			}
			amount := change.Amount
			if amount < 0 {
				return fmt.Errorf("economy: negative guaji reward %q=%d: %w", change.Currency, amount, ErrInvalidRequest)
			}
			if amount > limit {
				amount = limit
			}
			if change.Currency == "prestige" && amount > 0 && shimenActive {
				bonus := amount / 10
				if bonus > 0 {
					amount += bonus
					buff["shimenbuff1"] = bonus
				}
			}
			if change.Currency == "gongxiandian" {
				remaining := max(int64(0), guajiDailyCap-today)
				if amount > remaining {
					amount = remaining
				}
				today += amount
			}
			before := role.Currency(change.Currency)
			after := before
			if amount > 0 {
				next, err := role.AddCurrency(change.Currency, amount, 0)
				if err != nil {
					return fmt.Errorf("economy: granting guaji %q: %w", change.Currency, err)
				}
				after = next
			}
			entries[change.Currency] = map[string]any{"value": amount, "count": after, "desc": ""}
		}
		devote["today"] = today
		payload = map[string]any{
			"currency":    entries,
			"addType":     "guajiTask",
			"buff":        buff,
			"today_point": today,
			"daily_cap":   guajiDailyCap,
			"dataVer":     roleDataVer(role),
		}
		if recordID != "" {
			if len(st.GuajiAwards) >= 300 {
				for key := range st.GuajiAwards {
					delete(st.GuajiAwards, key)
					if len(st.GuajiAwards) < 300 {
						break
					}
				}
			}
			st.GuajiAwards[recordID] = payload
			if err := saveState(role, st); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("economy: updating guaji rewards for %q/%d: %w", accountID, userID, err)
	}
	return payload, nil
}

func ensureMap(parent map[string]any, key string) map[string]any {
	if child, ok := parent[key].(map[string]any); ok && child != nil {
		return child
	}
	child := make(map[string]any)
	parent[key] = child
	return child
}

func text(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}

func int64Value(value any) int64 {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	case json.Number:
		n, _ := typed.Int64()
		return n
	case string:
		var out int64
		if _, err := fmt.Sscan(typed, &out); err == nil {
			return out
		}
	}
	return 0
}

// mutation 是三类货币写入口共用的结算参数。
type mutation struct {
	deltas       []CurrencyDelta
	bumpVersion  bool
	grantAddType string
	grantSign    int64
}

// mutateCurrencies 先校验、再写钱包/角色档, 返回每个币种的最终余额、
// 货币版本与 dataVer。
//
// 元宝钱包流水与角色档在同一 SQLite 事务里提交 (roledata.InTransaction +
// wallet.*InTx): 任一角色档写入或保存失败都会连同钱包流水一起回滚,
// 不会出现"扣了元宝但角色档没落盘"或"加了币但钱包没扣"的半成品。
func (s *Service) mutateCurrencies(ctx context.Context, accountID string, userID int64, m mutation) (map[string]int64, int64, int64, error) {
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	var (
		balances map[string]int64
		version  int64
		dataVer  int64
	)
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
		}
		if err := checkGrant(role, m.grantAddType, m.grantSign); err != nil {
			return err
		}

		hasYuanbao := false
		yuanbaoDelta := int64(0)
		pending := make(map[string]int64)
		for _, delta := range m.deltas {
			if delta.Currency == wallet.AccountCurrency {
				hasYuanbao = true
				next, overflow := addInt64(yuanbaoDelta, delta.Amount)
				if overflow {
					return fmt.Errorf("economy: %s amount overflow: %w", delta.Currency, ErrInvalidRequest)
				}
				yuanbaoDelta = next
				continue
			}
			current, ok := pending[delta.Currency]
			if !ok {
				current = role.Currency(delta.Currency)
			}
			next, overflow := addInt64(current, delta.Amount)
			if overflow {
				return fmt.Errorf("economy: %s amount overflow: %w", delta.Currency, ErrInvalidRequest)
			}
			if next < 0 {
				return fmt.Errorf(
					"economy: spending %d %s (balance %d): %w",
					-next, delta.Currency, current, roledata.ErrInsufficientCurrency,
				)
			}
			pending[delta.Currency] = next
		}

		var yuanbao int64
		if hasYuanbao {
			yuanbao, err = s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), wallet.AccountCurrency)
			if err != nil {
				return fmt.Errorf("economy: reading yuanbao balance: %w", err)
			}
			if yuanbaoDelta != 0 {
				next, overflow := addInt64(yuanbao, yuanbaoDelta)
				if overflow {
					return fmt.Errorf("economy: %s amount overflow: %w", wallet.AccountCurrency, ErrInvalidRequest)
				}
				if next < 0 {
					return fmt.Errorf(
						"economy: spending %d %s (balance %d): %w",
						-next, wallet.AccountCurrency, yuanbao, wallet.ErrInsufficientFunds,
					)
				}
				key, err := idempotencyKey()
				if err != nil {
					return err
				}
				entry := wallet.Entry{
					IdempotencyKey: key,
					AccountID:      accountID,
					RoleID:         roleBucket(userID),
					Currency:       wallet.AccountCurrency,
					Amount:         absInt64(yuanbaoDelta),
					Reference:      "economy",
				}
				var result wallet.Result
				if yuanbaoDelta < 0 {
					result, err = s.ledger.DebitInTx(ctx, tx.SQL, entry)
					if err != nil {
						return fmt.Errorf("economy: spending %d yuanbao: %w", -yuanbaoDelta, err)
					}
				} else {
					result, err = s.ledger.CreditInTx(ctx, tx.SQL, entry)
					if err != nil {
						return fmt.Errorf("economy: granting %d yuanbao: %w", yuanbaoDelta, err)
					}
				}
				yuanbao = result.Balance
			}
		}

		balances = make(map[string]int64, len(m.deltas))
		for _, delta := range m.deltas {
			if delta.Currency == wallet.AccountCurrency {
				role.SetInt(wallet.AccountCurrency, yuanbao)
				balances[delta.Currency] = yuanbao
				continue
			}
			next, err := role.AddCurrency(delta.Currency, delta.Amount, 0)
			if err != nil {
				return fmt.Errorf("economy: changing currency %q: %w", delta.Currency, err)
			}
			balances[delta.Currency] = next
		}

		version = roleCurrencyVersion(role)
		if m.bumpVersion {
			version++
			role.SetInt(currencyVersionKey, version)
		}
		markGrant(role, m.grantAddType, m.grantSign)
		dataVer = roleDataVer(role)
		return tx.Save(ctx, role)
	})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("economy: updating currencies for %q/%d: %w", accountID, userID, err)
	}
	return balances, version, dataVer, nil
}

// YuanbaoBalance 返回账号级元宝钱包余额（saves 下载/上传投影到角色档）。
func (s *Service) YuanbaoBalance(ctx context.Context, accountID string, userID int64) (int64, error) {
	return s.accountBalance(ctx, accountID, userID)
}

// accountBalance 返回账号级元宝余额。
func (s *Service) accountBalance(ctx context.Context, accountID string, userID int64) (int64, error) {
	balance, err := s.ledger.Balance(ctx, accountID, roleBucket(userID), wallet.AccountCurrency)
	if err != nil {
		return 0, fmt.Errorf("economy: reading yuanbao balance: %w", err)
	}
	return balance, nil
}

// applyAccountCurrency 把一次元宝变动写进钱包账本。
func (s *Service) applyAccountCurrency(ctx context.Context, accountID string, userID int64, amount int64) (wallet.Result, error) {
	if amount == 0 {
		return wallet.Result{}, fmt.Errorf("economy: empty yuanbao change: %w", ErrInvalidRequest)
	}
	if amount == math.MinInt64 {
		return wallet.Result{}, fmt.Errorf("economy: yuanbao amount overflow: %w", ErrInvalidRequest)
	}

	key, err := idempotencyKey()
	if err != nil {
		return wallet.Result{}, err
	}
	entry := wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         absInt64(amount),
		Reference:      "economy",
	}
	if amount < 0 {
		result, err := s.ledger.Debit(ctx, entry)
		if err != nil {
			return wallet.Result{}, fmt.Errorf("economy: spending %d yuanbao: %w", -amount, err)
		}
		return result, nil
	}
	result, err := s.ledger.Credit(ctx, entry)
	if err != nil {
		return wallet.Result{}, fmt.Errorf("economy: granting %d yuanbao: %w", amount, err)
	}
	return result, nil
}

func (s *Service) ready() bool {
	return s != nil && s.roles != nil && s.ledger != nil
}

func itemFromRole(role *roledata.Role, itemID string) Item {
	return Item{
		ItemID:  itemID,
		Count:   role.ItemCount(itemID),
		Limit:   DefaultItemLimit,
		DataVer: roleDataVer(role),
	}
}

func cleanItemID(itemID string) (string, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return "", fmt.Errorf("economy: empty item id: %w", roledata.ErrInvalidKey)
	}
	return itemID, nil
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

func roleCurrencyVersion(role *roledata.Role) int64 {
	version := role.Int(currencyVersionKey)
	if version <= 0 {
		return DefaultCurrencyVersion
	}
	return version
}

func roleDataVer(role *roledata.Role) int64 {
	version := role.Int("dataVer")
	if version <= 0 {
		return 1
	}
	return version
}

func idempotencyKey() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("economy: generating idempotency key: %w", err)
	}
	return "economy:" + hex.EncodeToString(buf[:]), nil
}

// actionSign 把官方/Python 接受的动作归一成 +1/-1。
// Python 把 add 以外的未知动作都当加钱, 这里只接受明确的增/减别名,
// 免得动作拼错时静默加钱。
func actionSign(action string) (int64, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "add":
		return 1, nil
	case "remove", "sub", "cost", "reduce":
		return -1, nil
	default:
		return 0, fmt.Errorf("economy: unsupported currency action %q: %w", action, ErrInvalidRequest)
	}
}

func scaleAmount(amount, sign int64) (int64, bool) {
	if sign > 0 {
		return amount, true
	}
	if amount == math.MinInt64 {
		return 0, false
	}
	return -amount, true
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// addInt64 返回和, overflow 为 true 时结果无意义 (饱和到 MaxInt64 由调用方决定)。
func addInt64(a, b int64) (int64, bool) {
	sum := a + b
	if (b > 0 && sum < a) || (b < 0 && sum > a) {
		return 0, true
	}
	return sum, false
}

// toInt64 把 JSON 数字 (json.Number/float64) 与数字字符串转成整数。
func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return n, true
		}
		f, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return floatToInt64(f)
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return 0, false
		}
		return floatToInt64(f)
	case float64:
		return floatToInt64(typed)
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	default:
		return 0, false
	}
}

func floatToInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < math.MinInt64 || f > math.MaxInt64 {
		return 0, false
	}
	n := int64(f)
	if float64(n) != f {
		return 0, false
	}
	return n, true
}

// itemCounts 汇总角色档里的物品堆。
// 容器顺序与 roledata 包文档一致; 同一 itemId 只取最先命中的容器,
// 这与 roledata.Role.ItemCount 的语义保持一致。
func itemCounts(role *roledata.Role) map[string]int64 {
	out := make(map[string]int64)
	seen := make(map[string]struct{})
	for _, list := range itemLists(role.Doc) {
		counts := make(map[string]int64)
		for _, element := range list {
			object, ok := element.(map[string]any)
			if !ok {
				continue
			}
			itemID, _ := object["itemId"].(string)
			if itemID == "" {
				continue
			}
			count, ok := stackCount(object)
			if !ok {
				continue
			}
			sum, overflow := addInt64(counts[itemID], count)
			if overflow {
				sum = math.MaxInt64
			}
			counts[itemID] = sum
		}
		for itemID, count := range counts {
			if _, ok := seen[itemID]; ok {
				continue
			}
			seen[itemID] = struct{}{}
			out[itemID] = count
		}
	}
	return out
}

// itemLists 按 roledata 的优先级展开物品容器。
func itemLists(doc map[string]any) [][]any {
	var out [][]any
	appendField := func(key string) {
		value, ok := doc[key]
		if !ok || value == nil {
			return
		}
		switch typed := value.(type) {
		case []any:
			out = append(out, typed)
		case map[string]any:
			if key != "equips" && key != "storage" {
				return
			}
			names := make([]string, 0, len(typed))
			for name := range typed {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				if list, ok := typed[name].([]any); ok {
					out = append(out, list)
				}
			}
		}
	}
	appendField("items")
	appendField("equips")
	appendField("ckitems")
	appendField("storage")
	return out
}

// stackCount 认 count/total 两种数量写法, 与 roledata.stackOf 一致。
func stackCount(object map[string]any) (int64, bool) {
	for _, key := range []string{"count", "total"} {
		value, ok := object[key]
		if !ok {
			continue
		}
		count, ok := toInt64(value)
		if !ok || count < 0 {
			continue
		}
		return count, true
	}
	return 0, false
}

// checkGrant 判断派遣奖励 addType 是否在去重窗口内已经发过。
func checkGrant(role *roledata.Role, addType string, sign int64) error {
	if sign <= 0 || !grantAddType(addType) {
		return nil
	}
	log, _ := role.Doc[grantLogKey].(map[string]any)
	if log == nil {
		return nil
	}
	at, ok := toInt64(log[addType])
	if !ok {
		return nil
	}
	if timeSince(at) <= grantWindowSeconds {
		return fmt.Errorf("%w: addType=%s", ErrDuplicateGrant, addType)
	}
	return nil
}

// markGrant 记录这次派遣奖励已发, 同时清掉窗口外的旧键。
func markGrant(role *roledata.Role, addType string, sign int64) {
	if sign <= 0 || !grantAddType(addType) {
		return
	}
	log, _ := role.Doc[grantLogKey].(map[string]any)
	if log == nil {
		log = make(map[string]any)
		role.Doc[grantLogKey] = log
	}
	now := nowUnix()
	for key, value := range log {
		at, ok := toInt64(value)
		if !ok || timeSince(at) > grantWindowSeconds {
			delete(log, key)
		}
	}
	log[addType] = json.Number(strconv.FormatInt(now, 10))
}
