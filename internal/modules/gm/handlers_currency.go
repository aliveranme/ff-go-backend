package gm

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// handleTestCurrency 实现 TestController::testCurrency:
//
//	{currencyId, num, action(add|remove|set), dataVer}
//
// 官方 Currency::test 默认 num=100, action 缺省 add; 余额写唯一钱包账本。
func (m *Module) handleTestCurrency(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	currency := stringParam(body, "currencyId", "currency")
	if currency == "" {
		m.fail(w, r, 1, "缺少 currencyId")
		return
	}
	num, present, err := intParam(body, "num")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present {
		num = 100
	}
	action := stringParam(body, "action")
	account := officialAccount(r)
	userID := officialUser(r)
	balance, version, err := m.service.economyCurrencyChange(r.Context(), account, userID, currency, action, num)
	if strings.ToLower(strings.TrimSpace(action)) != "set" && isInsufficientCurrency(err) {
		// Official Currency::test ignores remove's false return and responds with
		// errcode=0 plus the unchanged getMine() balance. Keep that wire behavior;
		// the Python-only set extension retains explicit errors.
		if current, currentVersion, lookErr := m.service.economyCurrencyBalance(r.Context(), account, userID, currency); lookErr == nil {
			balance, version, err = current, currentVersion, nil
		}
	}
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if version <= 0 {
		version = m.service.nextDataVer()
	}
	m.ok(w, r, map[string]any{
		"num":             balance, // Official Currency::test response field.
		"currencyId":      currency,
		"balance":         balance, // Existing single-player client extension.
		"currencyVersion": version,
		"dataVer":         version,
	})
}

// handleTestCurrencyClear 实现 TestController::testCurrencyClear。官方清的是
// 货币测试日志/缓存, 本仓库钱包账本没有测试日志表, 因此只回成功, 不改任何余额。
func (m *Module) handleTestCurrencyClear(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"cleared": int64(0)})
}

// handleAddMartialCurrency 实现 ChallengeDungeonController::addMartialUpgradeCurrency:
// 武学四币各 +1000。
func (m *Module) handleAddMartialCurrency(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	balances := make(map[string]any, len(martialCurrencies))
	var version int64
	if m.service.economy != nil {
		deltas := make([]economy.CurrencyDelta, 0, len(martialCurrencies))
		for _, currency := range martialCurrencies {
			deltas = append(deltas, economy.CurrencyDelta{Currency: currency, Amount: 1000})
		}
		update, err := m.service.economy.UpdateCurrencies(r.Context(), account, userID, "add", deltas, "")
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		for _, currency := range martialCurrencies {
			balances[currency] = update.Balances[currency]
		}
		version = update.CurrencyVersion
	} else {
		for _, currency := range martialCurrencies {
			balance, err := m.service.credit(r.Context(), account, userID, currency, 1000, "gm-martial")
			if err != nil {
				m.failErr(w, r, err)
				return
			}
			balances[currency] = balance
		}
	}
	if version <= 0 {
		version = m.service.nextDataVer()
	}
	m.ok(w, r, map[string]any{
		"currency":        balances,
		"currencyVersion": version,
		"dataVer":         version,
	})
}

// handleAddZhaoCurrency 实现 ChallengeDungeonController::addSkillUpgradeCurrency:
// 24 种招式突破续卷各 +1000。官方写 Redis 计数器; 本仓库的物品唯一账本
// 是角色档 items, 因此一次 roledata.Update 原子发放。
func (m *Module) handleAddZhaoCurrency(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	if err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		for _, itemID := range breakthroughItems {
			role.AddItem(itemID, 1000)
		}
		return nil
	}); err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"items": len(breakthroughItems),
		"count": 1000,
	})
}

var rechargeYuanbao = map[int64]int64{
	1: 100,
	2: 320,
	3: 1080,
	4: 3200,
}

// handleChongzhi 实现 MessageController::testChongzhi:
// 1=6元 2=18元 3=60元 4=168元 5=江湖名士; `1/<productKey>` 是礼包。
func (m *Module) handleChongzhi(w http.ResponseWriter, r *http.Request) {
	rawType := pathValue(r, "type")
	key := pathValue(r, "key")
	rechargeType, err := pathInt(r, "type")
	if err != nil {
		m.fail(w, r, 1, "参数异常")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)

	if rechargeType == 5 {
		expiry, err := m.grantYueka(r.Context(), account, userID, 30)
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{
			"rechargeType":         rawType,
			"yuekaExpiredTime":     expiry,
			"privilegeExpiredTime": expiry,
		})
		return
	}
	if key != "" {
		// 礼包类充值没有映射到具体商品: 官方/私服都只记调试记录, 不伪造奖励。
		if err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			record := documentMap(role, "_gmGifts")
			record[m.service.today()+":"+rawType+":"+key] = m.service.now()
			return nil
		}); err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"rechargeType": rawType, "productKey": key, "granted": false})
		return
	}
	amount, ok := rechargeYuanbao[rechargeType]
	if !ok {
		m.fail(w, r, 1, "未知充值档位")
		return
	}
	var balance int64
	if m.service.economy != nil {
		update, err := m.service.economy.UpdateCurrencies(r.Context(), account, userID, "add",
			[]economy.CurrencyDelta{{Currency: "yuanbao", Amount: amount}}, "")
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		balance = update.Balances["yuanbao"]
	} else {
		balance, err = m.service.credit(r.Context(), account, userID, "yuanbao", amount, "gm-chongzhi")
		if err != nil {
			m.failErr(w, r, err)
			return
		}
	}
	m.ok(w, r, map[string]any{
		"rechargeType": rawType,
		"yuanbao":      amount,
		"balance":      balance,
	})
}

// grantYueka 在 _shop.privilege 上顺延月卡到期时间, 返回新的到期秒。
// shop 模块的真实字段是 yueka_expired_time, 与 Python 的 privilege 账同义。
func (m *Module) grantYueka(ctx context.Context, account string, userID int64, days int64) (int64, error) {
	var expiry int64
	err := m.service.update(ctx, account, userID, func(role *roledata.Role) error {
		shop := documentMap(role, shopKey)
		privilege := mapField(shop, "privilege")
		current, _ := toInt64(privilege["yueka_expired_time"])
		base := m.service.now()
		if current > base {
			base = current
		}
		expiry = base + days*24*3600
		privilege["yueka_expired_time"] = expiry
		return nil
	})
	if err != nil {
		return 0, err
	}
	if expiry <= 0 {
		expiry = time.Unix(m.service.now(), 0).Unix()
	}
	return expiry, nil
}

func mapField(parent map[string]any, key string) map[string]any {
	if existing, ok := parent[key].(map[string]any); ok && existing != nil {
		return existing
	}
	created := map[string]any{}
	parent[key] = created
	return created
}
