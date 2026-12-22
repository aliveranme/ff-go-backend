package social

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Module 实现社交/家族/七夕/实名与师门建设域的官方 HTTP 契约。
type Module struct {
	service    *Service
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	production bool
}

// New 构造社交模块; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	counter *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) *Module {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		// 内嵌资产是编译期产物, 加载失败是构建缺陷。
		panic("social: " + err.Error())
	}
	service, err := NewService(roles, economySvc, ledger, content, counter, log)
	if err != nil {
		panic("social: " + err.Error())
	}
	m := &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Option 调整模块运行参数。
type Option func(*Module)

// WithProduction 设置生产环境; 测试路由只对 uuid 含 fzjhtest 的账号开放。
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "social" }

// Migrations 实现 module.Module: 状态在角色档内, 余额在钱包, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务供组合根注入钩子与测试使用。
func (m *Module) Service() *Service { return m.service }

type endpoint struct {
	pattern string
	handler http.HandlerFunc
}

// endpoints 逐条照抄 docs/compat/official-routes.json 的方法与路径。
func (m *Module) endpoints() []endpoint {
	return []endpoint{
		// 舍友送礼 / 收礼。
		{"POST /api/v5/check_has_gift", m.handleCheckHasGift},
		{"POST /api/v5/get_gift", m.handleGetGift},
		{"POST /api/v5/send_gift", m.handleSendGift},
		// 好感度。
		{"POST /api/v5/get_user_intimacy", m.handleGetIntimacy},
		{"POST /api/v5/update_user_intimacy", m.handleUpdateIntimacy},
		// 师门声望 / 排行 / 同门。
		{"POST /api/v5/add_user_prestige", m.handleAddPrestige},
		{"POST /api/v5/get_user_prestige", m.handlePrestige},
		{"GET /api/v5/get_group_rank", m.handleGroupRank},
		{"POST /api/v5/get_user_group", m.handleUserGroup},
		{"GET /api/v5/get_all_intimacy", m.handleAllIntimacy},
		// 七夕祈福 / 牵线。
		{"GET /api/v5/get_wish_list/{type}", m.handleWishList},
		{"POST /api/v5/upload_wish_data", m.handleUploadWish},
		{"POST /api/v5/record_wished_data", m.handleRecordWish},
		{"POST /api/v5/add_qixi_record", m.handleAddQixi},
		{"GET /api/v5/get_qixi_record", m.handleQixiRecords},
		{"GET /api/v5/get_cp_task_data", m.handleCPTaskData},
		{"POST /api/v5/test_add_member", m.handleTestAddMember},
		{"POST /api/v5/test_del_member", m.handleTestDelMember},
		// 实名认证 (安全桩)。
		{"POST /api/v5/realname_auth", m.handleRealnameAuth},
		{"POST /api/v5/realname_send", m.handleRealnameSend},
		// 师门建设 / 师门日常。
		{"POST /api/v5/build_teacherBuild", m.handleTeacherBuild},
		{"POST /api/v5/donate_teacherBuild", m.handleTeacherDonate},
		{"POST /api/v5/upgrade_teacherBuild", m.handleTeacherUpgrade},
		{"POST /api/v5/start_teacherBuild_task", m.handleTeacherStart},
		{"POST /api/v5/finish_teacherBuild_task", m.handleTeacherFinish},
		{"POST /api/v5/stop_teacherBuild_task", m.handleTeacherStop},
		{"POST /api/v5/speedUp_teacherBuild_task", m.handleTeacherSpeedUp},
		{"POST /api/v5/get_teacherBuild_info", m.handleTeacherInfo},
		{"POST /api/v5/get_teacherBuild_list", m.handleTeacherList},
		{"POST /api/v5/get_teacherBuild_tasks", m.handleTeacherTasks},
		{"POST /api/v5/get_teacherBuild_donateInfo", m.handleTeacherDonateInfo},
		{"POST /api/v5/updata_teacherBuild_flag", m.handleTeacherFlag},
	}
}

// Register 注册官方路由; 协议未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	for _, ep := range m.endpoints() {
		mux.HandleFunc(ep.pattern, ep.handler)
	}
}

// OfficialPatterns 告知 fallback 这些端点已由本模块实现。
func (m *Module) OfficialPatterns() []string {
	eps := m.endpoints()
	out := make([]string, 0, len(eps))
	for _, ep := range eps {
		out = append(out, ep.pattern)
	}
	return out
}

// call 是一次官方请求的入参视图 (正文 + query + path)。
type call struct {
	account string
	userID  int64
	params  map[string]any
	request *http.Request
}

