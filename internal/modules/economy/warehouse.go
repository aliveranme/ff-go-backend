package economy

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// WarehousePut 是一次入库请求。
type WarehousePut struct {
	CkName     string
	ItemID     string
	Total      int64
	OnlyID     string
	Nonce      string
	Ver        int64
	VerPresent bool
	Info       string // 规范化后的 info JSON, 空串表示没有详情
}

// WarehousePutResult 是入库回包; Duplicate=true 表示幂等回放。
type WarehousePutResult struct {
	Ver        int64
	UpdateTime int64
	ItemID     string
	Total      int64
	Duplicate  bool
	DataVer    int64
}

// WarehouseImportResult 是 upload_client_data 写仓库账的回包。
type WarehouseImportResult struct {
	ID        string
	Ver       int64
	Duplicate bool
	DataVer   int64
}

// WarehouseTakeResult 是出库回包。
type WarehouseTakeResult struct {
	Ver        int64
	UpdateTime int64
	ItemID     string
	Total      int64
	DataVer    int64
}

// WarehouseClearResult 是清空仓库回包。
type WarehouseClearResult struct {
	Ver     int64
	CkName  string
	DataVer int64
}

// PutWarehouseItem 实现 beput_ckitems: 从角色物品账搬到仓库。
//
// 校验 ckname、ver (必须等于当前仓库版本)、物品数量与仓库容量;
// 带 onlyid+nonce 的请求按「仓库版本 + onlyid + nonce」幂等,
// 断线重发不会重复扣背包或重复入库。
func (s *Service) PutWarehouseItem(ctx context.Context, accountID string, userID int64, put WarehousePut) (WarehousePutResult, error) {
	ckname, err := warehouseName(put.CkName)
	if err != nil {
		return WarehousePutResult{}, err
	}
	itemID := strings.TrimSpace(put.ItemID)
	if itemID == "" {
		return WarehousePutResult{}, fmt.Errorf("%w: empty item id", ErrInvalidRequest)
	}
	if put.Total <= 0 || put.Total > maxWarehouseStack {
		return WarehousePutResult{}, fmt.Errorf("%w: total %d out of range", ErrInvalidRequest, put.Total)
	}
	if put.Ver < 0 || !put.VerPresent {
		return WarehousePutResult{}, fmt.Errorf("%w: missing or negative warehouse version", ErrInvalidRequest)
	}
	key := itemID

	c, err := loadContent()
	if err != nil {
		return WarehousePutResult{}, err
	}
	warehouseKind := c.kinds[2]

	var result WarehousePutResult
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		box := st.box(ckname)
		ackKey := warehouseAckKey(ckname, put.OnlyID, key, put.Nonce)
		if put.OnlyID != "" {
			if ack, ok := box.Acks[ackKey]; ok && ack.Ver == box.Ver {
				result = WarehousePutResult{
					Ver:        box.Ver,
					UpdateTime: ack.UpdateTime,
					ItemID:     key,
					Total:      ack.Total,
					Duplicate:  true,
					DataVer:    roleDataVer(role),
				}
				return nil
			}
		}
		if put.Ver != box.Ver {
			return &WarehouseConflictError{CkName: ckname, Ver: box.Ver}
		}

		stored := box.Items[key]
		if ckname == "cangyige" && stored > 0 {
			return fmt.Errorf("economy: %q already stored in cangyige: %w", key, ErrWarehouseDuplicate)
		}
		if stored == 0 && int64(len(box.Items)) >= bagCapacity(role, &st, warehouseKind) {
			return fmt.Errorf("economy: warehouse %q has %d/%d slots: %w",
				ckname, len(box.Items), bagCapacity(role, &st, warehouseKind), ErrWarehouseFull)
		}
		if put.Info != "" {
			if existing, ok := box.ItemInfo[key]; ok && existing != "" && existing != put.Info {
				return fmt.Errorf("%w: item %q stored with different info", ErrInvalidRequest, key)
			}
		}
		if role.ItemCount(itemID) < put.Total {
			return fmt.Errorf("economy: storing %d of %q (have %d): %w",
				put.Total, itemID, role.ItemCount(itemID), roledata.ErrInsufficientItem)
		}
		if _, err := role.SpendItem(itemID, put.Total); err != nil {
			return fmt.Errorf("economy: consuming %d of %q for warehouse: %w", put.Total, itemID, err)
		}
		next, overflow := addInt64(stored, put.Total)
		if overflow {
			return fmt.Errorf("%w: warehouse stack overflow for %q", ErrInvalidRequest, key)
		}
		box.Items[key] = next
		if put.Info != "" {
			if box.ItemInfo == nil {
				box.ItemInfo = map[string]string{}
			}
			box.ItemInfo[key] = put.Info
		}
		box.Ver++
		box.UpdateTime = time.Now().Unix()
		if put.OnlyID != "" {
			box.Acks[ackKey] = warehouseAck{Ver: box.Ver, UpdateTime: box.UpdateTime, Total: put.Total}
			pruneWarehouseAcks(box)
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		result = WarehousePutResult{
			Ver:        box.Ver,
			UpdateTime: box.UpdateTime,
			ItemID:     key,
			Total:      put.Total,
			DataVer:    bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return WarehousePutResult{}, err
	}
	return result, nil
}

// ImportWarehouseItem 承接客户端 legacy `upload_client_data`（神兵现实中把
// 已有神兵/收藏登记进玄兵洞/藏衣阁），把物品直接写入唯一的 `_economy.warehouse`
// 账。与 beput_ckitems 的差别是它不校验/扣减背包：客户端在该路径里本来就会
// 本地扣除物品（旧协议迁移），这里只负责登记。同一 itemID 重复登记按幂等处理，
// 返回原 web id / 当前版本，不会叠加数量。
func (s *Service) ImportWarehouseItem(ctx context.Context, accountID string, userID int64, cknameRaw, itemID, info string) (WarehouseImportResult, error) {
	ckname, err := warehouseName(cknameRaw)
	if err != nil {
		return WarehouseImportResult{}, err
	}
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return WarehouseImportResult{}, fmt.Errorf("%w: empty item id", ErrInvalidRequest)
	}
	var result WarehouseImportResult
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		box := st.box(ckname)
		if stored := box.Items[itemID]; stored > 0 {
			result = WarehouseImportResult{
				ID:        itemID,
				Ver:       box.Ver,
				Duplicate: true,
				DataVer:   roleDataVer(role),
			}
			return nil
		}
		if box.Items == nil {
			box.Items = map[string]int64{}
		}
		box.Items[itemID] = 1
		if info != "" {
			if box.ItemInfo == nil {
				box.ItemInfo = map[string]string{}
			}
			box.ItemInfo[itemID] = info
		}
		box.Ver++
		box.UpdateTime = time.Now().Unix()
		if err := saveState(role, st); err != nil {
			return err
		}
		result = WarehouseImportResult{
			ID:      itemID,
			Ver:     box.Ver,
			DataVer: bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return WarehouseImportResult{}, err
	}
	return result, nil
}

