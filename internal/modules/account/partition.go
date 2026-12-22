package account

import (
	"net/http"
	"regexp"
	"strings"
)

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// 老包迁移到新分区: 官方按 email + 验证码查 tbl_game_user 并搬档。
// 本服账号以 uuid 为主键、没有 email 绑定, 因此只做参数校验并返回官方的
// "邮箱不存在" 失败, 不做假迁移。
func (m *Module) handleMigratePackage(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Error(w, r, 1, "参数错误")
		return
	}
	email := strings.TrimSpace(stringValue(body["email"]))
	if !emailPattern.MatchString(email) {
		m.resp.Error(w, r, 1, "参数错误")
		return
	}
	if _, ok := intValue(body["verify_code"]); !ok {
		m.resp.Error(w, r, 1, "参数错误")
		return
	}
	m.resp.Error(w, r, 4, "邮箱不存在.")
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func intValue(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	default:
		return 0, false
	}
}
