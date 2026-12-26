package anniversary

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	mailTitle = "十载共此约"
	mailBody  = "少侠，我们在发放奖励时发现您背包已满/道具已达可持有上限，这是我们替您保管的道具，请注意领取。"
)

// cstZone 统一使用官方 UTC+8 时区做登录日切。
var cstZone = time.FixedZone("CST", 8*3600)

// Module 是「十载共此约」登录奖励域。
type Module struct {
	roles *roledata.Service
	mail  *mailbox.Service
	resp  officialapi.Responder
	proto *protocol.Store
	log   *slog.Logger
	now   func() time.Time
}

// New 构造模块；mail 可为 nil（此时邮件模式退化为直接入包）。
func New(roles *roledata.Service, mail *mailbox.Service, proto *protocol.Store, log *slog.Logger) *Module {
	return &Module{
		roles: roles,
		mail:  mail,
		resp:  officialapi.NewResponder(proto, log),
		proto: proto,
		log:   log,
		now:   func() time.Time { return time.Now().In(cstZone) },
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "anniversary" }

// Migrations 实现 module.Module：状态在角色档内，无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 挂载 3 条官方登录奖励接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	mux.HandleFunc("POST /api/v5/get_new_login_reward_Info", m.handleInfo)
	mux.HandleFunc("POST /api/v5/claim_all_new_login_reward", m.handleClaimAll)
	mux.HandleFunc("POST /api/v5/claim_single_new_login_reward", m.handleClaimSingle)
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST /api/v5/get_new_login_reward_Info",
		"POST /api/v5/claim_all_new_login_reward",
		"POST /api/v5/claim_single_new_login_reward",
	}
}

func (m *Module) params(r *http.Request) map[string]any {
	out := map[string]any{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	if body, err := m.resp.Decode(r); err == nil && len(body) > 0 {
		var decoded map[string]any
		if json.Unmarshal(body, &decoded) == nil {
			for k, v := range decoded {
				if _, exists := out[k]; !exists {
					out[k] = v
				}
			}
		}
	}
	return out
}

func intParam(params map[string]any, key string, fallback int) int {
	v, ok := params[key]
	if !ok {
		return fallback
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		if n, err := strconv.Atoi(t); err == nil {
			return n
		}
	}
	return fallback
}

// gameDay 返回 05:00 分界的活动日 (YYYY-MM-DD, 与全服日切口径一致)。
func (m *Module) gameDay() string {
	return m.now().Add(-5 * time.Hour).Format("2006-01-02")
}

func (m *Module) dailyRecord(st *state, today string) bool {
	if st.Today == today {
		return false
	}
	st.Today = today
	st.Days++
	if st.Days <= cyclicMax {
		st.Cyclic.Accumulate++
	}
	return true
}

func (m *Module) unlock(st *state, level int) {
	if st.Cyclic.Accumulate > 0 && level >= cyclicMinLv {
		st.Cyclic.Claimable += st.Cyclic.Accumulate
		st.Cyclic.Accumulate = 0
	}
	for _, pool := range cumulativePools {
		for _, row := range pool.rows {
			day := row[0]
			key := field(pool.id, day)
			if st.Cumulative[key] == 0 && level >= pool.level && day <= st.Days {
				st.Cumulative[key] = 1
			}
		}
	}
}
