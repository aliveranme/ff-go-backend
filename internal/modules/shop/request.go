package shop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// decodeBody 解出官方请求体。Responder.Decode 已负责 FZJH03 解密与本地探针的
// 明文回退; GET 接口没有正文时返回空对象。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("%w: decoding request body: %v", ErrInvalidRequest, err)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("%w: decoding JSON body: %v", ErrInvalidRequest, err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// stringParam 取第一个非空字符串参数。
func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := body[key]; ok {
			if text := strings.TrimSpace(asString(value)); text != "" && text != "<nil>" {
				return text
			}
		}
	}
	return ""
}

// intParam 取第一个可解析的整数参数。
func intParam(body map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		if value, ok := body[key]; ok {
			if number, ok := toInt64(value); ok {
				return number, true
			}
		}
	}
	return 0, false
}

// floatParam 取价格类参数 (官方有整数也有小数)。
func floatParam(body map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		value, ok := body[key]
		if !ok {
			continue
		}
		switch v := value.(type) {
		case json.Number:
			if number, err := v.Float64(); err == nil {
				return number, true
			}
		case float64:
			return v, true
		case string:
			if number, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				return number, true
			}
		}
	}
	return 0, false
}

// flagParam 把客户端常见的 "Y"/"1"/"true" 归一成布尔。
func flagParam(body map[string]any, keys ...string) bool {
	for _, key := range keys {
		value, ok := body[key]
		if !ok {
			continue
		}
		switch v := value.(type) {
		case bool:
			return v
		case json.Number:
			if number, ok := toInt64(v); ok {
				return number != 0
			}
		case string:
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "y", "yes", "1", "true", "open":
				return true
			}
			return false
		}
	}
	return false
}

// objectList 取一组对象 (客户端可能直接给数组, 也可能给 JSON 字符串)。
func objectList(body map[string]any, keys ...string) []map[string]any {
	for _, key := range keys {
		value, ok := body[key]
		if !ok {
			continue
		}
		if text, ok := value.(string); ok {
			decoder := json.NewDecoder(strings.NewReader(text))
			decoder.UseNumber()
			var decoded any
			if err := decoder.Decode(&decoded); err != nil {
				continue
			}
			value = decoded
		}
		raw, ok := value.([]any)
		if !ok {
			continue
		}
		out := make([]map[string]any, 0, len(raw))
		for _, entry := range raw {
			if object, ok := entry.(map[string]any); ok {
				out = append(out, object)
			}
		}
		return out
	}
	return nil
}

// pathSegment 返回官方路由里的路径参数。
func pathSegment(r *http.Request, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(r.PathValue(name)); value != "" {
			return value
		}
	}
	return ""
}

// itemIDFromRequest 取商品 id: 路径优先, 其次请求体字段。
func itemIDFromRequest(r *http.Request, body map[string]any) string {
	if id := pathSegment(r, "item_id", "itemId", "id"); id != "" {
		return id
	}
	return stringParam(body, "itemId", "item_id", "goodsKey", "id")
}

// npcIDFromRequest 取商人 id: 路径优先, 其次请求体。
func npcIDFromRequest(r *http.Request, body map[string]any) string {
	if id := pathSegment(r, "npc_id", "npcId"); id != "" {
		return id
	}
	return stringParam(body, "npc_id", "npcId", "npcID")
}

// requestKey 派生幂等键。
//
// 客户端真实重发时带同一个交易号 (client_trans_id / trans_id / order_id),
// 因此这四个字段是跨请求去重的唯一可靠来源; 没有交易号的接口返回空键,
// 表示"服务端无法识别重复请求" (见 doc.go 的缺口说明)。
func requestKey(accountID string, userID int64, endpoint string, body map[string]any) string {
	for _, field := range []string{"client_trans_id", "clientTransId", "trans_id", "transId", "transid", "order_id", "orderid", "orderId"} {
		if value := stringParam(body, field); value != "" {
			return endpoint + "|" + accountID + "|" + strconv.FormatInt(userID, 10) + "|" + value
		}
	}
	return ""
}

// mustItem 校验商品在目录里, 否则返回 ErrUnknownItem。
func (s *Service) mustItem(itemID string) (CatalogItem, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return CatalogItem{}, fmt.Errorf("shop: missing item id: %w", ErrInvalidRequest)
	}
	item, ok := s.content.Item(itemID)
	if !ok {
		return CatalogItem{}, fmt.Errorf("shop: goods %q not in catalog: %w", itemID, ErrUnknownItem)
	}
	return item, nil
}

// requireItemID 是 mustItem 的字符串版本, 便于 handler 提前报参数错误。
func requireItemID(itemID string) (string, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return "", fmt.Errorf("%w: missing itemId", ErrInvalidRequest)
	}
	return itemID, nil
}
