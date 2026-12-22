package shop

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 储物箱 / 藏衣阁仓库 / 制作组面具材料 / 制作组成员记录 / 剑冢 / 活动积分。

const maxStorageBoxes = 6

// boxEntry 是角色持有的一只储物箱。
type boxEntry struct {
	ID         int64  `json:"id"`
	ItemID     string `json:"-"`
	UpdateTime int64  `json:"update_time"`
}

// ownedBoxes 读出角色已持有的储物箱。
func ownedBoxes(root map[string]any) []boxEntry {
	raw, _ := root["boxes"].([]any)
	out := make([]boxEntry, 0, len(raw))
	for index, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		extra, _ := object["extra"].(map[string]any)
		itemID := stringParam(extra, "itemId")
		if itemID == "" {
			continue
		}
		id := intAt(object, "id")
		if id <= 0 {
			id = int64(index + 1)
		}
		out = append(out, boxEntry{ID: id, ItemID: itemID, UpdateTime: intAt(object, "update_time")})
	}
	return out
}

// storeBoxes 把持有列表写回角色档。
func storeBoxes(root map[string]any, boxes []boxEntry) {
	list := make([]any, 0, len(boxes))
	for _, box := range boxes {
		list = append(list, map[string]any{
			"id":          box.ID,
			"extra":       map[string]any{"itemId": box.ItemID},
			"update_time": box.UpdateTime,
		})
	}
	root["boxes"] = list
}

// boxPrice 按容量线性定价 (官方表里没有价): 40 × addCapacity × (1 + grade), 单位银票。
func boxPrice(box StorageBox) int64 {
	return maxInt64(1, 40*maxInt64(1, box.AddCapacity)*(1+box.Grade))
}

// applyCkLimit 把 ckLimit 抬到 base + 箱子容量 (只增不减, 不覆盖 GM/仓库等级)。
func applyCkLimit(role *roledata.Role, boxes []boxEntry, content *Content) int64 {
	base := role.Int("baseCkLimit")
	if base <= 0 {
		base = 30
	}
	bonus := int64(0)
	for _, box := range boxes {
		if config, ok := content.Box(box.ItemID); ok {
			bonus += config.AddCapacity
		}
	}
	current := role.Int("ckLimit")
	target := maxInt64(current, base+bonus)
	if target != current {
		role.SetInt("ckLimit", target)
	}
	return target
}

// handleStorageBox 返回储物箱商店 (get_storage_box/<npc_id>)。
func (m *Module) handleStorageBox(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	payload, err := m.service.storageBoxView(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, payload)
}

