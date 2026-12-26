package meridian

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Official routes, verbatim from docs/compat/official-routes.json.
const (
	pathHiddenInfo = "/api/v5/get_hidden_meridian_info"

	pathUnlockGems       = "/api/v5/unlock_hidden_meridian_gems"
	pathStartVessel      = "/api/v5/start_thoroughfare_vessel"
	pathFinishVessel     = "/api/v5/finish_thoroughfare_vessel"
	pathCancelVessel     = "/api/v5/cancel_thoroughfare_vessel"
	pathAccelerateVessel = "/api/v5/accelerate_thoroughfare_vessel"

	pathStartBreak      = "/api/v5/start_break_through_realm"
	pathFinishBreak     = "/api/v5/finish_break_through_realm"
	pathCancelBreak     = "/api/v5/cancel_break_through_realm"
	pathAccelerateBreak = "/api/v5/accelerate_break_through_realm"

	pathGuidance     = "/api/v5/execute_sectGuidance"
	pathGuidanceInfo = "/api/v5/get_sectGuidance_info"

	pathXiuLianStart  = "/api/v5/xiuLianStart"
	pathXiuLianFinish = "/api/v5/xiuLianFinish"
	pathXiuLianXGS    = "/api/v5/xiuLianUseXingGongSan"
	pathXiuLianState  = "/api/v5/getXiuLianState"
	pathXiuLianData   = "/api/v5/getXiuLianData"

	pathLianGongStart  = "/api/v5/lianGongStart"
	pathLianGongFinish = "/api/v5/lianGongFinish"
	pathLianGongXGS    = "/api/v5/lianGongUseXingGongSan"
	pathLianGongState  = "/api/v5/getLianGongState"
	pathLianGongData   = "/api/v5/getLianGongData"

	pathInsightData   = "/api/v5/get_insight_data"
	pathInsightStart  = "/api/v5/start_insight"
	pathInsightCancel = "/api/v5/cancel_insight"
	pathInsightDone   = "/api/v5/complete_insight"
	pathInsightFuse   = "/api/v5/execute_fuse"
	pathInsightAdv    = "/api/v5/advance_insight_realm"
)

// Option configures module dependencies beyond the base constructor.
type Option func(*Service)

// WithPractice injects the fist module's xinshen/tili ledger used by practice
// sessions (修炼/练功). Without it, practice endpoints remain protocol-compatible
// but do not deduct/refund.
func WithPractice(ledger PracticeLedger) Option {
	return func(s *Service) {
		if ledger != nil {
			s.practice = ledger
		}
	}
}

// Module implements the hidden-meridian and insight HTTP contracts.
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New builds the module. State lives in the role document, so no SQL handle is
// needed; proto nil keeps the service alive without registering routes.
func New(roles *roledata.Service, economySvc *economy.Service, counter *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		// Embedded assets are a build-time product; failing to decode them is a
		// build defect, not a runtime business error.
		panic("meridian: loading embedded content: " + err.Error())
	}
	service, err := NewService(roles, economySvc, content, counter, log)
	if err != nil {
		panic("meridian: constructing service: " + err.Error())
	}
	for _, opt := range opts {
		opt(service)
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name implements module.Module.
func (m *Module) Name() string { return "meridian" }

// Migrations implements module.Module: all state is in the role document.
func (m *Module) Migrations() fs.FS { return nil }

// Service exposes the domain service to the composition root.
func (m *Module) Service() *Service { return m.service }

// Register mounts the official routes; without protocol keys nothing is
// exposed and nothing reports success.
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	mux.HandleFunc("GET "+pathHiddenInfo, m.handleHiddenInfo)
	mux.HandleFunc("POST "+pathUnlockGems, m.handleUnlockGems)
	mux.HandleFunc("POST "+pathStartVessel, m.handleStartVessel)
	mux.HandleFunc("POST "+pathFinishVessel, m.handleFinishVessel)
	mux.HandleFunc("POST "+pathCancelVessel, m.handleCancelVessel)
	mux.HandleFunc("POST "+pathAccelerateVessel, m.handleAccelerateVessel)
	mux.HandleFunc("POST "+pathStartBreak, m.handleStartBreak)
	mux.HandleFunc("POST "+pathFinishBreak, m.handleFinishBreak)
	mux.HandleFunc("POST "+pathCancelBreak, m.handleCancelBreak)
	mux.HandleFunc("POST "+pathAccelerateBreak, m.handleAccelerateBreak)
	mux.HandleFunc("POST "+pathGuidance, m.handleGuidance)
	mux.HandleFunc("POST "+pathGuidanceInfo, m.handleGuidanceInfo)
	mux.HandleFunc("POST "+pathXiuLianStart, m.handlePracticeStart(practiceXiuLian))
	mux.HandleFunc("POST "+pathXiuLianFinish, m.handlePracticeFinish(practiceXiuLian))
	mux.HandleFunc("POST "+pathXiuLianXGS, m.handlePracticeXGS(practiceXiuLian))
	mux.HandleFunc("POST "+pathXiuLianState, m.handlePracticeState(practiceXiuLian))
	mux.HandleFunc("POST "+pathXiuLianData, m.handlePracticeData(practiceXiuLian))
	mux.HandleFunc("POST "+pathLianGongStart, m.handlePracticeStart(practiceLianGong))
	mux.HandleFunc("POST "+pathLianGongFinish, m.handlePracticeFinish(practiceLianGong))
	mux.HandleFunc("POST "+pathLianGongXGS, m.handlePracticeXGS(practiceLianGong))
	mux.HandleFunc("POST "+pathLianGongState, m.handlePracticeState(practiceLianGong))
	mux.HandleFunc("POST "+pathLianGongData, m.handlePracticeData(practiceLianGong))
	mux.HandleFunc("POST "+pathInsightData, m.handleInsightData)
	mux.HandleFunc("POST "+pathInsightStart, m.handleInsightStart)
	mux.HandleFunc("POST "+pathInsightCancel, m.handleInsightCancel)
	mux.HandleFunc("POST "+pathInsightDone, m.handleInsightDone)
	mux.HandleFunc("POST "+pathInsightFuse, m.handleInsightFuse)
	mux.HandleFunc("POST "+pathInsightAdv, m.handleInsightAdvance)
}

