package economy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// ---------------------------------------------------------------------------
// useItem / use_shop_goods
// ---------------------------------------------------------------------------

// handleUseItem 实现官方 POST useItem。官方先校验存档版本与功能版本。
func (m *Module) handleUseItem(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if _, ok := body["dataVer"]; !ok {
		m.resp.Error(w, r, 1, "存档版本为空。")
		return
	}
	if _, ok := body["codeVer"]; !ok {
		m.resp.Error(w, r, 2, "功能版本为空。")
		return
	}
	itemID := stringParam(body, "itemId")
	if itemID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing itemId", ErrInvalidRequest))
		return
	}
	count, present, err := intParam(body, "count")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if !present {
		count = 1
	}

	result, err := m.service.UseItem(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID, count)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"itemId":  result.ItemID,
		"count":   result.Count,
		"dataVer": result.DataVer,
	})
}

// handleUseShopGoods 实现官方 GET use_shop_goods/{itemId}。
func (m *Module) handleUseShopGoods(w http.ResponseWriter, r *http.Request) {
	itemID := strings.TrimSpace(r.PathValue("itemId"))
	if itemID == "" {
		m.resp.Error(w, r, 1, "invalid action")
		return
	}
	result, err := m.service.UseShopGoods(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"itemId":  result.ItemID,
		"count":   result.Count,
		"dataVer": result.DataVer,
	})
}

// ---------------------------------------------------------------------------
// check_goods_valid / get_server_resource_count
// ---------------------------------------------------------------------------

// handleCheckGoodsValid 实现 check_goods_valid: data 本身是数组,
// 元素带 itemId/number (客户端按数组遍历)。
func (m *Module) handleCheckGoodsValid(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.resp.Error(w, r, -1, "invalid param")
		return
	}
	ids, ok := stringListParam(body["itemIds"])
	if !ok || len(ids) == 0 {
		m.resp.Error(w, r, -1, "invalid param")
		return
	}
	checks, err := m.service.CheckGoodsValid(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), ids)
	if err != nil {
		if errors.Is(err, ErrInvalidRequest) {
			m.resp.Error(w, r, -1, "invalid param")
			return
		}
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(checks))
	for _, check := range checks {
		rows = append(rows, map[string]any{"itemId": check.ItemID, "number": check.Number})
	}
	m.okRaw(w, r, rows)
}

// handleServerResourceCount 实现 get_server_resource_count:
// countData 必须覆盖请求里的每一条, 客户端缺行会卡住。
func (m *Module) handleServerResourceCount(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	requests, err := resourceRequests(body["itemList"])
	if err != nil {
		m.fail(w, r, err)
		return
	}
	counts, err := m.service.ServerResourceCount(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), requests)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(counts))
	for _, count := range counts {
		rows = append(rows, map[string]any{
			"id":    count.ID,
			"type":  count.Type,
			"count": count.Count,
		})
	}
	role, err := m.service.roles.Load(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"countData": rows, "dataVer": roleDataVer(role)})
}

// ---------------------------------------------------------------------------
// special_item_exchange / consume_special_props
// ---------------------------------------------------------------------------

func (m *Module) handleSpecialItemExchange(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	exchange, err := itemAmountsParam(body["exchangeItems"])
	if err != nil {
		m.fail(w, r, err)
		return
	}
	target, err := itemAmountsParam(body["targetItems"])
	if err != nil {
		m.fail(w, r, err)
		return
	}

	result, err := m.service.SpecialItemExchange(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), exchange, target)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(result.TargetItems))
	for _, item := range result.TargetItems {
		rows = append(rows, map[string]any{"id": item.ID, "num": item.Num})
	}
	m.ok(w, r, map[string]any{"targetItems": rows, "dataVer": result.DataVer})
}

