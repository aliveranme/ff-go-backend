package saves

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/auth"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// YuanbaoProjector 是钱包账本向角色档投影元宝余额的只读接口。
// 元宝真源是 wallet.Ledger；客户端存档里的 yuanbao 只是界面投影。
type YuanbaoProjector interface {
	YuanbaoBalance(ctx context.Context, accountID string, userID int64) (int64, error)
}

// Module 实现官方客户端的存档上传/下载契约。
type Module struct {
	store      *Store
	proto      *protocol.Store
	log        *slog.Logger
	roleLocker func(accountID string, userID int64) func()
	yuanbao    YuanbaoProjector
}

// SetYuanbaoProjector 注入元宝钱包投影（组合根传 economy.Service）。
// 未注入时仅用于不接钱包的独立测试。
func (m *Module) SetYuanbaoProjector(projector YuanbaoProjector) {
	m.yuanbao = projector
}

// SetRoleLocker 注入与业务写路径共用的角色锁（roledata.Service.Lock）。
// 未注入时不加锁（仅用于不接 roledata 的独立测试）。
func (m *Module) SetRoleLocker(lock func(accountID string, userID int64) func()) {
	m.roleLocker = lock
}

// New 构造存档模块。proto 为空时只执行迁移，不注册 HTTP 路由。
func New(db *sql.DB, proto *protocol.Store, log *slog.Logger) *Module {
	return &Module{store: NewStore(db), proto: proto, log: log}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "saves" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("saves: embedded migrations missing: " + err.Error())
	}
	return sub
}

// OfficialPatterns 返回本模块已实现的官方路由，供 officialapi.InstallAll 跳过 fallback。
func (m *Module) OfficialPatterns() []string {
	var out []string
	for _, kind := range []string{"3", "4", "5"} {
		base := "/api/v5/upload_user_file_" + kind
		out = append(out, "POST "+base, "POST "+base+"/{flag}", "POST "+base+"/{flag}/{cheat}")
	}
	return append(out, "GET /api/v5/download_user_file_2")
}

func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	for _, kind := range []string{"3", "4", "5"} {
		base := "/api/v5/upload_user_file_" + kind
		mux.HandleFunc("POST "+base, m.handleUpload)
		mux.HandleFunc("POST "+base+"/{rest...}", m.handleUpload)
	}
	mux.HandleFunc("GET /api/v5/download_user_file_2", m.handleDownload)
}

// Store 返回存档仓储，供后续 GM/备份模块复用。
func (m *Module) Store() *Store { return m.store }

