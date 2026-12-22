package protocol

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Signature 复刻客户端 Http.lua 的响应签名：
// md5(time + "&" + nonce + "&" + body + "&" + token)。
// MD5 仅用于兼容既有客户端，不作为新的认证设计。
func Signature(timeText, nonce string, body []byte, token string) string {
	h := md5.New()
	h.Write([]byte(timeText))
	h.Write([]byte("&"))
	h.Write([]byte(nonce))
	h.Write([]byte("&"))
	h.Write(body)
	h.Write([]byte("&"))
	h.Write([]byte(token))
	return hex.EncodeToString(h.Sum(nil))
}

// Headers 生成业务响应所需的签名头；官方更新通道与豁免接口不加。
func (s *Store) Headers(path string, body []byte) map[string]string {
	if !needsSignature(path) {
		return nil
	}
	timeText := fmt.Sprintf("%.4f", float64(time.Now().UnixNano())/1e9)
	nonce := randomHex(8)
	headers := map[string]string{
		"time":      timeText,
		"nonce":     nonce,
		"signature": Signature(timeText, nonce, body, s.Token()),
	}
	return headers
}

// needsSignature 与 fz_boot_server.SIG_EXEMPT 保持一致。
func needsSignature(path string) bool {
	if !strings.HasPrefix(path, "/api/v5/") {
		return false
	}
	for _, exempt := range []string{"get_time", "get_token", "report_cheat", "getWebConfig"} {
		if strings.Contains(path, exempt) {
			return false
		}
	}
	return true
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic("protocol: crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(buf)
}