func (m *Module) newCall(r *http.Request) (*call, error) {
	userID := officialapi.UserID(r)
	if userID <= 0 {
		return nil, fail("缺少角色标识")
	}
	params := map[string]any{}
	if body, err := m.resp.Decode(r); err == nil && len(body) > 0 {
		var decoded map[string]any
		if json.Unmarshal(body, &decoded) == nil {
			for key, value := range decoded {
				params[key] = value
			}
		}
	}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			if _, exists := params[key]; !exists {
				params[key] = values[0]
			}
		}
	}
	return &call{
		account: officialapi.AccountID(r),
		userID:  userID,
		params:  params,
		request: r,
	}, nil
}

// text 读字符串参数: 正文/query 优先, 其次 URL 尾段。
func (c *call) text(name, fallback string) string {
	if value, ok := c.params[name]; ok {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				return typed
			}
		case json.Number:
			return typed.String()
		case float64:
			return strconv.FormatInt(int64(typed), 10)
		}
	}
	if value := c.request.PathValue(name); value != "" {
		return value
	}
	return fallback
}

// integer 读整数参数。
func (c *call) integer(name string, fallback int64) int64 {
	if value, ok := c.params[name]; ok {
		if parsed, ok := toInt64(value); ok {
			return parsed
		}
	}
	if value := c.request.PathValue(name); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

// float 读浮点参数 (师门上行的数字有时是字符串)。
func (c *call) float(name string, fallback float64) float64 {
	if value, ok := c.params[name]; ok {
		if parsed, ok := toFloat64(value); ok {
			return parsed
		}
	}
	return fallback
}

// boolean 读布尔参数 ("1"/"true" 都算真)。
func (c *call) boolean(name string, fallback bool) bool {
	value, ok := c.params[name]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes":
			return true
		case "0", "false", "no", "":
			return false
		}
	case float64:
		return typed != 0
	case json.Number:
		parsed, err := typed.Int64()
		return err == nil && parsed != 0
	}
	return fallback
}

// flags 读 addFlags/deleteFlags: 数组或 "a;b" 文本, 去空去重保序。
func (c *call) flags(name string) []string {
	value, ok := c.params[name]
	if !ok {
		return nil
	}
	var items []string
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			items = append(items, strings.TrimSpace(stringify(item)))
		}
	case string:
		items = strings.Split(typed, ";")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" && !containsString(out, item) {
			out = append(out, item)
		}
	}
	return out
}

func stringify(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case bool:
		if typed {
			return "1"
		}
		return "0"
	}
	return ""
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed, true
		}
		asFloat, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return int64(asFloat), true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
			return parsed, true
		}
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(parsed), true
		}
	}
	return 0, false
}

func toFloat64(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(text, 64)
		return parsed, err == nil
	}
	return 0, false
}

// invoke 统一处理入参解析、业务错误与加密应答。
func (m *Module) invoke(w http.ResponseWriter, r *http.Request, fn func(*call) (any, error)) {
	c, err := m.newCall(r)
	if err != nil {
		code, message, _ := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	data, err := fn(c)
	if err != nil {
		code, message, extra := reason(err)
		if code == 1 && message == "社交数据异常" {
			m.log.Error("social request failed", "path", r.URL.Path, "err", err)
		}
		payload := map[string]any{
			"errcode": code,
			"errmsg":  message,
			"rand_t":  officialapi.RandT(),
		}
		if extra != nil {
			data := make(map[string]any, len(extra)+1)
			for key, value := range extra {
				data[key] = value
			}
			data["dataVer"] = m.service.dataVer()
			payload["data"] = data
		}
		m.resp.Business(w, r, payload)
		return
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    withDataVer(m.service, data),
		"rand_t":  officialapi.RandT(),
	})
}

// withDataVer 给对象应答补 dataVer; 裸数组应答 (客户端用 ipairs) 原样返回。
func withDataVer(service *Service, data any) any {
	row, ok := data.(map[string]any)
	if !ok {
		return data
	}
	row["dataVer"] = service.dataVer()
	return row
}

// ---------------------------------------------------------------- 舍友送礼

func (m *Module) handleCheckHasGift(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		from := c.text("from_uid", c.text("userid", ""))
		return m.service.pendingGifts(r.Context(), c.account, c.userID, from)
	})
}

func (m *Module) handleGetGift(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		from := c.text("from_uid", "")
		return m.service.receiveGifts(r.Context(), c.account, c.userID, from)
	})
}

func (m *Module) handleSendGift(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.SendGift(r.Context(), c.account, c.userID, giftRequest{
			ToUID:       c.text("to_uid", c.text("userid", "")),
			Gift:        c.text("gift", c.text("itemId", "")),
			Num:         c.integer("num", c.integer("itemCount", 1)),
			AddIntimacy: c.integer("addIntimacy", 0),
			AddPrestige: c.integer("addPrestige", 0),
		})
	})
}

// ---------------------------------------------------------------- 好感度

func (m *Module) handleGetIntimacy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.UserIntimacy(r.Context(), c.account, c.userID, c.text("to_uid", ""))
	})
}