func (s *Service) storageBoxView(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var (
		boxes   []map[string]any
		ckLimit int64
	)
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		root := stateOf(role).root
		owned := ownedBoxes(root)
		ckLimit = applyCkLimit(role, owned, s.content)
		boxes = make([]map[string]any, 0, len(owned))
		for _, box := range owned {
			boxes = append(boxes, map[string]any{
				"id":          box.ID,
				"extra":       map[string]any{"itemId": box.ItemID},
				"update_time": box.UpdateTime,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(s.content.boxes))
	for _, box := range s.content.boxes {
		rows = append(rows, map[string]any{
			"itemId":      box.ID,
			"unit":        "yinpiao",
			"price":       boxPrice(box),
			"countNum":    1,
			"name":        box.Name,
			"dsc":         box.Dsc,
			"addCapacity": box.AddCapacity,
		})
	}
	point, err := s.Balance(ctx, accountID, userID, "yinpiao")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"storage":  boxes,
		"point":    point,
		"list":     rows,
		"unit":     "yinpiao",
		"ck_limit": ckLimit,
	}, nil
}

// handleBuyStorageBox 买/替换储物箱 (最多 6 只, 只能换更大容量)。
func (m *Module) handleBuyStorageBox(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	itemID := stringParam(body, "itemId", "id")
	box, ok := m.service.content.Box(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: storage box %q: %w", itemID, ErrUnknownItem))
		return
	}
	fid := strings.TrimSpace(stringParam(body, "fid"))
	price := boxPrice(box)
	now := m.service.now().Unix()
	var result struct {
		boxes    []map[string]any
		ckLimit  int64
		targetID int64
	}
	payload, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_storage_box",
		RequestKey: requestKey(accountID, userID, "buy_storage_box", body),
		ItemID:     itemID,
		Charges:    []charge{{Currency: "yinpiao", Amount: price}},
		Prepare: func(st *roleState) error {
			root := st.root
			owned := ownedBoxes(root)
			replaceAt := -1
			if fid != "" && fid != "0" {
				for index, entry := range owned {
					if fmt.Sprint(entry.ID) == fid {
						replaceAt = index
						break
					}
				}
				if replaceAt < 0 {
					return fmt.Errorf("shop: storage box %q not owned: %w", fid, ErrUnknownItem)
				}
			}
			switch {
			case replaceAt >= 0:
				old := owned[replaceAt]
				oldConfig, _ := m.service.content.Box(old.ItemID)
				if box.AddCapacity < oldConfig.AddCapacity {
					return fmt.Errorf("shop: replacement capacity %d < %d: %w", box.AddCapacity, oldConfig.AddCapacity, ErrInvalidRequest)
				}
				owned[replaceAt] = boxEntry{ID: old.ID, ItemID: itemID, UpdateTime: now}
				result.targetID = old.ID
			case len(owned) >= maxStorageBoxes:
				return fmt.Errorf("shop: already owns %d storage boxes: %w", len(owned), ErrPurchaseLimit)
			default:
				nextID := int64(1)
				for _, entry := range owned {
					if entry.ID >= nextID {
						nextID = entry.ID + 1
					}
				}
				owned = append(owned, boxEntry{ID: nextID, ItemID: itemID, UpdateTime: now})
				result.targetID = nextID
			}
			storeBoxes(root, owned)
			result.ckLimit = applyCkLimit(st.role, owned, m.service.content)
			result.boxes = make([]map[string]any, 0, len(owned))
			for _, entry := range owned {
				result.boxes = append(result.boxes, map[string]any{
					"id":          entry.ID,
					"extra":       map[string]any{"itemId": entry.ItemID},
					"update_time": entry.UpdateTime,
				})
			}
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			target := map[string]any{}
			for _, box := range result.boxes {
				if intAt(box, "id") == result.targetID {
					target = box
					break
				}
			}
			return map[string]any{
				"remove_point": price,
				"total_point":  role.Currency("yinpiao"),
				"storage_box":  target,
				"storage":      result.boxes,
				"ck_limit":     result.ckLimit,
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, payload.Payload)
}

// handleCkitems 返回藏衣阁/悬兵洞的仓库 (get_ckitems_list)。
//
// 真源是角色档的 ckitems 容器 (客户端上传的存档), 这里只做投影, 不另存一份。
func (m *Module) handleCkitems(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	ckname := stringParam(body, "ckname", "ckName")
	if ckname == "" {
		ckname = "shenbing"
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	rows, ver, err := m.service.ckitems(r.Context(), accountID, userID, ckname)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"ver": ver, "list": rows})
}

func (s *Service) ckitems(ctx context.Context, accountID string, userID int64, ckname string) ([]map[string]any, int64, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, 0, err
	}
	ver := role.Int("ckVer")
	if ver <= 0 {
		ver = 1
	}
	now := s.now().Unix()
	totals := make(map[string]int64)
	stamp := make(map[string]int64)
	collect := func(entries []any) {
		for _, entry := range entries {
			object, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			itemID := stringParam(object, "itemId")
			if itemID == "" {
				continue
			}
			count := intAt(object, "count")
			if count <= 0 {
				count = intAt(object, "total")
			}
			if count <= 0 {
				continue
			}
			totals[itemID] += count
			if updated := intAt(object, "update_time"); updated > stamp[itemID] {
				stamp[itemID] = updated
			}
		}
	}
	switch container := role.Doc["ckitems"].(type) {
	case []any:
		collect(container)
	case map[string]any:
		if scoped, ok := container[ckname].([]any); ok {
			collect(scoped)
		} else {
			for _, value := range container {
				if entries, ok := value.([]any); ok {
					collect(entries)
				}
			}
		}
	}
	keys := make([]string, 0, len(totals))
	for itemID := range totals {
		keys = append(keys, itemID)
	}
	sort.Strings(keys)
	rows := make([]map[string]any, 0, len(keys))
	for _, itemID := range keys {
		updated := stamp[itemID]
		if updated <= 0 {
			updated = now
		}
		rows = append(rows, map[string]any{
			"itemId":      itemID,
			"total":       totals[itemID],
			"update_time": updated,
		})
	}
	return rows, ver, nil
}

