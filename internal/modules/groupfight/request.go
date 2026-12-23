package groupfight

import (
	"encoding/json"
	"strconv"
	"strings"
)

const (
	actionStartFight  = "startFight"
	actionUploadFight = "uploadFight"

	resultWin  = "win"
	resultLose = "lose"
)

// fightRequest 是 POST /api/v5/fight_process 的客户端字段。
type fightRequest struct {
	Opponent int64
	Action   string
	Ret      string
	OffLine  bool
}

// parseFightRequest 复现 GroupFightController::fightProcess 的参数校验。
func parseFightRequest(params map[string]any) (fightRequest, error) {
	raw, ok := params["opp_userid"]
	if !ok || raw == nil {
		return fightRequest{}, failf(nil, "invalid param")
	}
	opponent, ok := parseUID(raw)
	if !ok || opponent <= 0 {
		return fightRequest{}, failf(nil, "invalid param")
	}
	action := paramString(params, "action")
	if action == "" {
		return fightRequest{}, failf(nil, "invalid param")
	}
	req := fightRequest{
		Opponent: opponent,
		Action:   action,
		OffLine:  boolParam(params, "off_line", true),
	}
	if action == actionUploadFight {
		ret := paramString(params, "ret")
		if ret == "" {
			return fightRequest{}, failf(nil, "invalid param")
		}
		req.Ret = ret
	}
	return req, nil
}

// parseUID accepts a room UID as a number or the final part of a channel_userid string.
func parseUID(value any) (int64, bool) {
	text := ""
	switch typed := value.(type) {
	case string:
		text = typed
	case json.Number:
		text = typed.String()
	case float64:
		text = strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		text = strconv.Itoa(typed)
	case int64:
		text = strconv.FormatInt(typed, 10)
	default:
		return 0, false
	}
	text = strings.TrimSpace(text)
	if index := strings.LastIndex(text, "_"); index >= 0 {
		text = text[index+1:]
	}
	parsed, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func paramString(params map[string]any, key string) string {
	value, ok := params[key]
	if !ok {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return ""
	}
}

// boolParam 接受 JSON bool、0/1 与字符串; 缺省返回 fallback。
func boolParam(params map[string]any, key string, fallback bool) bool {
	value, ok := params[key]
	if !ok || value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case json.Number:
		return typed.String() != "0"
	case float64:
		return typed != 0
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "", "0", "false", "off":
			return false
		case "1", "true", "on":
			return true
		default:
			return fallback
		}
	default:
		return fallback
	}
}
