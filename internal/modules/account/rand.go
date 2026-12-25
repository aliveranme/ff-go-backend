package account

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
)

const (
	publicIDMin    int64 = 100_000_000
	publicIDMax    int64 = 999_999_999
	publicIDSpread int64 = publicIDMax - publicIDMin + 1
)

// randomPublicID 生成 9 位随机对外 ID，避免本地自增 ID 在后续联机时与
// 其他实例或未来的全局编号空间碰撞。
func randomPublicID() (int64, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(publicIDSpread))
	if err != nil {
		return 0, fmt.Errorf("account: generating random id: %w", err)
	}
	return publicIDMin + n.Int64(), nil
}

func isUniqueConstraint(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
