// Package protocol 实现客户端与官方后端之间的容器协议。
//
// 兼容契约来自官方 PHP 后台与反编译结果：
//   - ASCII hex 外壳 + 6 字节 magic + AES-256-CBC；
//   - 填充字符是 ASCII '0'（不是 PKCS#7），明文整块时补满一整块；
//   - 解密沿用官方 Aes::decode 的 rtrim('0') 行为；
//   - 业务请求/响应使用 FZJH03 会话密钥，引导/更新通道使用 JHHU02。
package protocol

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// MagicSize 是容器头长度（JHHU02 / FZJH03）。
const MagicSize = 6

// EncryptContainer 用 magic/key/iv 加密并按官方格式输出 ASCII hex。
func EncryptContainer(plain []byte, magic string, key, iv []byte) ([]byte, error) {
	if err := validateInputs(magic, key, iv); err != nil {
		return nil, err
	}

	padLen := aes.BlockSize - len(plain)%aes.BlockSize
	padded := make([]byte, len(plain)+padLen)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = '0'
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("protocol: new cipher: %w", err)
	}
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, padded)

	container := make([]byte, 0, MagicSize+len(ciphertext))
	container = append(container, magic...)
	container = append(container, ciphertext...)
	encoded := make([]byte, hex.EncodedLen(len(container)))
	hex.Encode(encoded, container)
	return encoded, nil
}

// DecryptContainer 解开官方容器；空白字符会被忽略（官方客户端会折行）。
// 注意：返回值会去掉末尾所有 ASCII '0'，这是官方 Aes::decode 的历史行为。
func DecryptContainer(raw []byte, expectedMagic string, key, iv []byte) ([]byte, error) {
	if len(key) != 32 || len(iv) != aes.BlockSize {
		return nil, errors.New("protocol: invalid key or iv")
	}
	if expectedMagic != "" && len(expectedMagic) != MagicSize {
		return nil, fmt.Errorf("protocol: magic must be %d bytes, got %d", MagicSize, len(expectedMagic))
	}

	compact := strings.Join(strings.Fields(string(raw)), "")
	decoded, err := hex.DecodeString(compact)
	if err != nil {
		return nil, fmt.Errorf("protocol: invalid container hex: %w", err)
	}
	if len(decoded) < MagicSize+aes.BlockSize || (len(decoded)-MagicSize)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("protocol: invalid container length %d", len(decoded))
	}

	magic := string(decoded[:MagicSize])
	if expectedMagic != "" && magic != expectedMagic {
		return nil, fmt.Errorf("protocol: magic mismatch: got %q want %q", magic, expectedMagic)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("protocol: new cipher: %w", err)
	}
	plain := make([]byte, len(decoded)-MagicSize)
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, decoded[MagicSize:])
	return bytes.TrimRight(plain, "0"), nil
}

func validateInputs(magic string, key, iv []byte) error {
	if len(magic) != MagicSize {
		return fmt.Errorf("protocol: magic must be %d bytes, got %d", MagicSize, len(magic))
	}
	if len(key) != 32 {
		return fmt.Errorf("protocol: AES-256 key must be 32 bytes, got %d", len(key))
	}
	if len(iv) != aes.BlockSize {
		return fmt.Errorf("protocol: CBC IV must be 16 bytes, got %d", len(iv))
	}
	return nil
}