// ---- 制作组面具材料 ----

const (
	maskItems        = 5
	maskRefreshPrice = 50
)

func (s *Service) maskSpec() shelfSpec {
	return shelfSpec{Scope: "mask", Period: s.gameDay(), Pool: s.content.Pool(tagMask), N: maskItems}
}

// handleMaskList 返回制作组商人今日上架的面具材料。
func (m *Module) handleMaskList(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	view, err := m.service.ensure(r.Context(), accountID, userID, m.service.maskSpec())
	if err != nil {
		m.fail(w, r, err)
		return
	}
	points, err := m.service.Balance(r.Context(), accountID, userID, "meiyu")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"status":  "OPEN",
		"points":  points,
		"yuanbao": maskRefreshPrice,
		"list":    view.Keys,
	})
}

// handleMaskRefresh 花 50 元宝换一批面具材料。
func (m *Module) handleMaskRefresh(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	orderID := stringParam(body, "order_id")
	if _, err := m.service.spendYuanbao(r.Context(), accountID, userID, "refresh_mask_list", maskRefreshPrice,
		requestKey(accountID, userID, "refresh_mask_list", body)); err != nil {
		m.fail(w, r, err)
		return
	}
	view, err := m.service.rotate(r.Context(), accountID, userID, m.service.maskSpec(), int(m.service.now().Unix()%83))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"order_id": orderID, "list": view.Keys})
}

// handleBuyMaskPiece 用江湖美誉买一件面具材料 (buy_mask_piece_2)。
func (m *Module) handleBuyMaskPiece(w http.ResponseWriter, r *http.Request) {
	m.buyMaskPiece(w, r, "buy_mask_piece_2")
}

// handleBuyMaskPieceLegacy 是官方旧客户端的 buy_mask_piece 别名。
func (m *Module) handleBuyMaskPieceLegacy(w http.ResponseWriter, r *http.Request) {
	m.buyMaskPiece(w, r, "buy_mask_piece")
}

