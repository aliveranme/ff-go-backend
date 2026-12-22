package inheritskin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// request 是一次官方请求的入参视图 (加密正文 + 路径参数 + 身份头)。
type request struct {
	AccountID string
	UserID    int64
	// Raw 是解密后的完整正文 (可能是数组, 例如 get_chuanchen_user_info)。
	Raw any
	// Body 是正文对象; 正文不是对象时为 nil。
	Body map[string]any
	// Path 是路径参数取值函数 (Go 1.22 ServeMux 的 {name})。
	Path func(string) string
}

// parseRequest 解密并解析正文; 空正文视为 {}。
func (m *Module) parseRequest(r *http.Request) (*request, error) {
	userID := officialapi.UserID(r)
	if userID <= 0 {
		return nil, fail("缺少角色标识")
	}
	req := &request{
		AccountID: officialapi.AccountID(r),
		UserID:    userID,
		Raw:       map[string]any{},
		Body:      map[string]any{},
		Path:      r.PathValue,
	}
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fail("参数异常")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return req, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return nil, fail("参数异常")
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return nil, fail("参数异常")
	}
	req.Raw = raw
	req.Body = objectOf(raw)
	return req, nil
}

// intParam 读取正文里的整数 (数字或数字字符串)。
func intParam(body map[string]any, key string) (int64, bool) {
	if body == nil {
		return 0, false
	}
	value, ok := body[key]
	if !ok || value == nil {
		return 0, false
	}
	return numberValue(value)
}

// stringParam 读取正文里的字符串。
func stringParam(body map[string]any, key string) string {
	if body == nil {
		return ""
	}
	return strings.TrimSpace(stringOf(body[key]))
}

// anyIDParam 读取 userid 一类可能是数字或字符串的标识。
func anyIDParam(body map[string]any, key string) (int64, bool) {
	n, ok := intParam(body, key)
	if !ok || n <= 0 {
		return 0, false
	}
	return n, true
}

// keysParam 读 get_chuanchen_user_info 的属性 key 列表。
//
// 官方正文就是字符串数组; 兼容 {"keys": [...]} 与 {"_value": [...]}。
func keysParam(raw any) ([]string, error) {
	switch value := raw.(type) {
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			key := strings.TrimSpace(stringOf(item))
			if key == "" {
				continue
			}
			out = append(out, key)
		}
		return out, nil
	case map[string]any:
		for _, name := range []string{"keys", "_value"} {
			if inner, ok := value[name].([]any); ok {
				return keysParam(inner)
			}
		}
		return nil, failCode(1, "没有属性key")
	default:
		return nil, failCode(1, "没有属性key")
	}
}

// pathInt 读取路径里的整数参数, 缺省 fallback。
func (r *request) pathInt(name string, fallback int64) int64 {
	raw := strings.TrimSpace(r.Path(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fallback
	}
	return value
}

// formatNumber 把整数渲染成字符串 (应答/日志共用)。
func formatNumber(value int64) string { return strconv.FormatInt(value, 10) }

// wrapError 把内部错误带上上下文。
func wrapError(action string, err error) error {
	return fmt.Errorf("inheritskin: %s: %w", action, err)
}
