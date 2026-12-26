package economy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

func (m *Module) handleGetItemCount(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	itemID := stringParam(body, "itemId")
	if itemID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing itemId", ErrInvalidRequest))
		return
	}

	item, err := m.service.Item(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"count":   item.Count,
		"limit":   item.Limit,
		"itemId":  item.ItemID,
		"dataVer": item.DataVer,
	})
}

func (m *Module) handleGetItemMap(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	m.writeItemMap(w, r)
}

func (m *Module) handleRefreshItemMapCache(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	// Python 在这里预置 count=0 的心神道具行; 角色档不保存零值堆,
	// 因此只回当前物品表 (缺的道具客户端按 0 处理)。
	m.writeItemMap(w, r)
}

func (m *Module) writeItemMap(w http.ResponseWriter, r *http.Request) {
	snapshot, err := m.service.ItemMap(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	itemMap := make(map[string]any, len(snapshot.Items))
	for _, item := range snapshot.Items {
		itemMap[item.ItemID] = map[string]any{
			"count": item.Count,
			"limit": item.Limit,
		}
	}
	m.ok(w, r, map[string]any{"itemMap": itemMap, "dataVer": snapshot.DataVer})
}

func (m *Module) handleAddItemCount(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	itemID := stringParam(body, "itemId")
	if itemID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing itemId", ErrInvalidRequest))
		return
	}
	// 客户端 addItemCount 只允许服务端物品; 货币键必须走货币账/奖励接口,
	// 不能借这里给角色铸币 (包括元宝)。
	if IsKnownCurrency(itemID) {
		m.resp.Error(w, r, 1, "参数错误")
		return
	}
	count, present, err := intParam(body, "count")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if !present {
		m.fail(w, r, fmt.Errorf("%w: missing count", ErrInvalidRequest))
		return
	}

	item, err := m.service.AddItem(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID, count)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"itemId":  item.ItemID,
		"count":   item.Count,
		"dataVer": item.DataVer,
	})
}

func (m *Module) handleViewCurrency(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	currency := stringParam(body, "currency_type")
	if currency == "" {
		currency = "yinpiao"
	}

	view, err := m.service.CurrencyView(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), currency)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"number":          view.Number,
		"currency_type":   view.Currency,
		"limitNumber":     view.LimitNumber,
		"costYb":          view.CostYB,
		"yuanbao":         view.Yuanbao,
		"currencyVersion": view.CurrencyVersion,
		"dataVer":         view.DataVer,
	})
}

// updateCurrencyWhitelist 是官方 CommonController::updateCurrencyByType
// 允许客户端上报的币种白名单 (_all_currency)。zongheng 在官方实现里单独拒绝。
var updateCurrencyWhitelist = map[string]bool{
	"meiyu": true, "gongxiandian": true, "mingbi": true, "baoyu": true,
	"zjjifen": true, "yinpiao": true, "spcl": true, "dreamCoins": true,
	"zongheng": true,
}

// validateCurrencyUpdate 复刻官方 update_currency_by_type 的参数校验:
// 币种必须在白名单内、zongheng 一律拒绝、银票入账受 addType 与数量上限约束。
func validateCurrencyUpdate(action, addType string, changes []CurrencyDelta) error {
	for _, change := range changes {
		if !updateCurrencyWhitelist[change.Currency] || change.Currency == "zongheng" {
			return fmt.Errorf("%w: wrong currency %q", ErrInvalidRequest, change.Currency)
		}
		if action == "add" && change.Currency == "yinpiao" {
			amount := change.Amount
			if amount < 0 {
				amount = -amount
			}
			if addType == "actask01" {
				switch amount {
				case 50, 100, 150, 200, 300:
					continue
				default:
					return fmt.Errorf("%w: invalid actask01 yinpiao amount %d", ErrInvalidRequest, amount)
				}
			}
			if amount > 200 {
				return fmt.Errorf("%w: yinpiao add %d exceeds cap", ErrInvalidRequest, amount)
			}
			switch addType {
			case "task16", "task17", "task19", "task20", "task21",
				"task16_y", "task17_y", "task19_y", "task20_y", "task21_y",
				"HeroFeast":
				continue
			default:
				return fmt.Errorf("%w: invalid yinpiao addType %q", ErrInvalidRequest, addType)
			}
		}
	}
	return nil
}