func (m *Module) handleUpdateIntimacy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.UpdateIntimacy(r.Context(), c.account, c.userID,
			c.text("to_uid", ""), c.integer("intimacy", 0), c.text("event", ""))
	})
}

// ---------------------------------------------------------------- 声望 / 排行 / 同门

func (m *Module) handleAddPrestige(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.AddPrestige(r.Context(), c.account, c.userID,
			c.integer("addPrestige", 0), c.text("event", ""), c.text("menpai", ""))
	})
}

func (m *Module) handlePrestige(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.Prestige(r.Context(), c.account, c.userID, c.text("menpai", ""))
	})
}

func (m *Module) handleGroupRank(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.GroupRank(r.Context(), c.account, c.userID)
	})
}

func (m *Module) handleUserGroup(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.UserGroup(r.Context(), c.account, c.userID)
	})
}

func (m *Module) handleAllIntimacy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.AllIntimacy(r.Context(), c.account, c.userID)
	})
}

// ---------------------------------------------------------------- 七夕

func (m *Module) handleWishList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.WishList(r.Context(), c.account, c.userID, c.text("type", ""))
	})
}

func (m *Module) handleCPTaskData(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.CPTaskData(r.Context(), c.account, c.userID)
	})
}

func (m *Module) handleUploadWish(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.UploadWish(r.Context(), c.account, c.userID, wishRequest{
			WishID:    c.text("wish_id", ""),
			WishType:  c.text("wish_type", ""),
			WishValue: c.integer("wish_val", 0),
			Menpai:    c.text("menpai", ""),
			Lv:        c.integer("lv", 0),
			Sex:       c.text("sex", ""),
			Looks:     c.integer("looks", 0),
			Portrait:  c.text("portrait", ""),
			Yueka:     c.boolean("yueka", false),
		})
	})
}

func (m *Module) handleRecordWish(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.RecordWish(r.Context(), c.account, c.userID,
			c.integer("record_id", 0), c.text("wish_userid", c.text("userid", "")))
	})
}

func (m *Module) handleAddQixi(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		upload := c.text("uploadStr", c.text("upload_str", ""))
		return m.service.AddQixiRecord(r.Context(), c.account, c.userID,
			upload, c.integer("ratio", 0))
	})
}

func (m *Module) handleQixiRecords(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.QixiRecords(r.Context(), c.account, c.userID)
	})
}

// ---------------------------------------------------------------- 实名认证

func (m *Module) handleRealnameSend(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.RealnameSend(c.text("phone", ""))
	})
}

func (m *Module) handleRealnameAuth(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.RealnameAuth(r.Context(), c.account, c.userID,
			c.text("username", ""), c.text("idcard", ""), c.text("phone", ""),
			c.text("code", c.text("verify_code", "")))
	})
}

// ---------------------------------------------------------------- 师门建设

func (m *Module) teacherFamily(c *call) string {
	return c.text("familyId", "1")
}

func (m *Module) handleTeacherInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherInfo(r.Context(), c.account, c.userID, m.teacherFamily(c))
	})
}

func (m *Module) handleTeacherList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherList(r.Context(), c.account, c.userID, m.teacherFamily(c))
	})
}

func (m *Module) handleTeacherTasks(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherTasks(r.Context(), c.account, c.userID, m.teacherFamily(c))
	})
}

func (m *Module) handleTeacherDonateInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherDonateInfo(r.Context(), c.account, c.userID,
			m.teacherFamily(c), c.text("buildTypeId", ""))
	})
}

func (m *Module) handleTeacherFlag(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherFlag(r.Context(), c.account, c.userID, m.teacherFamily(c),
			c.flags("addFlags"), c.flags("deleteFlags"))
	})
}

func (m *Module) handleTeacherBuild(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherBuild(r.Context(), c.account, c.userID,
			m.teacherFamily(c), c.text("buildTypeId", ""))
	})
}

func (m *Module) handleTeacherDonate(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherDonate(r.Context(), c.account, c.userID, m.teacherFamily(c),
			c.text("buildTypeId", ""), c.text("donateId", ""), c.integer("currencyVersion", 0))
	})
}

func (m *Module) handleTeacherUpgrade(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherUpgrade(r.Context(), c.account, c.userID,
			m.teacherFamily(c), c.text("buildTypeId", ""))
	})
}

func (m *Module) handleTeacherStart(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherStart(r.Context(), c.account, c.userID,
			m.teacherFamily(c), c.text("taskId", ""))
	})
}

func (m *Module) handleTeacherFinish(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherFinish(r.Context(), c.account, c.userID, m.teacherFamily(c))
	})
}

func (m *Module) handleTeacherStop(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherStop(r.Context(), c.account, c.userID, m.teacherFamily(c))
	})
}

func (m *Module) handleTeacherSpeedUp(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherSpeedUp(r.Context(), c.account, c.userID,
			m.teacherFamily(c), c.integer("cost", 1))
	})
}