// TakeWarehouseItem 实现 outgoing_ckitems: 从仓库搬回角色物品账。
// ver 必须匹配当前仓库版本, 因此重放旧请求不会重复出库。
func (s *Service) TakeWarehouseItem(ctx context.Context, accountID string, userID int64, cknameRaw, itemID string, count, ver int64, verPresent bool) (WarehouseTakeResult, error) {
	ckname, err := warehouseName(cknameRaw)
	if err != nil {
		return WarehouseTakeResult{}, err
	}
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return WarehouseTakeResult{}, fmt.Errorf("%w: empty item id", ErrInvalidRequest)
	}
	if count <= 0 || count > maxWarehouseStack {
		return WarehouseTakeResult{}, fmt.Errorf("%w: count %d out of range", ErrInvalidRequest, count)
	}
	if ver < 0 || !verPresent {
		return WarehouseTakeResult{}, fmt.Errorf("%w: missing or negative warehouse version", ErrInvalidRequest)
	}

	var result WarehouseTakeResult
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		box := st.box(ckname)
		if ver != box.Ver {
			return &WarehouseConflictError{CkName: ckname, Ver: box.Ver}
		}
		have := box.Items[itemID]
		if have < count {
			return fmt.Errorf("economy: withdrawing %d of %q (stored %d): %w", count, itemID, have, ErrWarehouseShort)
		}
		left := have - count
		if left == 0 {
			delete(box.Items, itemID)
			delete(box.ItemInfo, itemID)
		} else {
			box.Items[itemID] = left
		}
		clearWarehouseAcks(box, ckname, itemID)
		role.AddItem(itemID, count)
		box.Ver++
		box.UpdateTime = time.Now().Unix()
		if err := saveState(role, st); err != nil {
			return err
		}
		result = WarehouseTakeResult{
			Ver:        box.Ver,
			UpdateTime: box.UpdateTime,
			ItemID:     itemID,
			Total:      count,
			DataVer:    bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return WarehouseTakeResult{}, err
	}
	return result, nil
}