func (m *Module) handleConsumeSpecialProps(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	itemID := stringParam(body, "itemId")
	number, present, err := intParam(body, "number")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if !present {
		number = 1
	}
	result, err := m.service.ConsumeSpecialProps(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID, number)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(result.Rewards))
	for _, reward := range result.Rewards {
		rows = append(rows, map[string]any{"id": reward.ID, "num": reward.Num})
	}
	m.ok(w, r, map[string]any{
		"rewards":         rows,
		"currencyVersion": result.CurrencyVersion,
		"itemId":          result.ItemID,
		"count":           result.Count,
		"dataVer":         result.DataVer,
	})
}

// ---------------------------------------------------------------------------
// upgrade_user_bag
// ---------------------------------------------------------------------------

func (m *Module) handleUpgradeUserBag(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	kind, _, err := intParam(body, "type")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	level, _, err := intParam(body, "level")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	result, err := m.service.UpgradeUserBag(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), kind, level)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"count":    result.Count,
		"currency": result.Currency,
		"level":    result.Level,
		"bagcount": result.BagCount,
		"type":     result.Type,
		"dataVer":  result.DataVer,
	})
}

// ---------------------------------------------------------------------------
// 仓库: beput_ckitems / outgoing_ckitems / del_ckitems
// ---------------------------------------------------------------------------

func (m *Module) handleBeputCkitems(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	total, _, err := intParam(body, "total", "count")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	ver, verPresent, err := intParam(body, "ver")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	info, err := infoParam(body["info"])
	if err != nil {
		m.fail(w, r, err)
		return
	}
	onlyID := stringParam(body, "onlyid", "only_id")
	nonce := stringParam(body, "nonce", "client_trans_id")

	result, err := m.service.PutWarehouseItem(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), WarehousePut{
		CkName:     stringParam(body, "ckname", "ckName"),
		ItemID:     stringParam(body, "itemId"),
		Total:      total,
		OnlyID:     onlyID,
		Nonce:      nonce,
		Ver:        ver,
		VerPresent: verPresent,
		Info:       info,
	})
	if err != nil {
		var conflict *WarehouseConflictError
		if errors.As(err, &conflict) {
			m.writeWarehouseConflict(w, r, conflict)
			return
		}
		m.fail(w, r, err)
		return
	}
	data := map[string]any{
		"ver":         result.Ver,
		"update_time": result.UpdateTime,
		"itemId":      result.ItemID,
		"total":       result.Total,
		"dataVer":     result.DataVer,
	}
	if result.Duplicate {
		data["duplicate"] = true
	}
	m.ok(w, r, data)
}

func (m *Module) handleOutgoingCkitems(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	count, _, err := intParam(body, "count", "total")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	ver, verPresent, err := intParam(body, "ver")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	result, err := m.service.TakeWarehouseItem(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
		stringParam(body, "ckname", "ckName"), stringParam(body, "itemId"), count, ver, verPresent)
	if err != nil {
		var conflict *WarehouseConflictError
		if errors.As(err, &conflict) {
			m.writeWarehouseConflict(w, r, conflict)
			return
		}
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"ver":         result.Ver,
		"itemId":      result.ItemID,
		"total":       result.Total,
		"update_time": result.UpdateTime,
		"dataVer":     result.DataVer,
	})
}

func (m *Module) handleDelCkitems(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	result, err := m.service.ClearWarehouse(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
		stringParam(body, "ckname", "ckName"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"ver":     result.Ver,
		"ckname":  result.CkName,
		"dataVer": result.DataVer,
	})
}

// ---------------------------------------------------------------------------
// exchange_yinpiao
// ---------------------------------------------------------------------------

