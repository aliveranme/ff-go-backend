package tasksystem

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (docs/compat/official-routes.json): 路径逐条照抄路由表。
//
// 官方 get_task_list 声明为 GET; 客户端历史调用走 POST。这里同时注册
// GET (官方路由) 与 POST (历史客户端), 两条路径共享同一处理器。
const (
	pathTaskList         = "POST /api/v5/get_task_list"
	pathTaskListGet      = "GET /api/v5/get_task_list"
	pathTrainingList     = "POST /api/v5/get_training_task_list"
	pathTrainingPoint    = "POST /api/v5/add_training_task_point"
	pathTrainingReward   = "POST /api/v5/get_training_task_reward"
	pathTrainingRefresh  = "POST /api/v5/refresh_training_task_list"
	pathSameMenpaiList   = "POST /api/v5/get_same_menpai_user_list"
	pathAddZhipaiRecord  = "POST /api/v5/add_zhipai_task_record"
	pathZhipaiRecords    = "GET /api/v5/get_zhipai_task_record"
	pathZhipaiTaskReward = "POST /api/v5/get_zhipai_task_reward"
)

// Module 实现任务系统域 (TaskSystemController + TaskController 指派部分) 的
// 官方 HTTP 契约。
type Module struct {
	roles    *roledata.Service
	economy  *economy.Service
	mail     *mailbox.Service
	peers    PeerDirectory
	content  *content
	resp     officialapi.Responder
	proto    *protocol.Store
	versions *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
}

// Option 覆盖模块默认配置 (测试用)。
type Option func(*Module)

// WithClock 注入时钟; nil 时使用 time.Now。
func WithClock(now func() time.Time) Option {
	return func(m *Module) {
		if now != nil {
			m.now = now
		}
	}
}

// WithPeerDirectory 注入同门玩家目录; 默认没有任何同门 (列表为空)。
func WithPeerDirectory(dir PeerDirectory) Option {
	return func(m *Module) {
		if dir != nil {
			m.peers = dir
		}
	}
}

// New 构造任务系统模块。依赖由组合根注入; proto 为空时只保留领域逻辑,
// 不挂路由 (与 activity 模块一致)。
func New(
	roles *roledata.Service,
	economySvc *economy.Service,
	mail *mailbox.Service,
	proto *protocol.Store,
	versions *dataver.Counter,
	log *slog.Logger,
	opts ...Option,
) (*Module, error) {
	if roles == nil {
		return nil, errors.New("tasksystem: roledata service is required")
	}
	if economySvc == nil {
		return nil, errors.New("tasksystem: economy service is required")
	}
	if log == nil {
		log = slog.Default()
	}
	if versions == nil {
		versions = dataver.New(0)
	}
	cfg, err := loadContent()
	if err != nil {
		return nil, err
	}
	m := &Module{
		roles:    roles,
		economy:  economySvc,
		mail:     mail,
		peers:    emptyPeers{},
		content:  cfg,
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		versions: versions,
		log:      log,
		now:      func() time.Time { return time.Now().In(cstZone) },
	}
	for _, opt := range opts {
		opt(m)
	}
	return m, nil
}

// cstZone 统一使用官方 UTC+8 时区做日期键。
var cstZone = time.FixedZone("CST", 8*3600)

// Name 实现 module.Module。
func (m *Module) Name() string { return "tasksystem" }

// Migrations 实现 module.Module: 状态在角色档内, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 挂载 6 条官方任务/指派接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathTaskList, m.endpoint(m.handleTaskList))
	mux.HandleFunc(pathTaskListGet, m.endpoint(m.handleTaskList))
	mux.HandleFunc(pathTrainingList, m.endpoint(m.handleTrainingList))
	mux.HandleFunc(pathTrainingPoint, m.endpoint(m.handleTrainingPoint))
	mux.HandleFunc(pathTrainingReward, m.endpoint(m.handleTrainingReward))
	mux.HandleFunc(pathTrainingRefresh, m.endpoint(m.handleTrainingRefresh))
	mux.HandleFunc(pathSameMenpaiList, m.endpoint(m.handleSameMenpaiList))
	mux.HandleFunc(pathAddZhipaiRecord, m.endpoint(m.handleAddZhipaiRecord))
	mux.HandleFunc(pathZhipaiRecords, m.endpointAny(m.handleGetZhipaiRecord))
	mux.HandleFunc(pathZhipaiTaskReward, m.endpoint(m.handleZhipaiReward))
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathTaskList,
		pathTaskListGet,
		pathTrainingList,
		pathTrainingPoint,
		pathTrainingReward,
		pathTrainingRefresh,
		pathSameMenpaiList,
		pathAddZhipaiRecord,
		pathZhipaiRecords,
		pathZhipaiTaskReward,
	}
}