// ClearWarehouse 实现 del_ckitems: 清空一个仓库的内容和幂等凭据。
func (s *Service) ClearWarehouse(ctx context.Context, accountID string, userID int64, cknameRaw string) (WarehouseClearResult, error) {
	ckname, err := warehouseName(cknameRaw)
	if err != nil {
		return WarehouseClearResult{}, err
	}
	var result WarehouseClearResult
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		box := st.box(ckname)
		box.Items = map[string]int64{}
		box.ItemInfo = nil
		for key := range box.Acks {
			if strings.HasPrefix(key, ckname+"|") {
				delete(box.Acks, key)
			}
		}
		box.Ver++
		box.UpdateTime = time.Now().Unix()
		if err := saveState(role, st); err != nil {
			return err
		}
		result = WarehouseClearResult{
			Ver:     box.Ver,
			CkName:  ckname,
			DataVer: bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		return WarehouseClearResult{}, err
	}
	return result, nil
}

// WarehouseItem 是仓库列表的一行 (get_ckitems_list 的投影)。
type WarehouseItem struct {
	ItemID     string
	Total      int64
	UpdateTime int64
}

// WarehouseView 返回某仓库的当前内容与版本号。
//
// 真源是 economy 的 `_economy.warehouse` (beput_ckitems / outgoing_ckitems /
// del_ckitems 维护的同一份账), 不再读角色档里客户端上传的 ckitems 容器。
func (s *Service) WarehouseView(ctx context.Context, accountID string, userID int64, cknameRaw string) ([]WarehouseItem, int64, error) {
	ckname, err := warehouseName(cknameRaw)
	if err != nil {
		return nil, 0, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, 0, err
	}
	box := st.box(ckname)
	ids := make([]string, 0, len(box.Items))
	for itemID, count := range box.Items {
		if count > 0 {
			ids = append(ids, itemID)
		}
	}
	sort.Strings(ids)
	rows := make([]WarehouseItem, 0, len(ids))
	for _, itemID := range ids {
		rows = append(rows, WarehouseItem{ItemID: itemID, Total: box.Items[itemID], UpdateTime: box.UpdateTime})
	}
	return rows, box.Ver, nil
}

// warehouseName 校验仓库标识; 空值取客户端默认 shenbing, 其余必须是
// 客户端认可的四个仓库之一 (不凭空开新仓库)。
func warehouseName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return defaultWarehouse, nil
	}
	if !warehouseNames[name] {
		return "", fmt.Errorf("%w: unknown warehouse %q", ErrInvalidRequest, name)
	}
	return name, nil
}

func warehouseAckKey(ckname, onlyID, itemID, nonce string) string {
	return ckname + "|" + onlyID + "|" + itemID + "|" + nonce
}

// clearWarehouseAcks 丢弃某件物品的全部入库凭据 (出库后同 onlyid 再入库
// 必须重新按当前版本校验, 不能命中旧凭据)。
func clearWarehouseAcks(box *warehouseBox, ckname, itemID string) {
	prefix := ckname + "|"
	middle := "|" + itemID + "|"
	for key := range box.Acks {
		if strings.HasPrefix(key, prefix) && strings.Contains(key, middle) {
			delete(box.Acks, key)
		}
	}
}

func pruneWarehouseAcks(box *warehouseBox) {
	if len(box.Acks) <= maxWarehouseAcks {
		return
	}
	for key := range box.Acks {
		if len(box.Acks) <= maxWarehouseAcks {
			return
		}
		delete(box.Acks, key)
	}
}