func (m *Module) buyMaskPiece(w http.ResponseWriter, r *http.Request, endpoint string) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	itemID, err := m.service.resolveItemID(stringParam(body, "id", "itemId"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	item, ok := m.service.content.Item(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem))
		return
	}
	price := m.service.content.priceOf(item.ItemID, ShopMask)
	spec := m.service.maskSpec()
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   endpoint,
		RequestKey: requestKey(accountID, userID, endpoint, body),
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: "meiyu", Amount: price}},
		Grants:     []grant{{ItemID: item.ItemID, Count: 1}},
		Prepare: func(st *roleState) error {
			if !m.service.has(st, spec, item.ItemID) {
				return fmt.Errorf("shop: goods %q not on mask shelf: %w", item.ItemID, ErrUnknownItem)
			}
			return nil
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{"itemId": item.ItemID, "id": intAt(body, "order_id")}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// ---- 制作组成员 (ZhiZuoZu) ----

// zhizuozuRooms 是客户端 ZhiZuoZu.lua 写死的 20 名制作组成员及其副本位。
var zhizuozuRooms = map[string]map[string]string{
	"npc200_16": {"fbId": "fb200r02_1", "maofangId": "fb200r11_1", "roomId": "fb200_02"},
	"npc200_17": {"fbId": "fb200r02_2", "maofangId": "fb200r11_2", "roomId": "fb200_02"},
	"npc200_13": {"fbId": "fb200r03_1", "maofangId": "fb200r11_3", "roomId": "fb200_03"},
	"npc200_14": {"fbId": "fb200r03_2", "maofangId": "fb200r11_4", "roomId": "fb200_03"},
	"npc200_22": {"fbId": "fb200r03_3", "maofangId": "fb200r11_5", "roomId": "fb200_03"},
	"npc200_06": {"fbId": "fb200r04_1", "maofangId": "fb200r11_6", "roomId": "fb200_04"},
	"npc200_10": {"fbId": "fb200r06_1", "maofangId": "fb200r11_7", "roomId": "fb200_06"},
	"npc200_15": {"fbId": "fb200r06_2", "maofangId": "fb200r11_8", "roomId": "fb200_06"},
	"npc200_12": {"fbId": "fb200r07_1", "maofangId": "fb200r11_9", "roomId": "fb200_07"},
	"npc200_25": {"fbId": "fb200r08_1", "maofangId": "fb200r11_10", "roomId": "fb200_08"},
	"npc200_21": {"fbId": "fb200r09_1", "maofangId": "fb200r11_11", "roomId": "fb200_09"},
	"npc200_03": {"fbId": "fb200r12_1", "maofangId": "fb200r11_12", "roomId": "fb200_12"},
	"npc200_04": {"fbId": "fb200r12_2", "maofangId": "fb200r11_13", "roomId": "fb200_12"},
	"npc200_05": {"fbId": "fb200r13_1", "maofangId": "fb200r11_14", "roomId": "fb200_13"},
	"npc200_26": {"fbId": "fb200r13_2", "maofangId": "fb200r11_15", "roomId": "fb200_13"},
	"npc200_18": {"fbId": "fb200r14_1", "maofangId": "fb200r11_16", "roomId": "fb200_14"},
	"npc200_20": {"fbId": "fb200r16_1", "maofangId": "fb200r11_17", "roomId": "fb200_16"},
	"npc200_23": {"fbId": "fb200r16_2", "maofangId": "fb200r11_18", "roomId": "fb200_16"},
	"npc200_19": {"fbId": "fb200r17_1", "maofangId": "fb200r11_19", "roomId": "fb200_17"},
	"npc200_24": {"fbId": "fb200r18_1", "maofangId": "fb200r11_20", "roomId": "fb200_18"},
}

// handleNPCList 返回制作组成员与累计任务次数 (get_npc_list)。
func (m *Module) handleNPCList(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	role, err := m.service.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	records, _ := root["npc"].(map[string]any)

	names := make([]string, 0, len(zhizuozuRooms))
	for npc := range zhizuozuRooms {
		names = append(names, npc)
	}
	sort.Strings(names)

	data1 := make(map[string]any, len(names)+2)
	data2 := make(map[string]any, len(names))
	npcIDUser := make(map[string]any, len(names))
	for _, npc := range names {
		room := zhizuozuRooms[npc]
		data1[npc] = map[string]any{
			"npcId":     npc,
			"roomId":    room["roomId"],
			"fbId":      room["fbId"],
			"maofangId": room["maofangId"],
		}
		record, _ := records[npc].(map[string]any)
		data2[npc] = maxInt64(0, intAt(record, "total"))
		npcIDUser[npc] = 1
	}
	data1["maofang"] = "npc200_16"
	data1["npc_id_user"] = npcIDUser
	m.ok(w, r, map[string]any{"data1": data1, "data2": data2})
}

// handleAddNPCRecord 记一次制作组任务 (add_npc_record/<npc_id>)。
//
// 每日首次完成给 10 点江湖美誉 (官方 data.add_points 语义)。
func (m *Module) handleAddNPCRecord(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	npc := npcIDFromRequest(r, map[string]any{})
	if npc == "" {
		m.fail(w, r, fmt.Errorf("%w: missing npc_id", ErrInvalidRequest))
		return
	}
	today, total, reward, err := m.service.addNPCRecord(r.Context(), accountID, userID, npc)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if reward > 0 {
		if _, err := m.service.GrantCurrency(r.Context(), accountID, userID, "meiyu", reward); err != nil {
			m.fail(w, r, err)
			return
		}
	}
	m.ok(w, r, map[string]any{
		"npc_sum":    today,
		"add_points": reward,
		"total":      total,
		"npcId":      npc,
	})
}

func (s *Service) addNPCRecord(ctx context.Context, accountID string, userID int64, npc string) (today, total, reward int64, err error) {
	day := s.gameDay()
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		records := stateOf(role).sub("npc")
		record, _ := records[npc].(map[string]any)
		if record == nil || asString(record["day"]) != day {
			record = map[string]any{"day": day, "today": int64(0), "total": intAt(record, "total")}
		}
		record["today"] = intAt(record, "today") + 1
		record["total"] = intAt(record, "total") + 1
		records[npc] = record
		today, total = intAt(record, "today"), intAt(record, "total")
		if today == 1 {
			reward = 10
		}
		return nil
	})
	return today, total, reward, err
}

