package economy

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidRequest 表示请求形状/数值不合法 (官方 errcode 1)。
	ErrInvalidRequest = errors.New("economy: invalid request")

	// ErrDuplicateGrant 表示同一派遣奖励 addType 在去重窗口内重复领取
	// (官方 errcode 2)。
	ErrDuplicateGrant = errors.New("economy: duplicate grant")

	// ErrConfig 表示内嵌内容表缺失或损坏, 相关接口只能失败。
	ErrConfig = errors.New("economy: content unavailable")

	// ErrUnusableItem 表示物品没有登记服务端使用效果; 直接失败而不是
	// 只扣物品却假装效果已生效。
	ErrUnusableItem = errors.New("economy: item has no configured use effect")

	// ErrWarehouseFull 表示仓库格数已达当前仓库等级上限。
	ErrWarehouseFull = errors.New("economy: warehouse is full")

	// ErrWarehouseDuplicate 表示藏衣阁同种衣服只能收藏一件。
	ErrWarehouseDuplicate = errors.New("economy: item already stored in this warehouse")

	// ErrWarehouseShort 表示仓库里没有足够的该物品。
	ErrWarehouseShort = errors.New("economy: not enough items in warehouse")

	// ErrBagMaxLevel 表示请求的扩容档位不在客户端表里。
	ErrBagMaxLevel = errors.New("economy: bag level not in upgrade table")

	// ErrExchangeLimit 表示兑换数量超过单次上限。
	ErrExchangeLimit = errors.New("economy: exchange amount out of range")
)

// WarehouseConflictError 表示仓库版本冲突。藏衣阁按官方契约回
// errcode=-1 + data.ver, 其它仓库回 errcode 1, 因此需要带上当前版本。
type WarehouseConflictError struct {
	CkName string
	Ver    int64
}

func (e *WarehouseConflictError) Error() string {
	return fmt.Sprintf("economy: warehouse %q version conflict (current ver=%d): %v", e.CkName, e.Ver, ErrInvalidRequest)
}

func (e *WarehouseConflictError) Unwrap() error { return ErrInvalidRequest }
