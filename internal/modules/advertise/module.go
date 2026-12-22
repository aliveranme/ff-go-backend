package advertise

import (
	"database/sql"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const (
	pathRecordNotify   = "GET /api/service_android/record_notify"
	pathReportAds      = "POST /api/service_android/report_ads_info"
	pathRecordNotifyV5 = "GET /api/v5/record_notify"
	pathReportAdsV5    = "POST /api/v5/report_ads_info"

	maxBodyBytes = 64 << 10
	maxTextField = 512
	maxRows      = 10000
)

// Module 实现 AdvertisementController 的广告转化/统计上报契约。
//
// 官方写 tbl_game_adver / tbl_ads_info 两套管理库; 本服单机部署用一张
// SQLite 表按 kind 区分, 只保留最近 maxRows 行, 不参与游戏经济。
type Module struct {
	db  *sql.DB
	log *slog.Logger
	now func() time.Time
}

// New 构造广告统计模块。
func New(db *sql.DB, log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	return &Module{db: db, log: log, now: time.Now}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "advertise" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("advertise: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Register 实现 module.Module。两个接口都返回普通 JSON, 因为官方把
// record_notify/report_ads_info 放在 pass_check_api 免签名单里。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc(pathRecordNotify, m.handleRecordNotify)
	mux.HandleFunc(pathRecordNotifyV5, m.handleRecordNotify)
	mux.HandleFunc(pathReportAds, m.handleReportAds)
	mux.HandleFunc(pathReportAdsV5, m.handleReportAds)
}

// OfficialPatterns 实现 module.Module。
func (m *Module) OfficialPatterns() []string {
	return []string{pathRecordNotify, pathReportAds}
}

func (m *Module) handleRecordNotify(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	clickID := strings.TrimSpace(query.Get("clickid"))
	if clickID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"res": false, "msg": "参数错误"})
		return
	}
	event := event{
		Kind:    "notify",
		ClickID: clip(clickID),
		Other: clip(strings.Join([]string{
			query.Get("ip"), query.Get("imei_md5"), query.Get("androidid_md5"),
			query.Get("oaid_md5"), query.Get("mac_md5"), query.Get("os"),
			query.Get("osv"), query.Get("make"), query.Get("model"),
			query.Get("crid"), query.Get("pkg"),
		}, "|")),
		AccountID: clip(r.Header.Get("uuid")),
		UserID:    parseID(r.Header.Get("userid")),
		Channel:   clip(r.Header.Get("channel")),
	}
	if err := m.insert(r, event); err != nil {
		m.log.ErrorContext(r.Context(), "advertise: record_notify insert failed", "error", err)
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "message": "DB_ERROR"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "OK"})
}

type reportBody struct {
	AdID    any `json:"adid"`
	Status  any `json:"status"`
	ErrCode any `json:"errcode"`
	ErrMsg  any `json:"errmsg"`
	Extra   any `json:"extra"`
	Text    any `json:"text"`
}

func (m *Module) handleReportAds(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil || len(raw) > maxBodyBytes {
		writeJSON(w, http.StatusOK, map[string]any{"errcode": -1, "errmsg": "params error!!!"})
		return
	}
	var body reportBody
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"errcode": -1, "errmsg": "params error!!!"})
			return
		}
	}
	adID, adOK := scalarText(body.AdID)
	status, statusOK := scalarInt(body.Status)
	if !adOK || !statusOK || adID == "" || status == -1 {
		writeJSON(w, http.StatusOK, map[string]any{"errcode": -1, "errmsg": "params error!!!"})
		return
	}
	code, _ := scalarInt(body.ErrCode)
	event := event{
		Kind:      "report",
		AdID:      clip(adID),
		Status:    status,
		ErrCode:   code,
		ErrMsg:    clip(scalarOrEmpty(body.ErrMsg)),
		Extra:     clip(scalarOrEmpty(body.Extra)),
		Other:     clip(scalarOrEmpty(body.Text)),
		AccountID: clip(r.Header.Get("uuid")),
		UserID:    parseID(r.Header.Get("userid")),
		Channel:   clip(r.Header.Get("channel")),
	}
	if err := m.insert(r, event); err != nil {
		m.log.ErrorContext(r.Context(), "advertise: report_ads_info insert failed", "error", err)
		writeJSON(w, http.StatusOK, map[string]any{"errcode": 500, "errmsg": "DB_ERROR"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"errcode": 0, "errmsg": "OK"})
}

type event struct {
	Kind      string
	ClickID   string
	AdID      string
	Status    int64
	ErrCode   int64
	ErrMsg    string
	Extra     string
	Other     string
	AccountID string
	UserID    int64
	Channel   string
}

func (m *Module) insert(r *http.Request, e event) error {
	ctx := r.Context()
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO advertise_events
		(kind, clickid, adid, status, errcode, errmsg, extra, other, account_id, user_id, channel, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Kind, e.ClickID, e.AdID, e.Status, e.ErrCode, e.ErrMsg, e.Extra, e.Other,
		e.AccountID, e.UserID, e.Channel, m.now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM advertise_events WHERE id NOT IN (
		SELECT id FROM advertise_events WHERE kind = ? ORDER BY id DESC LIMIT ?) AND kind = ?`,
		e.Kind, maxRows, e.Kind); err != nil {
		return err
	}
	return tx.Commit()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func scalarText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v), true
	case float64:
		return strings.TrimSpace(jsonNumber(v)), true
	default:
		return "", false
	}
}

func scalarInt(value any) (int64, bool) {
	switch v := value.(type) {
	case string:
		return parseInt(v)
	case float64:
		return int64(v), true
	default:
		return 0, false
	}
}

func scalarOrEmpty(value any) string {
	if text, ok := scalarText(value); ok {
		return text
	}
	return ""
}

func parseInt(text string) (int64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}
	var value int64
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			if ch == '-' && value == 0 {
				continue
			}
			return 0, false
		}
		value = value*10 + int64(ch-'0')
	}
	if strings.HasPrefix(text, "-") {
		value = -value
	}
	return value, true
}

func parseID(text string) int64 {
	value, _ := parseInt(text)
	return value
}

func jsonNumber(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func clip(text string) string {
	if len(text) <= maxTextField {
		return text
	}
	return text[:maxTextField]
}