func (m *Module) handleUpload(w http.ResponseWriter, r *http.Request) {
	accountID, userID := requestIdentity(r)
	if accountID == "" {
		accountID = "local"
	}

	body, err := readBody(w, r, 64<<20)
	if err != nil {
		m.log.Warn("save upload body too large", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "请求体过大"})
		return
	}

	plain, err := m.proto.DecryptBusiness(body)
	if err != nil {
		// 官方客户端上传一定加密；解不开时拒绝并留证，不覆盖活档也不假装成功。
		m.quarantine(r, accountID, userID, "save upload body not decryptable: "+err.Error(), body)
		m.log.Warn("save upload body not decryptable", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "存档解密失败"})
		return
	}

	if strings.Contains(r.URL.Path, "upload_user_file_4") {
		m.quarantine(r, accountID, userID, "upload_user_file_4: 损坏/无用存档通道", plain)
		key, err := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
		if err != nil {
			m.log.Error("rotating primery key", "err", err)
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
			return
		}
		m.writeEncrypted(w, r, uploadOK(key))
		return
	}
	if strings.Contains(r.URL.Path, "upload_user_file_5") {
		m.quarantine(r, accountID, userID, "upload_user_file_5: 载入异常反馈通道", plain)
		key, err := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
		if err != nil {
			m.log.Error("rotating primery key", "err", err)
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
			return
		}
		m.writeEncrypted(w, r, uploadOK(key))
		return
	}

	if cheat, ok := uploadCheat(r); ok && cheat != "3" {
		// 官方只接受 cheat=3 的正常上传；其它值记录作弊后回 errcode=0。
		m.quarantine(r, accountID, userID, "upload_user_file_3 cheat="+cheat, plain)
		key, keyErr := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
		if keyErr != nil {
			m.log.Error("rotating primery key", "err", keyErr)
		}
		m.writeEncrypted(w, r, uploadOK(key))
		return
	}

	if flag := uploadFlag(r); flag == "chongzhi" {
		if userID <= 0 {
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "缺少角色标识"})
			return
		}
		unclaimed, mailErr := m.store.HasUnclaimedMail(r.Context(), accountID, userID)
		if mailErr != nil {
			m.log.Error("checking unclaimed mailbox", "err", mailErr)
			m.writeEncrypted(w, r, map[string]any{"errcode": 8, "errmsg": "服务器异常，请重试"})
			return
		}
		if unclaimed {
			m.writeEncrypted(w, r, map[string]any{
				"errcode": 7,
				"errmsg":  "当前角色还有附件未领取，请领完之后再来重置",
				"rand_t":  now(),
			})
			return
		}
	}

	normalized, fixed, err := normalizeRoleDocument(plain, time.Now())
	if err != nil {
		// 坏 JSON / 非角色文档显式报错，不再静默回 errcode=0 让客户端停在旧档。
		m.quarantine(r, accountID, userID, "invalid role document: "+err.Error(), plain)
		if fixed > 0 {
			m.log.Debug("save upload normalization fixed values", "count", fixed)
		}
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "存档数据异常"})
		return
	}
	if fixed > 0 {
		m.log.Debug("save upload normalized values", "count", fixed)
	}

	doc, err := decodeRoleDocument(normalized)
	if err != nil {
		m.quarantine(r, accountID, userID, "invalid role document: "+err.Error(), plain)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "存档数据异常"})
		return
	}

	// 导入待恢复检查必须先于身份校验：导入后客户端本地仍是旧角色，第一次
	// 上传 userid 必然与导入角色不同；先判 pending 才能让客户端转入重新下载。
	importReceipt := ""
	if accountID != "" {
		pending, hasPending, pendingErr := m.store.ImportPending(r.Context(), accountID)
		if pendingErr != nil {
			m.log.Warn("reading import pending marker", "err", pendingErr)
		} else if hasPending {
			uploadedReceipt := doc.stringField("m_fzImportReceipt")
			if uploadedReceipt == "" || uploadedReceipt != pending.Receipt {
				m.quarantine(r, accountID, userID, "import pending: stale local save upload blocked", normalized)
				key, keyErr := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
				if keyErr != nil {
					m.log.Error("rotating primery key", "err", keyErr)
				}
				m.writeEncrypted(w, r, map[string]any{
					"errcode": 409,
					"errmsg":  "导入存档待恢复，请重新下载",
					"data": map[string]any{
						"importPending": true,
						"saveStored":    false,
						"primeryKey":    key,
					},
					"rand_t": now(),
				})
				return
			}
			importReceipt = pending.Receipt
		}
	}

	if userID <= 0 {
		m.writeEncrypted(w, r, map[string]any{"errcode": 409, "errmsg": "缺少角色身份，未保存存档", "rand_t": now()})
		return
	}
	access, err := m.store.CheckAccess(r.Context(), accountID, userID)
	if err != nil {
		m.log.Error("checking upload access", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
		return
	}
	if access.Blacklisted {
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "blacklist", "rand_t": now()})
		return
	}
	if access.HasAccountsTable && !access.AccountExists {
		m.writeEncrypted(w, r, map[string]any{"errcode": 409, "errmsg": "账号不存在，未保存存档", "rand_t": now()})
		return
	}
	if access.HasRolesTable && access.RoleFound && access.RoleOwner != accountID {
		m.writeEncrypted(w, r, map[string]any{"errcode": 409, "errmsg": "存档属于其他角色，未覆盖当前角色", "rand_t": now()})
		return
	}
	if access.HasAccountsTable && access.ActiveUserID > 0 && access.ActiveUserID != userID && !access.ExistingRole {
		m.writeEncrypted(w, r, map[string]any{"errcode": 409, "errmsg": "存档属于其他角色，未覆盖当前角色", "rand_t": now()})
		return
	}

	if docUserID := doc.userID(); docUserID > 0 && docUserID != userID {
		key, keyErr := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
		if keyErr != nil {
			m.log.Error("rotating primery key", "err", keyErr)
		}
		m.writeEncrypted(w, r, map[string]any{
			"errcode": 409, "errmsg": "存档属于其他角色，未覆盖当前角色",
			"data": map[string]any{"primeryKey": key}, "rand_t": now(),
		})
		return
	}
	if err := doc.setUserID(userID); err != nil {
		m.log.Error("normalizing role userid", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
		return
	}

	// 与 roledata.Update / InTransaction 共用角色写锁：客户端上传旧档的
	// 合并必须串行于业务写，避免覆盖刚扣的货币/道具/服务端状态。
	if m.roleLocker != nil {
		unlock := m.roleLocker(accountID, userID)
		defer unlock()
	}
	// 元宝只以 wallet.Ledger 为准：上传的客户端旧值不能覆盖服务端投影，
	// 统一按钱包余额回写角色档字段（G0-112）。
	if m.yuanbao != nil {
		balance, balErr := m.yuanbao.YuanbaoBalance(r.Context(), accountID, userID)
		if balErr != nil {
			m.log.Error("reading yuanbao wallet for save upload", "err", balErr)
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
			return
		}
		doc.setInt("yuanbao", balance)
	}
	document, err := doc.encode()
	if err != nil {
		m.log.Error("encoding normalized role document", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
		return
	}
	if err := m.store.putRoleSave(r.Context(), RoleSave{
		AccountID: accountID, UserID: userID, Document: document,
	}, doc, importReceipt); err != nil {
		m.log.Error("writing role save", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "保存存档失败"})
		return
	}

	key, err := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
	if err != nil {
		m.log.Error("rotating primery key", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
		return
	}
	m.writeEncrypted(w, r, uploadOK(key))
}

func (m *Module) handleDownload(w http.ResponseWriter, r *http.Request) {
	accountID, userID := requestIdentity(r)
	if accountID == "" {
		accountID = "local"
	}

	save, err := m.store.DownloadRoleSave(r.Context(), accountID, userID)
	if err != nil {
		switch {
		case errors.Is(err, ErrNoSave):
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "获取存档失败", "rand_t": now()})
		case errors.Is(err, ErrCorruptSave):
			// 不使用 errcode=1：客户端会把任何非 0/2 当作「无存档」进入建号。
			m.log.Error("stored role save is corrupt", "account", accountID, "userid", userID, "err", err)
			m.writeEncrypted(w, r, map[string]any{"errcode": 2, "errmsg": "存档数据异常，请暂勿重置并联系管理员", "rand_t": now()})
		default:
			m.log.Error("reading role save", "err", err)
			m.writeEncrypted(w, r, map[string]any{"errcode": 2, "errmsg": "获取存档失败，请重试", "rand_t": now()})
		}
		return
	}

	normalized, _, err := normalizeRoleDocument(save.Document, time.Now())
	if err != nil {
		// 活档 JSON 无法解析：再尝试 lastgood，仍不行返回 errcode=2 防止建号覆盖。
		if recovered, recErr := m.store.DownloadRoleSave(r.Context(), accountID, save.UserID); recErr == nil {
			if fixed, _, fixErr := normalizeRoleDocument(recovered.Document, time.Now()); fixErr == nil {
				save = recovered
				normalized = fixed
				err = nil
			}
		}
	}
	if err != nil {
		m.log.Error("stored role save is invalid", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 2, "errmsg": "存档数据异常，请暂勿重置并联系管理员", "rand_t": now()})
		return
	}
	doc, err := decodeRoleDocument(normalized)
	if err != nil {
		m.log.Error("stored role save is invalid", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 2, "errmsg": "存档数据异常，请暂勿重置并联系管理员", "rand_t": now()})
		return
	}
	receipt := ""
	if pending, ok, pendingErr := m.store.ImportPending(r.Context(), accountID); pendingErr == nil && ok {
		receipt = pending.Receipt
	} else if pendingErr != nil {
		m.log.Warn("reading import pending marker", "err", pendingErr)
	}
	key, err := m.store.RotatePrimeryKey(r.Context(), accountID, save.UserID)
	if err != nil {
		m.log.Error("rotating primery key", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误", "rand_t": now()})
		return
	}
	// 主下发路径补 project_wallet：客户端界面显示的元宝与扣费钱包同源。
	if m.yuanbao != nil && save.UserID > 0 {
		if balance, balErr := m.yuanbao.YuanbaoBalance(r.Context(), accountID, save.UserID); balErr == nil {
			doc.setInt("yuanbao", balance)
		} else {
			m.log.Warn("reading yuanbao wallet for save download", "err", balErr)
		}
	}
	withKey, err := doc.withImportReceipt(key, save.UserID, receipt)
	if err != nil {
		m.log.Error("injecting primery key", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "获取存档失败", "rand_t": now()})
		return
	}
	inner, err := m.proto.BusinessBytes(withKey)
	if err != nil {
		m.log.Error("encrypting save payload", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误", "rand_t": now()})
		return
	}
	m.writeEncrypted(w, r, map[string]any{"errcode": 0, "data": string(inner), "rand_t": now()})
}