var _ module.Module = (*Module)(nil)

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params, err := m.params(r)
		if err != nil {
			m.log.Warn("decoding tasksystem request", "path", r.URL.Path, "err", err)
			m.fail(w, r, 1, "参数异常")
			return
		}
		data, err := fn(r, params)
		if err != nil {
			var failure *failure
			if errors.As(err, &failure) {
				m.fail(w, r, failure.code, failure.msg)
				return
			}
			m.log.Error("tasksystem endpoint failed", "path", r.URL.Path, "err", err)
			m.fail(w, r, 1, "服务器错误")
			return
		}
		m.ok(w, r, data)
	}
}

// endpointAny 与 endpoint 相同, 但允许 data 直接是数组 (get_zhipai_task_record)。
func (m *Module) endpointAny(fn func(*http.Request, map[string]any) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params, err := m.params(r)
		if err != nil {
			m.log.Warn("decoding tasksystem request", "path", r.URL.Path, "err", err)
			m.fail(w, r, 1, "参数异常")
			return
		}
		data, err := fn(r, params)
		if err != nil {
			var failure *failure
			if errors.As(err, &failure) {
				m.fail(w, r, failure.code, failure.msg)
				return
			}
			m.log.Error("tasksystem endpoint failed", "path", r.URL.Path, "err", err)
			m.fail(w, r, 1, "服务器错误")
			return
		}
		payload := map[string]any{"errcode": 0}
		if data != nil {
			payload["data"] = data
		}
		m.resp.Business(w, r, payload)
	}
}

// failure 是官方 get_fail_info 的等价物。
type failure struct {
	code int
	msg  string
}

func (f *failure) Error() string { return f.msg }

func fail(code int, msg string) error { return &failure{code: code, msg: msg} }

// ok 写出官方 success 形状: 有 data 时带 data, 否则只有 errcode。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	payload := map[string]any{"errcode": 0}
	if data != nil {
		payload["data"] = data
	}
	m.resp.Business(w, r, payload)
}

// fail 写出官方 fail 形状。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, code int, msg string) {
	m.resp.Business(w, r, map[string]any{
		"errcode": code,
		"errmsg":  msg,
	})
}

// params 合并 query 与解密后的 body (body 优先)。
func (m *Module) params(r *http.Request) (map[string]any, error) {
	out := map[string]any{}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 {
		return out, nil
	}
	var body map[string]any
	if err := json.Unmarshal(plain, &body); err != nil {
		return nil, fmt.Errorf("tasksystem: decoding body: %w", err)
	}
	for key, value := range body {
		out[key] = value
	}
	return out, nil
}

// user 取当前角色; 官方接口都以 userid 头定位角色。
func (m *Module) user(r *http.Request) (accountID string, userID int64, err error) {
	userID = officialapi.UserID(r)
	if userID <= 0 {
		return "", 0, fail(1, "参数异常")
	}
	return officialapi.AccountID(r), userID, nil
}

// nextDataVer 返回进程级单调 dataVer。
func (m *Module) nextDataVer() int64 { return m.versions.Next() }

// textParam 取字符串参数; 数字参数也转成字符串。
func textParam(params map[string]any, key string) string {
	value, ok := params[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	}
	return ""
}

// intParam 取整数参数。
func intParam(params map[string]any, key string) (int64, bool) {
	value, ok := params[key]
	if !ok || value == nil {
		return 0, false
	}
	switch v := value.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
		if f, err := v.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(v), true
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n, true
		}
	case int64:
		return v, true
	case int:
		return int64(v), true
	}
	return 0, false
}

