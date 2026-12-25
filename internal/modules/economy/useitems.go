package economy

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// ItemUseResult 是 useItem / use_shop_goods 的结果。
type ItemUseResult struct {
	ItemID  string
	Count   int64
	DataVer int64
}

// GoodsCheck 是 check_goods_valid 的一条回包 (客户端读 itemId/number)。
type GoodsCheck struct {
	ItemID string
	Number int64
}

// ResourceRequest 是 get_server_resource_count 的一条查询。
type ResourceRequest struct {
	ID   string
	Type int64
}

// ResourceCount 是 countData 的一行; 客户端缺行会直接报错, 所以每条都回。
type ResourceCount struct {
	ID    string
	Type  int64
	Count int64
}

// UseItem 实现 POST useItem: 消耗 count 件物品并执行登记过的服务端效果。
// 没有登记效果的物品直接失败 (官方的 ItemSystem 也只认表里的物品),
// 不会只扣物品却假装效果已生效。
func (s *Service) UseItem(ctx context.Context, accountID string, userID int64, itemID string, count int64) (ItemUseResult, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return ItemUseResult{}, fmt.Errorf("economy: empty item id: %w", ErrInvalidRequest)
	}
	if count <= 0 || count > maxUseItemCount {
		return ItemUseResult{}, fmt.Errorf("%w: item count %d out of range", ErrInvalidRequest, count)
	}
	effect, ok := useItemEffects[itemID]
	if !ok {
		return ItemUseResult{}, fmt.Errorf("%w: %q", ErrUnusableItem, itemID)
	}

	var result ItemUseResult
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		if _, err := role.SpendItem(itemID, count); err != nil {
			return fmt.Errorf("economy: consuming %d of item %q: %w", count, itemID, err)
		}
		if err := applyUseEffect(role, effect, count); err != nil {
			return err
		}
		result = ItemUseResult{
			ItemID:  itemID,
			Count:   role.ItemCount(itemID),
			DataVer: bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return ItemUseResult{}, err
	}
	return result, nil
}

// UseShopGoods 实现 GET use_shop_goods/{itemId}: 消耗 1 件商城物品并写效果。
// 只支持官方 usingGoods 认的改名卡; 其它 itemId 回官方 illegal action。
func (s *Service) UseShopGoods(ctx context.Context, accountID string, userID int64, itemID string) (ItemUseResult, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return ItemUseResult{}, fmt.Errorf("%w: empty item id", ErrInvalidRequest)
	}
	effect, ok := shopGoodsEffects[itemID]
	if !ok {
		return ItemUseResult{}, fmt.Errorf("%w: %q is not a usable shop good", ErrUnusableItem, itemID)
	}

	var result ItemUseResult
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		if _, err := role.SpendItem(itemID, 1); err != nil {
			return fmt.Errorf("economy: consuming shop good %q: %w", itemID, err)
		}
		if err := applyUseEffect(role, effect, 1); err != nil {
			return err
		}
		result = ItemUseResult{
			ItemID:  itemID,
			Count:   role.ItemCount(itemID),
			DataVer: bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return ItemUseResult{}, err
	}
	return result, nil
}

// CheckGoodsValid 实现 check_goods_valid: 只读校验所有请求的限时特权商品,
// 不回写任何状态。未知 itemId 按官方 invalid param 处理。
func (s *Service) CheckGoodsValid(ctx context.Context, accountID string, userID int64, itemIDs []string) ([]GoodsCheck, error) {
	if len(itemIDs) == 0 {
		return nil, fmt.Errorf("%w: empty itemIds", ErrInvalidRequest)
	}
	cleaned := make([]string, 0, len(itemIDs))
	for _, itemID := range itemIDs {
		itemID = strings.TrimSpace(itemID)
		if itemID == "" {
			return nil, fmt.Errorf("%w: empty item id in list", ErrInvalidRequest)
		}
		if _, ok := goodsValidity[itemID]; !ok {
			return nil, fmt.Errorf("%w: %q is not a privileged good", ErrInvalidRequest, itemID)
		}
		cleaned = append(cleaned, itemID)
	}

	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	out := make([]GoodsCheck, 0, len(cleaned))
	now := time.Now().Unix()
	for _, itemID := range cleaned {
		// 限时特权道具由服务端记到期时间，不落背包；只按到期时间判断是否生效。
		number := int64(0)
		if _, buff := goodsValidity[itemID]; buff && privilegeExpiry(role, itemID) > now {
			number = 1
		}
		out = append(out, GoodsCheck{ItemID: itemID, Number: number})
	}
	return out, nil
}

// ServerResourceCount 实现 get_server_resource_count:
// type 5/10 读货币余额, 其余读物品数量; 每条请求都回一行 (缺行客户端会卡死)。
func (s *Service) ServerResourceCount(ctx context.Context, accountID string, userID int64, requests []ResourceRequest) ([]ResourceCount, error) {
	for _, request := range requests {
		if strings.TrimSpace(request.ID) == "" {
			return nil, fmt.Errorf("%w: empty resource id", ErrInvalidRequest)
		}
		if request.Type < 0 {
			return nil, fmt.Errorf("%w: resource %q type %d is negative", ErrInvalidRequest, request.ID, request.Type)
		}
	}

	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}

	needsYuanbao := false
	for _, request := range requests {
		if isCurrencyResource(request) && request.ID == wallet.AccountCurrency {
			needsYuanbao = true
			break
		}
	}
	var yuanbao int64
	if needsYuanbao {
		yuanbao, err = s.accountBalance(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
	}

	out := make([]ResourceCount, 0, len(requests))
	for _, request := range requests {
		count := int64(0)
		if isCurrencyResource(request) {
			if request.ID == wallet.AccountCurrency {
				count = yuanbao
			} else {
				count = role.Currency(request.ID)
			}
		} else {
			count = role.ItemCount(request.ID)
		}
		out = append(out, ResourceCount{ID: request.ID, Type: request.Type, Count: count})
	}
	return out, nil
}

func isCurrencyResource(request ResourceRequest) bool {
	return request.Type == 5 || request.Type == 10
}

// privilegeExpiry 读取商城限时特权到期时间 (_shop.privilege.<itemId>_expired_time)。
func privilegeExpiry(role *roledata.Role, itemID string) int64 {
	shop, _ := role.Doc["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	switch value := privilege[itemID+"_expired_time"].(type) {
	case int64:
		return value
	case float64:
		return int64(value)
	case int:
		return int64(value)
	case json.Number:
		n, _ := value.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(value, 10, 64)
		return n
	}
	return 0
}
