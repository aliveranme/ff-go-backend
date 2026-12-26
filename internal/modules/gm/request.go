package gm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

var errBadRequest = errors.New("gm: invalid request")

// decodeBody 解出官方请求体 (FZJH03 解密 + 本地探针明文回退)。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBadRequest, err)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	body, err := decodeObject(plain)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBadRequest, err)
	}
	return body, nil
}

func decodeObject(raw []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok || object == nil {
		return nil, errors.New("body must be a JSON object")
	}
	return object, nil
}

func encodeObject(value map[string]any) ([]byte, error) {
	return json.Marshal(value)
}

// ok 写出官方业务成功结构。所有动作都带 dataVer, 客户端用它判断存档变化。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.service.nextDataVer()
	}
	m.audit(r, 0, "")
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 写出官方业务失败结构 (HTTP 200 + errcode, 与官方 response->fail 一致)。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, code int, message string) {
	if code == 0 {
		code = 1
	}
	m.audit(r, code, message)
	m.resp.Error(w, r, code, message)
}

// audit 为每条 GM 写操作留结构化审计日志 (账号/角色/路径/errcode/文案)。
func (m *Module) audit(r *http.Request, code int, message string) {
	if m == nil || m.log == nil || r == nil {
		return
	}
	attrs := []any{
		"method", r.Method,
		"path", r.URL.Path,
		"account", officialAccount(r),
		"user", officialUser(r),
		"errcode", code,
	}
	if message != "" {
		attrs = append(attrs, "errmsg", message)
	}
	m.log.Info("gm audit", attrs...)
}

// failErr 把领域错误映射成官方 errcode; 未预期错误记日志并回 3。
func (m *Module) failErr(w http.ResponseWriter, r *http.Request, err error) {
	code := failCode(err)
	if code == 3 {
		m.log.Error("gm request failed", "path", r.URL.Path, "err", err)
	}
	message := err.Error()
	switch {
	case errors.Is(err, errBadRequest):
		message = "参数错误"
	case errors.Is(err, roledata.ErrNotFound):
		message = "角色存档不存在"
	case code == 3:
		message = "服务器内部错误"
	}
	m.fail(w, r, code, message)
}

// stringParam 依次读取 body 的若干键; 数字按十进制文本返回。
func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := body[key]; ok {
			if text, ok := stringValue(value); ok {
				text = strings.TrimSpace(text)
				if text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func stringValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.Number:
		return typed.String(), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	default:
		return "", false
	}
}

// intParam 读取整数参数; present 表示键存在。
func intParam(body map[string]any, keys ...string) (value int64, present bool, err error) {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok {
			continue
		}
		number, ok := toInt64(raw)
		if !ok {
			return 0, true, fmt.Errorf("%w: %s is not a number", errBadRequest, key)
		}
		return number, true, nil
	}
	return 0, false, nil
}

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
		return int64(f), true
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case string:
		text := strings.TrimSpace(typed)
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(f), true
		}
		return 0, false
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
}

func objectParam(body map[string]any, keys ...string) (map[string]any, bool) {
	for _, key := range keys {
		if raw, ok := body[key]; ok {
			if object, ok := raw.(map[string]any); ok && object != nil {
				return object, true
			}
		}
	}
	return nil, false
}

func officialAccount(r *http.Request) string { return officialapi.AccountID(r) }

func officialUser(r *http.Request) int64 { return officialapi.UserID(r) }

func pathValue(r *http.Request, name string) string {
	return strings.TrimSpace(r.PathValue(name))
}

func pathInt(r *http.Request, name string) (int64, error) {
	raw := pathValue(r, name)
	if raw == "" {
		return 0, fmt.Errorf("%w: missing %s", errBadRequest, name)
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %s must be an integer", errBadRequest, name)
	}
	return value, nil
}

// today 返回 YYYYMMDD。
func (s *Service) today() string {
	return time.Unix(s.now(), 0).In(time.Local).Format("20060102")
}

// nowTime 返回注入时钟的本地时间。
func (s *Service) nowTime() time.Time {
	return time.Unix(s.now(), 0).In(time.Local)
}

// gameClock 返回 05:00 游戏日切换后的本地时间 (与 shop/social 口径一致)。
func (s *Service) gameClock() time.Time { return s.nowTime().Add(-5 * time.Hour) }

// gameDay 返回 YYYYMMDD 游戏日。
func (s *Service) gameDay() string { return s.gameClock().Format("20060102") }

// gameDayDash 返回 YYYY-MM-DD 游戏日 (social 师门日常 day 字段口径)。
func (s *Service) gameDayDash() string { return s.gameClock().Format("2006-01-02") }
