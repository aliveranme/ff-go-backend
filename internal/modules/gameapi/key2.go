package gameapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Key2 的握手协议: 客户端在 get_publickey_2 里带一段临时串, 服务端用
// 末两位与临时串的数字前缀异或得到 tempKey, 再用它异或整个 JSON 负载。
// 本实现按该格式生成会话/客户端密钥并回复, 让本地客户端完成握手。
//
// verify_publickey_2 的官方实现会用 sxxkey/cxxkey 分别加密 target 再与
// 客户端 scheck/ccheck 对比。本服没有保存可逆的玩家侧密钥上下文, 因此只
// 在握手存在时返回官方成功标记 {ret:done}; 这是本地单机兼容的简化, 不能
// 当作真实密码学校验使用。

func (m *Module) handleGetPublicKey2(w http.ResponseWriter, r *http.Request) {
	uuid := strings.TrimSpace(r.Header.Get("uuid"))
	if len(uuid) != 32 {
		writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "uuid is invalid"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeRawJSON(w, map[string]any{"errcode": 2, "errmsg": "invalid data"})
		return
	}
	var body struct {
		Data string `json:"data"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &body) != nil || body.Data == "" {
		writeRawJSON(w, map[string]any{"errcode": 2, "errmsg": "invalid data"})
		return
	}
	if len(body.Data) < 3 {
		writeRawJSON(w, map[string]any{"errcode": 2, "errmsg": "invalid key"})
		return
	}
	last := body.Data[len(body.Data)-2:]
	prefix := body.Data[:len(body.Data)-2]
	tempKey := decimalValue(last) ^ decimalValue(prefix)
	if tempKey <= 0 {
		writeRawJSON(w, map[string]any{"errcode": 2, "errmsg": "invalid key"})
		return
	}
	now := time.Now()
	hs := &handshake{
		clientData: body.Data,
		target:     randomLetters(16),
		sessionKey: randomHexKey(),
		clientKey:  randomHexKey(),
		tempKey:    int(tempKey),
		expiresAt:  now.Add(handshakeTTL),
	}
	m.mu.Lock()
	m.pruneHandshakesLocked(now)
	m.handshakes[uuid] = hs
	m.mu.Unlock()

	payload, _ := json.Marshal(map[string]any{
		"sxxkey": hs.sessionKey,
		"cxxkey": hs.clientKey,
		"target": hs.target,
	})
	encrypted := xorBytes(payload, byte(tempKey))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(hex.EncodeToString(encrypted)))
}

func (m *Module) handleVerifyPublicKey(w http.ResponseWriter, r *http.Request) {
	uuid := strings.TrimSpace(r.Header.Get("uuid"))
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if len(uuid) != 32 || len(strings.TrimSpace(string(raw))) == 0 {
		writeRawJSON(w, map[string]any{"ret": "invalid request"})
		return
	}
	now := time.Now()
	m.mu.Lock()
	m.pruneHandshakesLocked(now)
	expiry, ok := m.exchanged[uuid]
	m.mu.Unlock()
	ok = ok && now.Before(expiry)
	if !ok {
		writeRawJSON(w, map[string]any{"ret": "invalid request"})
		return
	}
	writeRawJSON(w, map[string]any{"ret": "done"})
}

func (m *Module) handleVerifyPublicKey2(w http.ResponseWriter, r *http.Request) {
	uuid := strings.TrimSpace(r.Header.Get("uuid"))
	if len(uuid) != 32 {
		writeRawJSON(w, map[string]any{"ret": "uuid is invalid"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if len(strings.TrimSpace(string(raw))) == 0 {
		writeRawJSON(w, map[string]any{"ret": "invalid data"})
		return
	}
	now := time.Now()
	m.mu.Lock()
	m.pruneHandshakesLocked(now)
	hs, ok := m.handshakes[uuid]
	m.mu.Unlock()
	ok = ok && now.Before(hs.expiresAt)
	if !ok {
		writeRawJSON(w, map[string]any{"ret": "invalid request"})
		return
	}
	writeRawJSON(w, map[string]any{"ret": "done"})
}

func xorBytes(data []byte, key byte) []byte {
	out := make([]byte, len(data))
	for i := range data {
		out[i] = data[i] ^ key
	}
	return out
}

// decimalValue 复现 PHP intval 的前缀解析: 读到第一个非数字为止。
func decimalValue(text string) int64 {
	var out int64
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			break
		}
		out = out*10 + int64(ch-'0')
		if out > 1<<30 {
			break
		}
	}
	return out
}

func randomHexKey() string {
	var out strings.Builder
	for i := 0; i < 4; i++ {
		var raw [4]byte
		if _, err := rand.Read(raw[:]); err != nil {
			continue
		}
		value := uint32(0x11111111) + uint32(raw[0])<<16 + uint32(raw[1])<<8 + uint32(raw[2])
		value &= 0x1fffffff
		if value < 0x11111111 {
			value += 0x11111111
		}
		out.WriteString(hex.EncodeToString([]byte{byte(value >> 24), byte(value >> 16), byte(value >> 8), byte(value)}))
	}
	return out.String()
}

func randomLetters(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	out := make([]byte, n)
	var raw [1]byte
	for i := range out {
		if _, err := rand.Read(raw[:]); err != nil {
			out[i] = alphabet[0]
			continue
		}
		out[i] = alphabet[int(raw[0])%len(alphabet)]
	}
	return string(out)
}

func writeRawJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}