// boolParam 取 0/1 开关。
func boolParam(params map[string]any, key string) (int64, bool) {
	n, ok := intParam(params, key)
	if !ok || (n != 0 && n != 1) {
		return 0, false
	}
	return n, true
}

// stringList 取字符串数组 (客户端 taskList = 开放的任务类型池)。
func stringList(params map[string]any, key string) ([]string, bool) {
	value, ok := params[key]
	if !ok || value == nil {
		return nil, false
	}
	switch list := value.(type) {
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			switch v := item.(type) {
			case string:
				out = append(out, v)
			case json.Number:
				out = append(out, v.String())
			case float64:
				out = append(out, strconv.FormatFloat(v, 'f', -1, 64))
			}
		}
		return out, true
	case []string:
		return list, true
	}
	return nil, false
}

// dayKey 返回配表口径的日期 (YYYYMMDD, 本地时区)。
func dayKey(t time.Time) string { return t.Format("20060102") }

// dateKey 返回配表口径的日期 (YYYY-MM-DD)。
func dateKey(t time.Time) string { return t.Format("2006-01-02") }

// businessDay 返回官方 05:00 换日口径下的业务日 (用于指派/领取次数)。
func businessDay(t time.Time) string {
	if t.Hour() < 5 {
		return dateKey(t.AddDate(0, 0, -1))
	}
	return dateKey(t)
}

// businessStart 返回业务日的起点 (05:00:00)。
func businessStart(t time.Time) time.Time {
	year, month, day := t.Date()
	start := time.Date(year, month, day, 5, 0, 0, 0, t.Location())
	if t.Before(start) {
		return start.AddDate(0, 0, -1)
	}
	return start
}

// weekBounds 返回本周 (周一 00:00:00) 的起止时间。
func weekBounds(t time.Time) (time.Time, time.Time) {
	offset := (int(t.Weekday()) + 6) % 7 // 周一 = 0
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).AddDate(0, 0, -offset)
	return start, start.AddDate(0, 0, 7).Add(-time.Second)
}

// roleCurrencyVersion 读取角色档的 currencyVersion。
func roleCurrencyVersion(role *roledata.Role) int64 {
	version := role.Int("currencyVersion")
	if version <= 0 {
		return economy.DefaultCurrencyVersion
	}
	return version
}

// detRNG 是确定性加权抽样器 (任务/指派列表按种子稳定, 测试可复现)。
type detRNG struct{ state uint64 }

func newDetRNG(seed string) *detRNG {
	hash := uint64(1469598103934665603)
	for i := 0; i < len(seed); i++ {
		hash ^= uint64(seed[i])
		hash *= 1099511628211
	}
	if hash == 0 {
		hash = 1
	}
	return &detRNG{state: hash}
}

func (r *detRNG) next() uint64 {
	r.state ^= r.state << 13
	r.state ^= r.state >> 7
	r.state ^= r.state << 17
	return r.state
}

func (r *detRNG) intN(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.next() % uint64(n))
}

// pickWeighted 按权重取一个下标。
func (r *detRNG) pickWeighted(weights []int64) int {
	var total int64
	for _, weight := range weights {
		if weight > 0 {
			total += weight
		}
	}
	if total <= 0 {
		return r.intN(len(weights))
	}
	draw := int64(r.next() % uint64(total))
	var acc int64
	for i, weight := range weights {
		if weight <= 0 {
			continue
		}
		acc += weight
		if draw < acc {
			return i
		}
	}
	return len(weights) - 1
}

// pickN 无放回抽 n 个下标。
func (r *detRNG) pickN(weights []int64, n int) []int {
	indices := make([]int, 0, n)
	used := make([]bool, len(weights))
	for len(indices) < n {
		remaining := make([]int64, 0, len(weights))
		left := make([]int, 0, len(weights))
		for i, weight := range weights {
			if used[i] {
				continue
			}
			remaining = append(remaining, weight)
			left = append(left, i)
		}
		if len(left) == 0 {
			break
		}
		chosen := left[r.pickWeighted(remaining)]
		indices = append(indices, chosen)
		used[chosen] = true
	}
	return indices
}
