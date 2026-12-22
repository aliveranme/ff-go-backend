package battle

import (
	"encoding/json"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const (
	maxNameLen     = 64
	maxChannelLen  = 64
	maxSeedLen     = 128
	maxFightKeyLen = 128
	maxResultLen   = 512
	maxTimeLen     = 64
	maxPathLen     = 256
	maxVersion     = 1_000_000
)

// verifyRequest 是 verify_user 的入参; verify_user_2 复用同一形状, 只是
// 官方从请求头而不是请求体取值。
type verifyRequest struct {
	Platform string
	Channel  string
	UUID     string
	UserID   int64
}

// uploadRequest 是 upload_fight_result 的入参。
//
// 官方字段顺序: roleId/targetId/filePath 必填, 其余是 PVP 服务器的审计
// 字段。本模块对字符串长度和 filePath 形状做额外约束, 避免把任意路径或
// 超长文本写进角色档。
type uploadRequest struct {
	RoleID         int64
	TargetID       int64
	RoleName       string
	TargetName     string
	RoleChannel    string
	TargetChannel  string
	RandomSeed     string
	FightKey       string
	Result         string
	TotalFightTime string
	FilePath       string
	Signature      string
	Version        int64
	SourceIP       string
}

// parseVerifyBody 复现官方 verifyUser 的 isset 校验: 四个字段缺失即
// parameter error。字段存在但为空串不去重, 交给分库/用户查询按官方语义
// 返回 platform not exists 或 user not exists。
func parseVerifyBody(params map[string]any) (verifyRequest, error) {
	platform, ok := textParam(params, "platform")
	if !ok {
		return verifyRequest{}, fail(codeInvalid, "parameter error")
	}
	channel, ok := textParam(params, "channel")
	if !ok {
		return verifyRequest{}, fail(codeInvalid, "parameter error")
	}
	uuid, ok := textParam(params, "uuid")
	if !ok {
		return verifyRequest{}, fail(codeInvalid, "parameter error")
	}
	rawUserID, exists := params["userid"]
	if !exists || rawUserID == nil {
		return verifyRequest{}, fail(codeInvalid, "parameter error")
	}
	userID, _ := toInt64(rawUserID) // PHP (int) 对非数字给 0。
	return verifyRequest{
		Platform: strings.TrimSpace(platform),
		Channel:  strings.TrimSpace(channel),
		UUID:     strings.TrimSpace(uuid),
		UserID:   userID,
	}, nil
}

// parseVerifyHeaders 读取 verify_user_2 的 platform/channel/userid/uuid 头。
// 官方会先由 parse_request_header 填好默认值, 因此缺失时的可见行为不稳定;
// 本模块统一按 parameter error 处理, 见 doc.go 的差异说明。
func parseVerifyHeaders(header http.Header) (verifyRequest, error) {
	platform := strings.TrimSpace(header.Get("platform"))
	channel := strings.TrimSpace(header.Get("channel"))
	userid := strings.TrimSpace(header.Get("userid"))
	uuid := strings.TrimSpace(header.Get("uuid"))
	if platform == "" || channel == "" || userid == "" || uuid == "" {
		return verifyRequest{}, fail(codeInvalid, "parameter error")
	}
	id, err := strconv.ParseInt(userid, 10, 64)
	if err != nil {
		return verifyRequest{}, fail(codeInvalid, "parameter error")
	}
	return verifyRequest{Platform: platform, Channel: channel, UUID: uuid, UserID: id}, nil
}

// parseUpload 复现官方 uploadFightResult 的必填项, 并补上 PVP 结果完整性
// 校验 (roleId/targetId/filePath/result)。roleId 缺省取 userid 头, 与官方
// `isset($body['roleId']) ? $body['roleId'] : $userid` 一致。
func parseUpload(params map[string]any, header http.Header) (uploadRequest, error) {
	var req uploadRequest

	if raw, exists := params["roleId"]; exists && raw != nil {
		id, ok := toInt64(raw)
		if !ok {
			return uploadRequest{}, fail(codeInvalid, "parameter error")
		}
		req.RoleID = id
	} else {
		id, err := strconv.ParseInt(strings.TrimSpace(header.Get("userid")), 10, 64)
		if err != nil {
			return uploadRequest{}, fail(codeInvalid, "parameter error")
		}
		req.RoleID = id
	}
	if req.RoleID <= 0 {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}

	rawTarget, exists := params["targetId"]
	if !exists || rawTarget == nil {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	targetID, ok := toInt64(rawTarget)
	if !ok || targetID <= 0 {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	if targetID == req.RoleID {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	req.TargetID = targetID

	filePath, ok := textParam(params, "filePath")
	if !ok {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	cleanPath, ok := safeRelativePath(filePath)
	if !ok {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	req.FilePath = cleanPath

	result, ok := textParam(params, "result")
	if !ok {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	result = strings.TrimSpace(result)
	if result == "" || len(result) > maxResultLen || hasControl(result) {
		return uploadRequest{}, fail(codeInvalid, "parameter error")
	}
	req.Result = result

	var err error
	if req.RoleName, err = optionalText(params, "roleName", maxNameLen); err != nil {
		return uploadRequest{}, err
	}
	if req.TargetName, err = optionalText(params, "targetName", maxNameLen); err != nil {
		return uploadRequest{}, err
	}
	if req.RoleChannel, err = optionalText(params, "roleChanel", maxChannelLen); err != nil {
		return uploadRequest{}, err
	}
	if req.TargetChannel, err = optionalText(params, "targetChanel", maxChannelLen); err != nil {
		return uploadRequest{}, err
	}
	if req.RandomSeed, err = optionalText(params, "randomSeed", maxSeedLen); err != nil {
		return uploadRequest{}, err
	}
	if req.FightKey, err = optionalText(params, "fightKey", maxFightKeyLen); err != nil {
		return uploadRequest{}, err
	}
	if req.TotalFightTime, err = optionalScalar(params, "totalFightTime", maxTimeLen); err != nil {
		return uploadRequest{}, err
	}

	for _, key := range []string{"signature", "sign"} {
		value, ok, err := optionalTextPresent(params, key, maxFightKeyLen)
		if err != nil {
			return uploadRequest{}, err
		}
		if ok {
			req.Signature = value
			break
		}
	}

	if raw, exists := params["version"]; exists && raw != nil {
		version, ok := toInt64(raw)
		if !ok || version < 0 || version > maxVersion {
			return uploadRequest{}, fail(codeInvalid, "parameter error")
		}
		req.Version = version
	}
	return req, nil
}

// safeRelativePath 校验 PVP 回放文件路径: 只允许相对的字母数字路径, 不允许
// 绝对路径、URL、反斜杠或 .. 穿越。官方把它拼在 pre_url 后面直接读文件,
// 这层校验防止私服被当成任意 URL/文件读取器。
func safeRelativePath(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > maxPathLen || hasControl(value) {
		return "", false
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "\\") || strings.Contains(value, "\\") {
		return "", false
	}
	if strings.Contains(value, "://") || strings.Contains(value, "..") {
		return "", false
	}
	clean := path.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	for _, r := range clean {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == '/':
		default:
			return "", false
		}
	}
	return clean, true
}

func textParam(params map[string]any, key string) (string, bool) {
	value, exists := params[key]
	if !exists || value == nil {
		return "", false
	}
	return scalarText(value)
}

func optionalText(params map[string]any, key string, maxLen int) (string, error) {
	value, ok, err := optionalTextPresent(params, key, maxLen)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return strings.TrimSpace(value), nil
}

func optionalTextPresent(params map[string]any, key string, maxLen int) (string, bool, error) {
	value, exists := params[key]
	if !exists || value == nil {
		return "", false, nil
	}
	text, ok := scalarText(value)
	if !ok || len(text) > maxLen || hasControl(text) {
		return "", false, fail(codeInvalid, "parameter error")
	}
	return text, true, nil
}

// optionalScalar 接受 JSON 数字或字符串, 统一成字符串保存 (官方列是 text)。
func optionalScalar(params map[string]any, key string, maxLen int) (string, error) {
	value, exists := params[key]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := scalarText(value)
	if !ok || len(text) > maxLen || hasControl(text) {
		return "", fail(codeInvalid, "parameter error")
	}
	return text, nil
}

func scalarText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", false
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	default:
		return "", false
	}
}

func toInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		n, err := v.Int64()
		if err == nil {
			return n, true
		}
		f, ferr := v.Float64()
		if ferr != nil || f != math.Trunc(f) || f > math.MaxInt64 || f < math.MinInt64 {
			return 0, false
		}
		return int64(f), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v > math.MaxInt64 || v < math.MinInt64 {
			return 0, false
		}
		return int64(v), true
	case int:
		return int64(v), true
	case int64:
		return v, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

func hasControl(text string) bool {
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
