package protocol

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBootstrapMagic = "JHHU02"
	DefaultSessionMagic   = "FZJH03"
)

// Config 是协议层配置。Key/IV 是客户端 native 层固定的启动密钥材料，
// 可由本地配置文件提供，环境变量覆盖。
type Config struct {
	Key []byte
	IV  []byte

	BootstrapMagic string
	SessionMagic   string

	// ClientKey/SessionKey/PrivateUUID 非空时直接使用，不再生成；
	// 用于复现官方 exchange_publickey 密钥表。
	ClientKey   []byte
	SessionKey  []byte
	PrivateUUID string

	BackendHost string
	SocketHost  string
	// UpdateHost 是 get_game_config.updateList 下发的更新 host；为空时用 BackendHost。
	UpdateHost string

	// 持久化路径；为空时只在内存中保存。
	SessionKeyFile string
	ClientKeyFile  string
	TokenFile      string
	UUIDFile       string
}

// Store 持有会话密钥、客户端密钥、token 与设备 ID。
type Store struct {
	cfg Config

	mu         sync.Mutex
	sessionKey []byte
	clientKey  []byte
	token      string
	privateID  string
}

// New 校验配置并加载/生成持久化密钥。
func New(cfg Config) (*Store, error) {
	if len(cfg.Key) != 32 {
		return nil, fmt.Errorf("protocol: bootstrap key must be 32 bytes, got %d", len(cfg.Key))
	}
	if len(cfg.IV) != 16 {
		return nil, fmt.Errorf("protocol: bootstrap IV must be 16 bytes, got %d", len(cfg.IV))
	}
	if len(cfg.ClientKey) != 0 && len(cfg.ClientKey) != 32 {
		return nil, fmt.Errorf("protocol: client key must be 32 bytes, got %d", len(cfg.ClientKey))
	}
	if len(cfg.SessionKey) != 0 && len(cfg.SessionKey) != 32 {
		return nil, fmt.Errorf("protocol: session key must be 32 bytes, got %d", len(cfg.SessionKey))
	}
	if cfg.PrivateUUID != "" && !validUUID(cfg.PrivateUUID) {
		return nil, fmt.Errorf("protocol: private uuid must be 32 characters")
	}
	if cfg.BootstrapMagic == "" {
		cfg.BootstrapMagic = DefaultBootstrapMagic
	}
	if cfg.SessionMagic == "" {
		cfg.SessionMagic = DefaultSessionMagic
	}
	if cfg.BackendHost == "" {
		cfg.BackendHost = "http://127.0.0.1:7901/"
	}
	if cfg.BackendHost != "" && !strings.HasSuffix(cfg.BackendHost, "/") {
		cfg.BackendHost += "/"
	}
	if cfg.SocketHost == "" {
		cfg.SocketHost = "127.0.0.1:7901"
	}

	var err error
	sessionKey := cfg.SessionKey
	if len(sessionKey) == 0 {
		sessionKey, err = loadOrCreate(cfg.SessionKeyFile, validKey, func() ([]byte, error) {
			return []byte(randomHex(16)), nil
		})
		if err != nil {
			return nil, fmt.Errorf("protocol: session key: %w", err)
		}
	}
	clientKey := cfg.ClientKey
	if len(clientKey) == 0 {
		clientKey, err = loadOrCreate(cfg.ClientKeyFile, validKey, func() ([]byte, error) {
			return []byte(randomHex(16)), nil
		})
		if err != nil {
			return nil, fmt.Errorf("protocol: client key: %w", err)
		}
	}
	token, err := loadOrCreateString(cfg.TokenFile, validToken, 32)
	if err != nil {
		return nil, fmt.Errorf("protocol: token: %w", err)
	}
	privateID := cfg.PrivateUUID
	if privateID == "" {
		privateUUID, loadErr := loadOrCreate(cfg.UUIDFile, func(b []byte) bool { return validUUID(string(b)) }, func() ([]byte, error) {
			return []byte(randomHex(16)), nil
		})
		if loadErr != nil {
			return nil, fmt.Errorf("protocol: private uuid: %w", loadErr)
		}
		privateID = string(privateUUID)
	}

	return &Store{
		cfg:        cfg,
		sessionKey: sessionKey,
		clientKey:  clientKey,
		token:      token,
		privateID:  privateID,
	}, nil
}

