package homeland

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// cityCacheKeys are the caches Map::delAllMapListCache clears (fb10/fb15/
// fb20/fb25). update_maplist type 4 ignores the body's fbId like the official
// controller does.
var cityCacheKeys = []string{"fb10", "fb15", "fb20", "fb25"}

// GetAllRoomPerson implements get_all_numrsper (Affair::getRomPersonNum):
// actionType 1 returns the room count, 2 the servant count, anything else both.
func (s *Service) GetAllRoomPerson(ctx context.Context, accountID string, userID int64, mid string, actionType int64) (map[string]any, error) {
	mid = strings.TrimSpace(mid)
	if mid == "" || !numericText(mid) {
		return nil, failf(1, "invalid param")
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	var rooms, persons int64
	if s.ownsHome(role, mid) {
		rooms = int64(len(s.houseRooms(role, st, mid)))
	}
	for _, employee := range st.Employees {
		if empString(employee, "mid") == mid {
			persons++
		}
	}
	result := map[string]any{}
	switch actionType {
	case 1:
		result["rnum"] = rooms
	case 2:
		result["pnum"] = persons
	default:
		result["rnum"] = rooms
		result["pnum"] = persons
	}
	return result, nil
}

// mapListRow builds the tbl_map_user row the client's city clone reads from
// the official fzjh:home:maplist:<fbId> hash. This server has one role per
// request, so only that role's home can appear in the list.
func (s *Service) mapListRow(role *roledata.Role, st *state) (map[string]any, string, bool) {
	dpID := roleHomelandString(role, "fq", "dpId")
	if dpID == "" && st.OnLand != nil {
		dpID = strings.TrimSpace(st.OnLand.DPID)
	}
	if dpID == "" {
		return nil, "", false
	}
	mid := roleHomelandString(role, "fq", "mid")
	if mid == "" {
		mid = resolveMid(role, "")
	}
	fbID := ""
	if land, ok := s.content.LandByID(dpID); ok {
		fbID = normalizeFBID(land.FBID)
	}
	row := map[string]any{
		"mid":       mid,
		"uid":       strconv.FormatInt(userRoleID(role), 10),
		"name":      roleHomelandString(role, "fq", "name"),
		"desc":      roleHomelandString(role, "fq", "desc"),
		"entryRoom": s.entryRoom(role, st, mid),
		"dpRoomId":  roleHomelandString(role, "fq", "dpRoomId"),
		"dpId":      dpID,
	}
	return row, fbID, true
}

func mapListRows(st *state, fbID string) []any {
	rows := st.MapList[fbID]
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, row)
	}
	return out
}

func (s *state) setMapList(fbID string, rows map[string]map[string]any) {
	if len(rows) == 0 {
		delete(s.MapList, fbID)
		return
	}
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	list := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		list = append(list, rows[key])
	}
	s.MapList[fbID] = list
}

// UpdateMapList implements update_maplist. Types follow upMaplist:
// 1 rebuild the cache for the home in fbId and return the rows, 2 return the
// cached rows, 3 return the cache TTL (-1 present, -2 absent), 4 clear every
// city cache, 5 inherit (rebuild) the current home's row.
func (s *Service) UpdateMapList(ctx context.Context, accountID string, userID int64, typ int64, fbID, _ string) (any, error) {
	if typ <= 0 {
		typ = 1
	}
	fbID = normalizeFBID(fbID)
	// 类型 2/3 只读缓存, 不走 Update, 避免客户端轮询触发整份角色档重写。
	if typ == 2 || typ == 3 {
		role, err := s.readRole(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		st, err := loadState(role)
		if err != nil {
			return nil, err
		}
		if typ == 2 {
			return mapListRows(st, fbID), nil
		}
		ttl := int64(-2)
		if _, ok := st.MapList[fbID]; ok {
			ttl = -1
		}
		return []any{ttl}, nil
	}
	var result any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		row, homeFB, hasHome := s.mapListRow(role, st)
		switch typ {
		case 1:
			rows := map[string]map[string]any{}
			if hasHome && homeFB == fbID {
				rows[valueString(row["dpId"])] = row
			}
			st.setMapList(fbID, rows)
			st.bumpVer()
			result = mapListRows(st, fbID)
		case 2:
			result = mapListRows(st, fbID)
		case 3:
			ttl := int64(-2)
			if _, ok := st.MapList[fbID]; ok {
				ttl = -1
			}
			result = []any{ttl}
		case 4:
			cleared := false
			for _, key := range cityCacheKeys {
				if _, ok := st.MapList[key]; ok {
					delete(st.MapList, key)
					cleared = true
				}
			}
			if cleared {
				st.bumpVer()
			}
			result = nil
		case 5:
			if hasHome {
				dpID := valueString(row["dpId"])
				for key, rows := range st.MapList {
					kept := rows[:0]
					for _, cached := range rows {
						if valueString(cached["dpId"]) == dpID {
							continue
						}
						kept = append(kept, cached)
					}
					if len(kept) == 0 {
						delete(st.MapList, key)
					} else {
						st.MapList[key] = kept
					}
				}
				key := homeFB
				if key == "" {
					key = fbID
				}
				st.MapList[key] = append(st.MapList[key], row)
				st.bumpVer()
			}
			result = "操作成功"
		default:
			result = nil
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