func (m *Module) handleExchangeYinpiao(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	number, _, err := intParam(body, "number")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	nonce := stringParam(body, "nonce", "client_trans_id", "requestId")
	result, err := m.service.ExchangeYinpiao(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
		number, stringParam(body, "type"), nonce)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data := map[string]any{
		"get_yinpiao":  result.GetYinpiao,
		"next_yuanbao": result.NextYuanbao,
		"dataVer":      result.DataVer,
	}
	if !result.Cheque {
		data["costYb"] = result.CostYB
	}
	m.ok(w, r, data)
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// okRaw 写出 data 本身是数组/标量的官方成功响应。
func (m *Module) okRaw(w http.ResponseWriter, r *http.Request, data any) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// writeWarehouseConflict 按 Python 的仓库冲突契约回包:
// 藏衣阁回 200 + errcode -1 + data.ver, 其它仓库回 errcode 1。
func (m *Module) writeWarehouseConflict(w http.ResponseWriter, r *http.Request, conflict *WarehouseConflictError) {
	if conflict.CkName == "cangyige" {
		m.resp.Business(w, r, map[string]any{
			"errcode": -1,
			"errmsg":  "仓库已更新，请重新查询",
			"data": map[string]any{
				"ver":    conflict.Ver,
				"ckname": conflict.CkName,
			},
			"rand_t": officialapi.RandT(),
		})
		return
	}
	m.resp.Error(w, r, 1, "仓库已更新，请重新查询")
}

// stringListParam 解析 itemIds: 字符串数组或 {id/itemId} 对象数组。
func stringListParam(raw any) ([]string, bool) {
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, element := range list {
		switch typed := element.(type) {
		case string:
			if id := strings.TrimSpace(typed); id != "" {
				out = append(out, id)
			}
		case map[string]any:
			id := stringParam(typed, "id", "itemId")
			if id != "" {
				out = append(out, id)
			}
		default:
			return nil, false
		}
	}
	return out, true
}

// resourceRequests 解析 itemList: [{id,type}], 缺失按空清单处理。
func resourceRequests(raw any) ([]ResourceRequest, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: itemList must be an array", ErrInvalidRequest)
	}
	out := make([]ResourceRequest, 0, len(list))
	for _, element := range list {
		object, ok := element.(map[string]any)
		if !ok {
			continue
		}
		id := stringParam(object, "id", "itemId")
		if id == "" {
			continue
		}
		kind, _, err := intParam(object, "type")
		if err != nil {
			return nil, err
		}
		out = append(out, ResourceRequest{ID: id, Type: kind})
	}
	return out, nil
}

// itemAmountsParam 解析兑换/目标清单的三种写法:
// [{id,num}] / [[id,num]] / {id:num}。
func itemAmountsParam(raw any) ([]ItemAmount, error) {
	if raw == nil {
		return nil, nil
	}
	var out []ItemAmount
	switch typed := raw.(type) {
	case []any:
		for _, element := range typed {
			switch row := element.(type) {
			case map[string]any:
				id := stringParam(row, "id", "itemId")
				if id == "" {
					continue
				}
				num, _, err := intParam(row, "num", "count")
				if err != nil {
					return nil, err
				}
				out = append(out, ItemAmount{ID: id, Num: num})
			case []any:
				if len(row) < 2 {
					continue
				}
				id, _ := stringValue(row[0])
				num, ok := toInt64(row[1])
				if !ok {
					return nil, fmt.Errorf("%w: item %q amount is not a number", ErrInvalidRequest, id)
				}
				if id == "" {
					continue
				}
				out = append(out, ItemAmount{ID: id, Num: num})
			default:
				return nil, fmt.Errorf("%w: unsupported item list entry", ErrInvalidRequest)
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			id := strings.TrimSpace(key)
			if id == "" {
				continue
			}
			num, ok := toInt64(typed[key])
			if !ok {
				return nil, fmt.Errorf("%w: item %q amount is not a number", ErrInvalidRequest, id)
			}
			out = append(out, ItemAmount{ID: id, Num: num})
		}
	default:
		return nil, fmt.Errorf("%w: item list must be an array or object", ErrInvalidRequest)
	}
	return out, nil
}

// infoParam 把上行 info 规范化成稳定 JSON, 用于仓库详情冲突比较。
func infoParam(raw any) (string, error) {
	if raw == nil {
		return "", nil
	}
	if _, ok := raw.(map[string]any); !ok {
		return "", fmt.Errorf("%w: info must be an object", ErrInvalidRequest)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return "", fmt.Errorf("%w: encoding info: %v", ErrInvalidRequest, err)
	}
	return string(encoded), nil
}
