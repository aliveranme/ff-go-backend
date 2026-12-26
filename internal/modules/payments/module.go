package payments

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// 官方支付/回执路由。支付通道本身不在本仓库, 缺少外部验单服务时一律
// 返回失败, 不伪造发货; 仅显式配置 FF_PAY_TEST_KEY 时接受测试回执并记录。
const (
	pathApplePay       = "POST /api/service_ios/apple_pay"
	pathUpdateOrder    = "POST /api/service_ios/update_order_state"
	pathUpdateOrderAlt = "POST /api/service/update_order_state"
	pathUploadReceipt  = "POST /api/service_ios/upload_receipt"
	pathUploadPayLog   = "POST /api/service_ios/upload_pay_log"
	pathWarningReceipt = "POST /api/v5/test_warning_receipt"
	pathIOSOrderID     = "POST /api/service_ios/get_order_id"
	// 官方 fzjh.pay 独立支付服务的两个入口。本仓库不接真实支付通道,
	// 这里显式返回官方失败信封 (不再 404)。
	pathV1CreateOrder = "POST /v1/createOrder"
	pathV1QueryOrder  = "POST /v1/queryOrder"

	maxBody = 1 << 20
	maxRows = 5000
)

// Module 处理苹果回执/订单状态/支付日志与测试回执。
type Module struct {
	db         *sql.DB
	log        *slog.Logger
	production bool
	testKey    string
	now        func() time.Time
	notices    NoticeQueue
}

// Option 调整支付模块行为。
type Option func(*Module)

// WithProduction 设置生产环境判定; 测试回执路由在生产环境只对
// uuid 含 fzjhtest 的账号开放。
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// WithTestKey 覆盖测试回执密钥 (默认为 FF_PAY_TEST_KEY)。
func WithTestKey(key string) Option {
	return func(m *Module) { m.testKey = strings.TrimSpace(key) }
}

// WithNoticeQueue connects the message callbacks to the local mailbox notice queue.
func WithNoticeQueue(queue NoticeQueue) Option {
	return func(m *Module) { m.notices = queue }
}

// New 构造支付模块。
func New(db *sql.DB, log *slog.Logger, opts ...Option) *Module {
	if log == nil {
		log = slog.Default()
	}
	m := &Module{db: db, log: log, testKey: strings.TrimSpace(os.Getenv("FF_PAY_TEST_KEY")), now: time.Now}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "payments" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("payments: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Register 实现 module.Module。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc(pathApplePay, m.handleApplePay)
	mux.HandleFunc(pathUpdateOrder, m.handleUpdateOrder)
	mux.HandleFunc(pathUpdateOrderAlt, m.handleUpdateOrder)
	mux.HandleFunc(pathUploadReceipt, m.handleUploadReceipt)
	mux.HandleFunc(pathUploadPayLog, m.handleUploadPayLog)
	mux.HandleFunc(pathWarningReceipt, m.handleWarningReceipt)
	mux.HandleFunc(pathIOSOrderID, m.handleIOSOrderID)
	mux.HandleFunc(pathCheckApplePay, m.handleCheckApplePay)
	mux.HandleFunc(pathCheckNotFinished, m.handleCheckNotFinished)
	mux.HandleFunc(pathChongzhi, m.handleChongzhi)
	mux.HandleFunc(pathMessage, m.handleMessage)
	mux.HandleFunc(pathUpdateVersion, m.handleUpdateGameVersion)
	mux.HandleFunc(pathUpdateVersionAny, m.handleUpdateGameVersion)
	mux.HandleFunc(pathWxOrderInfo, m.handleWxOrderInfo)
	mux.HandleFunc(pathWxNotify, m.handleWxNotify)
	mux.HandleFunc(pathZfbOrder, m.handleZfbOrderInfo)
	mux.HandleFunc(pathZfbNotify, m.handleZfbNotify)
	mux.HandleFunc(pathV1CreateOrder, m.handleV1CreateOrder)
	mux.HandleFunc(pathV1QueryOrder, m.handleV1QueryOrder)
}

// handleV1CreateOrder 对应 fzjh.pay OrderController::createOrder。
// 没有外部验单/支付通道时回官方失败信封, 不伪造订单。
func (m *Module) handleV1CreateOrder(w http.ResponseWriter, r *http.Request) {
	if _, err := decodeBody(r); err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "支付服务未配置"})
}

// handleV1QueryOrder 对应 fzjh.pay OrderController::queryOrder。
// 本服没有支付订单表, 统一回官方「订单不存在」。
func (m *Module) handleV1QueryOrder(w http.ResponseWriter, r *http.Request) {
	if _, err := decodeBody(r); err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "订单不存在"})
}