// ---- 剑冢 / 弃兵 ----

// handleHistoryWeapon 返回剑冢土堆 (应答体本身是数组)。
func (m *Module) handleHistoryWeapon(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	role, err := m.service.roles.Load(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	weapons, _ := root["weapons"].([]any)
	out := make([]any, 0, len(weapons))
	for _, entry := range weapons {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"index": intAt(object, "index"),
			"type":  intAt(object, "type"),
			"data":  map[string]any{"data": object["data"]},
		})
	}
	m.okPayload(w, r, out)
}

// handleThrowWeapon 埋/弃/销毁兵器 (throw_weapon/{type}[/{index}])。
func (m *Module) handleThrowWeapon(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	weaponType, ok := intParam(body, "type")
	if !ok {
		weaponType = 1
	}
	if path := pathSegment(r, "type"); path != "" {
		if parsed, convErr := parseInt(path); convErr == nil {
			weaponType = parsed
		}
	}
	index, _ := intParam(body, "index")
	if index <= 0 {
		index = 1
	}
	if path := pathSegment(r, "index"); path != "" {
		if parsed, convErr := parseInt(path); convErr == nil {
			index = parsed
		}
	}
	payload := body["data"]
	if payload == nil {
		payload = map[string]any{}
	}
	seq, err := m.service.throwWeapon(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), weaponType, index, payload)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"msg": "", "seq": seq})
}

func (s *Service) throwWeapon(ctx context.Context, accountID string, userID int64, weaponType, index int64, payload any) (int64, error) {
	var seq int64
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		root := stateOf(role).root
		seq = intAt(root, "weapon_seq") + 1
		root["weapon_seq"] = seq
		// 埋 (type=1) 进土堆(0), 弃/销毁 进剑冢(1)。
		kind := int64(1)
		if weaponType == 1 {
			kind = 0
		}
		stateOf(role).appendWeapon(map[string]any{
			"index": index,
			"type":  kind,
			"data":  payload,
			"seq":   seq,
		})
		return nil
	})
	return seq, err
}

// ---- 活动积分 ----

// handleAddCurrency 给活动/礼券积分入账 (add_currency)。
//
// 币种在钱包注册表里就走钱包 (与其它货币同源), 未注册的私服积分落角色档的
// `_shop.add` 账, 并在应答里回显累计值。
func (m *Module) handleAddCurrency(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	number, _ := floatParam(body, "number")
	shopID := stringParam(body, "shop_id", "shopId")
	if shopID == "" {
		shopID = "zhounianqin_jf"
	}
	amount := int64(number)
	total, err := m.service.addShopCurrency(r.Context(), accountID, userID, shopID, amount)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"number":       amount,
		"total_points": total,
		"shop_id":      shopID,
	})
}

func (s *Service) addShopCurrency(ctx context.Context, accountID string, userID int64, currency string, amount int64) (int64, error) {
	if amount == 0 {
		return s.Balance(ctx, accountID, userID, currency)
	}
	_, err := s.Balance(ctx, accountID, userID, currency)
	if err != nil {
		// 未注册币种: 按私服积分账处理, 不伪造钱包余额。
		return s.addPrivateCurrency(ctx, accountID, userID, currency, amount)
	}
	if amount > 0 {
		return s.GrantCurrency(ctx, accountID, userID, currency, amount)
	}
	updated, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
		[]economy.CurrencyDelta{{Currency: currency, Amount: amount}}, "")
	if err != nil {
		return 0, err
	}
	return updated.Balances[currency], nil
}

func (s *Service) addPrivateCurrency(ctx context.Context, accountID string, userID int64, currency string, amount int64) (int64, error) {
	var total int64
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		account := stateOf(role).sub("add")
		total = intAt(account, currency) + amount
		if total < 0 {
			total = 0
		}
		account[currency] = total
		return nil
	})
	return total, err
}

func parseInt(text string) (int64, error) {
	var value int64
	if _, err := fmt.Sscan(text, &value); err != nil {
		return 0, err
	}
	return value, nil
}