// SessionKey 返回当前 FZJH03 会话密钥。
func (s *Store) SessionKey() string { return string(s.sessionKey) }

// ClientKey 返回客户端本地密钥（FZJH02/FXXF03）。
func (s *Store) ClientKey() string { return string(s.clientKey) }

// Token 返回响应签名使用的 token。
func (s *Store) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

// RotateToken 生成并持久化新 token，供 get_token 使用。
func (s *Store) RotateToken() (string, error) {
	token := randomLetters(32)
	if s.cfg.TokenFile != "" {
		if err := writeSecret(s.cfg.TokenFile, []byte(token)); err != nil {
			return "", err
		}
	}
	s.mu.Lock()
	s.token = token
	s.mu.Unlock()
	return token, nil
}

// PrivateUUID 返回签发给客户端的本地设备 ID。
func (s *Store) PrivateUUID() string { return s.privateID }

// BackendHost 返回引导配置下发的本机后端地址（带尾斜杠）。
func (s *Store) BackendHost() string { return s.cfg.BackendHost }

// BootstrapJSON 用 JHHU02 加密引导/更新通道响应。
func (s *Store) BootstrapJSON(v any) ([]byte, error) {
	return s.encryptJSON(v, s.cfg.BootstrapMagic, s.cfg.Key)
}

// BusinessJSON 用 FZJH03 加密业务响应。
func (s *Store) BusinessJSON(v any) ([]byte, error) {
	return s.encryptJSON(v, s.cfg.SessionMagic, s.sessionKey)
}

// BusinessBytes 用 FZJH03 加密一段原始 JSON（存档下载需要二次加密）。
func (s *Store) BusinessBytes(plain []byte) ([]byte, error) {
	return EncryptContainer(plain, s.cfg.SessionMagic, s.sessionKey, s.cfg.IV)
}

// DecryptBusiness 解开客户端 FZJH03 请求体。
func (s *Store) DecryptBusiness(raw []byte) ([]byte, error) {
	return DecryptContainer(raw, s.cfg.SessionMagic, s.sessionKey, s.cfg.IV)
}

// DecryptBootstrap 解开客户端 JHHU02 请求体。
func (s *Store) DecryptBootstrap(raw []byte) ([]byte, error) {
	return DecryptContainer(raw, s.cfg.BootstrapMagic, s.cfg.Key, s.cfg.IV)
}

// BootstrapConfig 构造官方 get_game_config 的三层嵌套应答，返回 JHHU02 容器。
func (s *Store) BootstrapConfig() ([]byte, error) {
	host := s.cfg.BackendHost
	if host != "" && !strings.HasSuffix(host, "/") {
		host += "/"
	}
	updateHost := s.cfg.UpdateHost
	if updateHost == "" {
		updateHost = host
	}
	if updateHost != "" && !strings.HasSuffix(updateHost, "/") {
		updateHost += "/"
	}
	inner := map[string]any{
		"_common": map[string]any{
			"TEXT_BXYGX": "不需要更新", "TEXT_JCGX": "检测更新",
			"TEXT_JYSB": "解压失败", "TEXT_JYWC": "解压完成",
			"TEXT_KSJY": "开始解压更新文件", "TEXT_WZCW": "更新失败",
			"TEXT_XZSB": "更新失败", "TEXT_XZWC": "下载完成", "TEXT_ZRYX": "载入游戏",
			"api": map[string]any{
				"getPayStatusApi":    host + "v1/queryOrder",
				"payBaseApi":         host + "v1/createOrder",
				"payDataCallBackApi": "",
				"postCheatSoftware":  host + "api/v5/count_multi_record",
			},
			"notice":     map[string]any{"msg": "", "type": 1},
			"serverList": []map[string]string{{"host": host}, {"host": host}},
			"socketList": []map[string]string{{"host": s.cfg.SocketHost}},
			"updateList": []map[string]string{{"host": updateHost}},
		},
	}
	innerJSON, err := MarshalJSON(inner)
	if err != nil {
		return nil, fmt.Errorf("protocol: encoding game config: %w", err)
	}
	return s.BootstrapJSON(map[string]any{"errcode": 0, "data": string(innerJSON)})
}

