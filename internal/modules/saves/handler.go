package saves

import (
	"bytes"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 实现官方客户端的存档上传/下载契约。
type Module struct {
	store *Store
	proto *protocol.Store
	log   *slog.Logger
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
	accountID := accountID(r)
	userID := userID(r)

	body, err := readBody(w, r, 64<<20)
	if err != nil {
		m.log.Warn("save upload body too large", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "请求体过大"})
		return
	}

	plain, err := m.proto.DecryptBusiness(body)
	if err != nil {
		// 官方客户端上传一定加密；解不开时不覆盖活档，但仍回 primeryKey 让客户端继续。
		key, keyErr := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
		if keyErr != nil {
			m.log.Error("rotating primery key", "err", keyErr)
		}
		m.log.Debug("save upload body not decryptable", "err", err)
		m.writeEncrypted(w, r, uploadOK(key))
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

	doc, err := decodeRoleDocument(plain)
	if err != nil {
		m.quarantine(r, accountID, userID, "invalid role document: "+err.Error(), plain)
		key, keyErr := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
		if keyErr != nil {
			m.log.Error("rotating primery key", "err", keyErr)
		}
		m.writeEncrypted(w, r, uploadOK(key))
		return
	}

	if docUserID := doc.userID(); docUserID > 0 && userID > 0 && docUserID != userID {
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
	if userID > 0 {
		if err := doc.setUserID(userID); err != nil {
			m.log.Error("normalizing role userid", "err", err)
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误"})
			return
		}
	}

	if err := m.store.putRoleSave(r.Context(), RoleSave{
		AccountID: accountID, UserID: userID, Document: plain,
	}, doc); err != nil {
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
	accountID := accountID(r)
	userID := userID(r)

	save, err := m.store.GetRoleSave(r.Context(), accountID, userID)
	if err != nil {
		if errors.Is(err, ErrNoSave) {
			m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "获取存档失败", "rand_t": now()})
			return
		}
		m.log.Error("reading role save", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "获取存档失败", "rand_t": now()})
		return
	}

	doc, err := decodeRoleDocument(save.Document)
	if err != nil {
		m.log.Error("stored role save is invalid", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "获取存档失败", "rand_t": now()})
		return
	}
	key, err := m.store.RotatePrimeryKey(r.Context(), accountID, userID)
	if err != nil {
		m.log.Error("rotating primery key", "err", err)
		m.writeEncrypted(w, r, map[string]any{"errcode": 1, "errmsg": "服务器内部错误", "rand_t": now()})
		return
	}
	withKey, err := doc.withPrimeryKey(key, save.UserID)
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

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r.Body); err != nil {
		return nil, fmt.Errorf("saves: reading body: %w", err)
	}
	return buf.Bytes(), nil
}
