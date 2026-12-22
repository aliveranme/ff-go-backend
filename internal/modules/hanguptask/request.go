package hanguptask

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// startRequest 是 start_hang_up_task 的入参。
type startRequest struct {
	TaskID  string
	Version int64
	Extra   map[string]any
}

// stopRequest 是 stop_hang_up_task 的入参。
type stopRequest struct {
	TaskID  string
	Version int64
	Extra   map[string]any
	Reward  map[string]any
}

// clickRequest 是 record_click_task 的入参。
type clickRequest struct {
	TaskID string
	Extra  map[string]any
	Reward map[string]any
}

// abnormalRequest 是 upload_abnormal_hangUp_task 的入参。
type abnormalRequest struct {
	TaskID    string
	Version   int64
	StartTime int64
	Extra     map[string]any
}

// parseStart 复现官方 startHangUpTask 的 is_null(task_id)/is_null(version)
// 校验; extra 必须是对象 (客户端 lua 空表会编码成 {})。
func parseStart(params map[string]any) (startRequest, error) {
	taskID, ok := taskIDParam(params)
	if !ok {
		return startRequest{}, fail(codeBusiness, "参数错误")
	}
	version, ok := versionParam(params)
	if !ok {
		return startRequest{}, fail(codeBusiness, "参数错误")
	}
	extra, ok := objectParam(params, "extra")
	if !ok {
		return startRequest{}, fail(codeBusiness, "参数错误")
	}
	return startRequest{TaskID: taskID, Version: version, Extra: extra}, nil
}

// parseStop 复现官方 stopHangUpTask: task_id/version 必填, extra/reward 是对象。
func parseStop(params map[string]any) (stopRequest, error) {
	taskID, ok := taskIDParam(params)
	if !ok {
		return stopRequest{}, fail(codeBusiness, "参数错误")
	}
	version, ok := versionParam(params)
	if !ok {
		return stopRequest{}, fail(codeBusiness, "参数错误")
	}
	extra, ok := objectParam(params, "extra")
	if !ok {
		return stopRequest{}, fail(codeBusiness, "参数错误")
	}
	reward, ok := objectParam(params, "reward")
	if !ok {
		return stopRequest{}, fail(codeBusiness, "参数错误")
	}
	return stopRequest{TaskID: taskID, Version: version, Extra: extra, Reward: reward}, nil
}

// parseClick 复现官方 recordClickTask: task_id 必填; extra/reward 在官方是
// 必填数组, 但客户端只关心 errcode, 缺失时按空对象接受 (不把界面卡在
// "处理中")。
func parseClick(params map[string]any) (clickRequest, error) {
	taskID, ok := taskIDParam(params)
	if !ok {
		return clickRequest{}, fail(codeBusiness, "参数错误")
	}
	extra, ok := objectParam(params, "extra")
	if !ok {
		return clickRequest{}, fail(codeBusiness, "参数错误")
	}
	reward, ok := objectParam(params, "reward")
	if !ok {
		return clickRequest{}, fail(codeBusiness, "参数错误")
	}
	return clickRequest{TaskID: taskID, Extra: extra, Reward: reward}, nil
}

// parseAbnormal 复现官方 uploadAbnormalHangUpTask: task_id/version/
// taskStartTime 必填, taskStartTime 必须是数字。
func parseAbnormal(params map[string]any) (abnormalRequest, error) {
	taskID, ok := taskIDParam(params)
	if !ok {
		return abnormalRequest{}, fail(codeBusiness, "参数异常")
	}
	version, ok := versionParam(params)
	if !ok {
		return abnormalRequest{}, fail(codeBusiness, "参数异常")
	}
	start, ok := intParam(params, "taskStartTime")
	if !ok || start <= 0 {
		return abnormalRequest{}, fail(codeBusiness, "参数异常")
	}
	extra, ok := objectParam(params, "extra")
	if !ok {
		return abnormalRequest{}, fail(codeBusiness, "参数异常")
	}
	return abnormalRequest{TaskID: taskID, Version: version, StartTime: start, Extra: extra}, nil
}

// parseVersion 读取 get_hangUp_yashi_time 的 version。
func parseVersion(params map[string]any) (int64, error) {
	version, ok := versionParam(params)
	if !ok {
		return 0, fail(codeBusiness, "参数错误")
	}
	return version, nil
}

// versionParam 读取客户端回传的挂机版本号; 负数没有业务含义。
func versionParam(params map[string]any) (int64, bool) {
	version, ok := intParam(params, "version")
	if !ok || version < 0 {
		return 0, false
	}
	return version, true
}

// taskIDParam 读取并规范化 task_id; 官方 trim 后只要求非 null, 本服额外
// 拒绝空串/超长 id, 避免把脏数据写进角色档。
func taskIDParam(params map[string]any) (string, bool) {
	id, ok := stringParam(params, "task_id")
	if !ok {
		return "", false
	}
	id = strings.TrimSpace(id)
	if id == "" || len(id) > maxTaskIDLen {
		return "", false
	}
	return id, true
}

// objectParam 读一个对象参数; 缺失/空 lua 表/JSON null 都按空对象接受。
func objectParam(params map[string]any, key string) (map[string]any, bool) {
	value, exists := params[key]
	if !exists || value == nil {
		return map[string]any{}, true
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	return object, true
}

func stringParam(params map[string]any, key string) (string, bool) {
	value, exists := params[key]
	if !exists || value == nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.Number:
		return typed.String(), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed {
			return "", false
		}
		return strconv.FormatInt(int64(typed), 10), true
	default:
		return "", false
	}
}

// intParam 接受 JSON 数字或数字字符串 (官方 is_numeric), 但只收整数。
func intParam(params map[string]any, key string) (int64, bool) {
	value, exists := params[key]
	if !exists {
		return 0, false
	}
	return toInt64(value)
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed {
			return 0, false
		}
		return int64(typed), true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

// cleanObject 深拷贝客户端上报的对象, 并丢掉非有限/负数数值。
//
// 这些字段只做审计留痕, 不会写钱包/货币档 (官方同样由客户端本地结算
// 收益), 因此绝不存在"伪造货币"的路径; 丢弃非法数值只是防止把 NaN
// 之类的脏数据写进角色存档。
func cleanObject(source map[string]any) map[string]any {
	if len(source) == 0 {
		return nil
	}
	out := make(map[string]any, len(source))
	for key, value := range source {
		if cleaned, ok := cleanValue(value); ok {
			out[key] = cleaned
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cleanValue(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return cleanObject(typed), true
	case []any:
		out := make([]any, 0, len(typed))
		for _, entry := range typed {
			if cleaned, ok := cleanValue(entry); ok {
				out = append(out, cleaned)
			}
		}
		return out, true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 {
			return nil, false
		}
		return typed, true
	case json.Number:
		if strings.HasPrefix(typed.String(), "-") {
			return nil, false
		}
		return typed, true
	default:
		return value, true
	}
}
