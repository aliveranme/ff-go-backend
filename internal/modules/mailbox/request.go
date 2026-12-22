package mailbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// decodeBody 解出官方请求体。Responder.Decode 已负责 FZJH03 解密与本地探针的
// 明文回退；GET 接口没有正文时返回空对象。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("mailbox: decoding request body: %w", errors.Join(ErrInvalidRequest, err))
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("mailbox: decoding JSON body: %w", errors.Join(ErrInvalidRequest, err))
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// mailIDFromBody 取正文里的 id。
//
// Python 的 `ctx.param('id')` 对非数字/缺失一律走到“邮件不存在”，所以这里
// 解析失败返回 0，让服务层统一回官方 errcode 2，而不是另造一个参数错误文案。
func mailIDFromBody(body map[string]any) int64 {
	for _, key := range []string{"id", "emailId", "email_id"} {
		if id := idFromValue(body[key]); id > 0 {
			return id
		}
	}
	return 0
}

// mailIDFromRequest 取路径段或查询参数里的 id（delete_email/{id}）。
func mailIDFromRequest(r *http.Request) int64 {
	if id := idFromValue(r.PathValue("id")); id > 0 {
		return id
	}
	return idFromValue(r.URL.Query().Get("id"))
}

func idFromValue(value any) int64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return clampID(n)
		}
		asFloat, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return 0
		}
		return clampID(int64(asFloat))
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return clampID(n)
		}
		asFloat, err := typed.Float64()
		if err != nil {
			return 0
		}
		return clampID(int64(asFloat))
	case float64:
		return clampID(int64(typed))
	case int:
		return clampID(int64(typed))
	case int64:
		return clampID(typed)
	default:
		return 0
	}
}

func clampID(id int64) int64 {
	if id <= 0 {
		return 0
	}
	return id
}