func (m *Module) handleUpdateCurrency(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	changes, err := currencyDeltas(body)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if len(changes) == 0 {
		m.fail(w, r, fmt.Errorf("%w: 货币参数为空", ErrInvalidRequest))
		return
	}
	action := stringParam(body, "action")
	addType := strings.ToLower(strings.TrimSpace(stringParam(body, "addType")))
	if err := validateCurrencyUpdate(strings.ToLower(strings.TrimSpace(action)), addType, changes); err != nil {
		m.fail(w, r, err)
		return
	}

	update, err := m.service.UpdateCurrencies(
		r.Context(),
		officialapi.AccountID(r),
		officialapi.UserID(r),
		action,
		changes,
		stringParam(body, "addType"),
	)
	if err != nil {
		m.fail(w, r, err)
		return
	}

	data := map[string]any{
		"zjjifen":         update.ZJJiFen,
		"number":          update.Balances[update.First],
		"currency_type":   update.First,
		"currency":        update.Balances,
		"currencyVersion": update.CurrencyVersion,
		"dataVer":         update.DataVer,
	}
	if balance, ok := update.Balances["spcl"]; ok {
		// 绣女分解读 data.spcl; Python 同样只在出现 spcl 时回这个键。
		data["spcl"] = balance
	}
	m.ok(w, r, data)
}

func (m *Module) handleAddCurrencyByType(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	grants, err := currencyDeltas(body)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if len(grants) == 0 {
		amount, _, err := intParam(body, "num", "count")
		if err != nil {
			m.fail(w, r, err)
			return
		}
		if amount == 0 {
			amount = 1
		}
		grants = []CurrencyDelta{{Currency: "mingbi", Amount: amount}}
	}

	grant, err := m.service.GrantCurrencies(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), grants)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	entries := make(map[string]CurrencyEntry, len(grant.Balances))
	for currency, balance := range grant.Balances {
		entries[currency] = CurrencyEntry{Count: balance}
	}
	m.ok(w, r, map[string]any{
		"currency": entries,
		"dataVer":  grant.DataVer,
	})
}

func (m *Module) handleAddCurrencyNumber(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	addType := stringParam(body, "addType")
	changes, err := currencyDeltas(body)
	if err != nil {
		m.fail(w, r, err)
		return
	}

	if addType == "guajiTask" {
		recordID := guajiRecordID(body)
		payload, err := m.service.GrantGuajiRewards(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), changes, recordID)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, payload)
		return
	}
	result, err := m.service.GrantCurrencyNumbers(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), changes)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"currency": result.Entries,
		"addType":  addType,
		"buff":     map[string]any{},
		"dataVer":  result.DataVer,
	})
}

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode。未预期的错误只记日志, 对外回
// errcode 3, 不把内部细节当成业务失败原因。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrDuplicateGrant):
		m.resp.Error(w, r, 2, "银票已经领取")
	case errors.Is(err, roledata.ErrNotFound):
		m.resp.Error(w, r, 1, "角色存档不存在")
	case errors.Is(err, roledata.ErrInsufficientItem):
		m.resp.Error(w, r, 1, "物品不足")
	case errors.Is(err, roledata.ErrInsufficientCurrency), errors.Is(err, wallet.ErrInsufficientFunds):
		m.resp.Error(w, r, 1, "货币不足")
	case errors.Is(err, wallet.ErrUnknownCurrency):
		m.resp.Error(w, r, 1, "货币未注册或写入失败")
	case errors.Is(err, ErrUnusableItem):
		m.resp.Error(w, r, 1, "物品无法使用")
	case errors.Is(err, ErrWarehouseFull):
		m.resp.Error(w, r, 1, "仓库已满")
	case errors.Is(err, ErrWarehouseDuplicate):
		m.resp.Error(w, r, 1, "同种衣服只能收藏一件")
	case errors.Is(err, ErrWarehouseShort):
		m.resp.Error(w, r, 1, "仓库里没有这么多")
	case errors.Is(err, ErrBagMaxLevel):
		m.resp.Error(w, r, 1, "已达最高等级")
	case errors.Is(err, ErrExchangeLimit):
		m.resp.Error(w, r, 1, "数量超出上限")
	case errors.Is(err, ErrInvalidRequest), errors.Is(err, roledata.ErrInvalidKey):
		m.resp.Error(w, r, 1, "参数错误")
	case errors.Is(err, ErrConfig):
		m.log.Error("economy content unavailable", "path", r.URL.Path, "err", err)
		m.resp.Error(w, r, 3, "服务器内部错误")
	default:
		m.log.Error("economy request failed", "path", r.URL.Path, "err", err)
		m.resp.Error(w, r, 3, "服务器内部错误")
	}
}

// guajiRecordID 从 params (对象或 JSON 字符串) 取 record_id，供挂机奖励幂等。
func guajiRecordID(body map[string]any) string {
	params := body["params"]
	if text, ok := params.(string); ok {
		var decoded map[string]any
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		if decoder.Decode(&decoded) != nil {
			return ""
		}
		params = decoded
	}
	object, ok := params.(map[string]any)
	if !ok {
		return ""
	}
	value, ok := object["record_id"]
	if !ok {
		return ""
	}
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