// ExchangePublicKey 构造 exchange_publickey 的密钥表。
func (s *Store) ExchangePublicKey() ([]byte, error) {
	table := []map[string]any{
		{"k": s.ClientKey(), "h": "FZJH02"},
		{"k": s.SessionKey(), "h": s.cfg.SessionMagic, "i": string(s.cfg.IV)},
		{"k": s.ClientKey(), "h": "FXXF03"},
	}
	inline, err := MarshalJSON(table)
	if err != nil {
		return nil, fmt.Errorf("protocol: encoding key table: %w", err)
	}
	return s.BootstrapJSON(map[string]any{"errcode": 0, "data": string(inline)})
}

// MarshalJSON 输出与官方 PHP json_encode 一致的 UTF-8 JSON：不把 < > & 转成
// \uXXXX。客户端 JSON4Lua 通过 loadstring 解析字符串，遇到 Go 默认 HTML 转义
// 会解码失败并返回 nil。
func MarshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func (s *Store) encryptJSON(v any, magic string, key []byte) ([]byte, error) {
	plain, err := MarshalJSON(v)
	if err != nil {
		return nil, fmt.Errorf("protocol: encoding payload: %w", err)
	}
	return EncryptContainer(plain, magic, key, s.cfg.IV)
}

func loadOrCreate(path string, valid func([]byte) bool, generate func() ([]byte, error)) ([]byte, error) {
	if path == "" {
		return generate()
	}
	if data, err := os.ReadFile(path); err == nil && valid(data) {
		return data, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	value, err := generate()
	if err != nil {
		return nil, err
	}
	if err := writeSecret(path, value); err != nil {
		return nil, err
	}
	return value, nil
}

func loadOrCreateString(path string, valid func(string) bool, n int) (string, error) {
	data, err := loadOrCreate(path, func(b []byte) bool { return valid(string(b)) }, func() ([]byte, error) {
		return []byte(randomLetters(n)), nil
	})
	return string(data), err
}

func writeSecret(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("creating secret directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := renameWithRetry(tmpName, path); err != nil {
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}

// renameWithRetry retries os.Rename on Windows when a concurrent reader holds
// the destination briefly (PermissionError / sharing violation).
func renameWithRetry(from, to string) error {
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		err = os.Rename(from, to)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || !isTransientRenameError(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
	return err
}

func isTransientRenameError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "being used by another process") ||
		strings.Contains(text, "access is denied") ||
		strings.Contains(text, "permission denied") ||
		strings.Contains(text, "sharing violation")
}

func syncDir(dir string) {
	handle, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = handle.Sync()
	_ = handle.Close()
}

func validKey(b []byte) bool {
	if len(b) != 32 {
		return false
	}
	for _, c := range b {
		if !isASCIIHex(c) {
			return false
		}
	}
	return true
}

func validToken(s string) bool { return len(s) == 32 }
func validUUID(s string) bool  { return len(s) == 32 }

func isASCIIHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func randomLetters(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	buf := make([]byte, n)
	random := make([]byte, n)
	if _, err := rand.Read(random); err != nil {
		panic("protocol: crypto/rand unavailable: " + err.Error())
	}
	for i := range buf {
		buf[i] = alphabet[int(random[i])%len(alphabet)]
	}
	return string(buf)
}

// HexKey 解析 32 字节 AES key 的十六进制环境变量。
func HexKey(s string) ([]byte, error) {
	b, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("protocol: invalid hex: %w", err)
	}
	return b, nil
}