// OfficialPatterns lists the routes implemented here so officialapi's fallback
// does not answer them.
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET " + pathHiddenInfo,
		"POST " + pathUnlockGems,
		"POST " + pathStartVessel,
		"POST " + pathFinishVessel,
		"POST " + pathCancelVessel,
		"POST " + pathAccelerateVessel,
		"POST " + pathStartBreak,
		"POST " + pathFinishBreak,
		"POST " + pathCancelBreak,
		"POST " + pathAccelerateBreak,
		"POST " + pathGuidance,
		"POST " + pathGuidanceInfo,
		"POST " + pathXiuLianStart,
		"POST " + pathXiuLianFinish,
		"POST " + pathXiuLianXGS,
		"POST " + pathXiuLianState,
		"POST " + pathXiuLianData,
		"POST " + pathLianGongStart,
		"POST " + pathLianGongFinish,
		"POST " + pathLianGongXGS,
		"POST " + pathLianGongState,
		"POST " + pathLianGongData,
		"POST " + pathInsightData,
		"POST " + pathInsightStart,
		"POST " + pathInsightCancel,
		"POST " + pathInsightDone,
		"POST " + pathInsightFuse,
		"POST " + pathInsightAdv,
	}
}

var _ module.Module = (*Module)(nil)

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail maps a domain rejection to official errcode 1 and unexpected failures to
// errcode 3 (never a fake success).
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if message, ok := businessMessage(err); ok {
		m.resp.Error(w, r, 1, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, 1, "获取存档失败")
		return
	}
	m.log.Error("meridian request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器繁忙，请稍后再试")
}

func (m *Module) account(r *http.Request) (string, int64) {
	return officialapi.AccountID(r), officialapi.UserID(r)
}

func (m *Module) respond(w http.ResponseWriter, r *http.Request, data map[string]any, err error) {
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

func (m *Module) handleHiddenInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.HiddenInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleUnlockGems(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.UnlockGems(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleStartVessel(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.StartVessel(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleFinishVessel(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.FinishVessel(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleCancelVessel(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CancelVessel(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleAccelerateVessel(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	cost, _, err := intParam(body, "cost")
	if err != nil {
		m.fail(w, r, fail("参数异常"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.AccelerateVessel(r.Context(), account, user, stringParam(body, "id"), cost)
	m.respond(w, r, data, err)
}

func (m *Module) handleStartBreak(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.StartBreakThrough(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleFinishBreak(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.FinishBreakThrough(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleCancelBreak(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CancelBreakThrough(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleAccelerateBreak(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	cost, _, err := intParam(body, "cost")
	if err != nil {
		m.fail(w, r, fail("参数异常"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.AccelerateBreakThrough(r.Context(), account, user, stringParam(body, "id"), cost)
	m.respond(w, r, data, err)
}

func (m *Module) handleGuidance(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ExecuteGuidance(r.Context(), account, user, stringParam(body, "id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleGuidanceInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.GuidanceInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handlePracticeStart(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		account, user := m.account(r)
		data, err := m.service.StartPractice(r.Context(), account, user, kind, body)
		m.respond(w, r, data, err)
	}
}

func (m *Module) handlePracticeFinish(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		account, user := m.account(r)
		data, err := m.service.FinishPractice(r.Context(), account, user, kind, body)
		m.respond(w, r, data, err)
	}
}

func (m *Module) handlePracticeXGS(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, user := m.account(r)
		data, err := m.service.UseXGS(r.Context(), account, user, kind)
		m.respond(w, r, data, err)
	}
}

func (m *Module) handlePracticeState(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, user := m.account(r)
		data, err := m.service.PracticeState(r.Context(), account, user, kind)
		m.respond(w, r, data, err)
	}
}

func (m *Module) handlePracticeData(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, user := m.account(r)
		data, err := m.service.PracticeData(r.Context(), account, user, kind)
		m.respond(w, r, data, err)
	}
}

func (m *Module) handleInsightData(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.GetInsightData(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleInsightStart(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.StartInsight(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleInsightCancel(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CancelInsight(r.Context(), account, user, stringParam(body, "zhaoId", "zhaoid"))
	m.respond(w, r, data, err)
}

func (m *Module) handleInsightDone(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CompleteInsight(r.Context(), account, user, stringParam(body, "zhaoId", "zhaoid"))
	m.respond(w, r, data, err)
}

func (m *Module) handleInsightFuse(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ExecuteFuse(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleInsightAdvance(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.AdvanceRealm(r.Context(), account, user)
	m.respond(w, r, data, err)
}