func (m *Module) quarantine(r *http.Request, accountID string, userID int64, reason string, body []byte) {
	if err := m.store.Quarantine(r.Context(), accountID, userID, reason, body); err != nil {
		m.log.Error("quarantining save", "err", err)
	}
}

func (m *Module) writeEncrypted(w http.ResponseWriter, r *http.Request, payload any) {
	body, err := m.proto.BusinessJSON(payload)
	if err != nil {
		m.log.Error("encoding encrypted response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	for name, value := range m.proto.Headers(r.URL.Path, body) {
		w.Header().Set(name, value)
	}
	w.Header().Set("Content-Type", "application/json;charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(body); err != nil {
		m.log.Debug("writing encrypted response", "err", err)
	}
}

func uploadOK(key string) map[string]any {
	return map[string]any{
		"errcode": 0,
		"data":    map[string]any{"primeryKey": key},
		"rand_t":  now(),
	}
}

func requestIdentity(r *http.Request) (string, int64) {
	if id, ok := auth.FromContext(r.Context()); ok {
		accountID := strings.TrimSpace(id.AccountID)
		userID := id.UserID
		if accountID != "" || userID > 0 {
			return accountID, userID
		}
	}
	return accountID(r), userID(r)
}

func accountID(r *http.Request) string {
	id := strings.TrimSpace(r.Header.Get("uuid"))
	if id == "" {
		return "local"
	}
	return id
}

func userID(r *http.Request) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("userid")), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func uploadCheat(r *http.Request) (string, bool) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v5/upload_user_file_3")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 2 {
		return "", false
	}
	return parts[len(parts)-1], true
}

func uploadFlag(r *http.Request) string {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v5/upload_user_file_3")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2]
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r.Body); err != nil {
		return nil, fmt.Errorf("saves: reading body: %w", err)
	}
	return buf.Bytes(), nil
}