// OfficialPatterns 实现 module.Module。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathApplePay, pathUpdateOrder, pathUpdateOrderAlt,
		pathUploadReceipt, pathUploadPayLog, pathWarningReceipt, pathIOSOrderID,
		pathCheckApplePay, pathCheckNotFinished, pathChongzhi, pathMessage,
		pathUpdateVersion, pathUpdateVersionAny,
		pathWxOrderInfo, pathWxNotify, pathZfbOrder, pathZfbNotify,
	}
}

func (m *Module) handleApplePay(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	transactionID := text(body["transaction_id"])
	receipt := text(body["receipt_data"])
	orderID := text(body["order_id"])
	if transactionID == "" || receipt == "" || orderID == "" {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	if m.testKey == "" {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "支付服务未配置"})
		return
	}
	if text(body["test_key"]) != m.testKey {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "签名校验失败"})
		return
	}
	if err := m.record(r, "apple_pay", orderID, body); err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "订单记录失败"})
		return
	}
	// 测试密钥只确认回执形状并记录; 真实发货需要外部验单服务, 这里不发钱。
	writeJSON(w, map[string]any{"errcode": 0, "errmsg": "OK"})
}

func (m *Module) handleUpdateOrder(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	orderID := text(body["order_id"])
	kind := "update_order_state"
	if text(body["cancel_flag"]) == "1" {
		kind = "cancel_order"
	}
	_ = m.record(r, kind, orderID, body)
	// 官方在未配置订单表时也回 errcode 0 (fast fail)。
	writeJSON(w, map[string]any{"errcode": 0})
}

func (m *Module) handleUploadReceipt(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	orderID := text(body["order_id"])
	if err := m.record(r, "upload_receipt", orderID, body); err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "记录失败"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 0})
}

func (m *Module) handleUploadPayLog(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	if err := m.record(r, "upload_pay_log", text(body["order_id"]), body); err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "记录失败"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 0})
}

func (m *Module) handleWarningReceipt(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	if _, err := decodeBody(r); err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 0})
}

// RecordShortCircuit persists a completed local payment. orderID is unique per
// tenant for short-circuit rows, so a retried request does not duplicate audit
// entries.
func (m *Module) RecordShortCircuit(ctx context.Context, accountID string, userID int64, orderID, productKey string, receipt map[string]any) error {
	if strings.TrimSpace(orderID) == "" {
		return errors.New("payments: short-circuit order id is empty")
	}
	payload := map[string]any{"product_key": productKey, "receipt": receipt}
	return m.recordEvent(ctx, "short_circuit", orderID, accountID, userID, "local", payload, true)
}

func (m *Module) record(r *http.Request, kind, orderID string, payload map[string]any) error {
	return m.recordEvent(r.Context(), kind, orderID, r.Header.Get("uuid"),
		parseID(r.Header.Get("userid")), r.Header.Get("channel"), payload, false)
}

func (m *Module) recordEvent(ctx context.Context, kind, orderID, accountID string, userID int64, channel string, payload map[string]any, dedupe bool) error {
	encoded, _ := json.Marshal(payload)
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := `INSERT INTO payment_events
		(kind, order_id, account_id, user_id, channel, payload, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`
	if dedupe {
		query = `INSERT INTO payment_events
			(kind, order_id, account_id, user_id, channel, payload, created_at)
			SELECT ?, ?, ?, ?, ?, ?, ?
			WHERE NOT EXISTS (SELECT 1 FROM payment_events
				WHERE kind = ? AND account_id = ? AND order_id = ?)`
	}
	args := []any{kind, clip(orderID), clip(accountID), userID, clip(channel),
		clip(string(encoded)), m.now().UTC().Format(time.RFC3339)}
	if dedupe {
		args = append(args, kind, clip(accountID), clip(orderID))
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM payment_events WHERE id NOT IN (
		SELECT id FROM payment_events WHERE kind = ? ORDER BY id DESC LIMIT ?) AND kind = ?`,
		kind, maxRows, kind); err != nil {
		return err
	}
	return tx.Commit()
}

func decodeBody(r *http.Request) (map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxBody {
		return nil, io.ErrUnexpectedEOF
	}
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}

func text(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

func parseID(value string) int64 {
	var out int64
	for _, ch := range strings.TrimSpace(value) {
		if ch < '0' || ch > '9' {
			return 0
		}
		out = out*10 + int64(ch-'0')
	}
	return out
}

func clip(value string) string {
	const max = 512
	if len(value) <= max {
		return value
	}
	return value[:max]
}
