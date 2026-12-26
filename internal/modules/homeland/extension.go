package homeland

import (
	"context"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// enlargeRoomPrice is UserMapConstans.enlargeRoomPrice: 银票 per new room.
const enlargeRoomPrice int64 = 800

var roomDirections = map[string]string{
	"up": "down", "down": "up", "left": "right", "right": "left",
	"leftUp": "rightDown", "leftDown": "rightUp",
	"rightDown": "leftUp", "rightUp": "leftDown",
}

// ExtensionRoom persists rooms created by UserMap:submitEnlargeRoomInfo.
// The client only sends assumed prices; the server charges rows*800 and
// validates parent/child links atomically with the yinpiao debit.
func (s *Service) ExtensionRoom(ctx context.Context, accountID string, userID int64, mid string, attr []map[string]any, upload [][]string, ver string) (map[string]any, error) {
	mid = strings.TrimSpace(mid)
	if mid == "" || len(upload) == 0 {
		return nil, failf(1, "没有任何改动！")
	}
	now := s.nowUnix()
	replay := requestReplayKey("extension_room", mid, attr, upload, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		resolvedMid := resolveMid(role, mid)
		if !s.ownsHome(role, resolvedMid) {
			return failf(1, "副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if len(attr) != len(upload) {
			return failf(1, "扩建房间数据不完整。")
		}
		home := st.home(resolvedMid)
		existing := map[string]HouseRoom{}
		for _, room := range s.houseRooms(role, st, resolvedMid) {
			existing[room.FjID] = room
		}
		newRooms := map[string]map[string]any{}
		for _, row := range attr {
			fjID := strings.TrimSpace(valueString(row["fjId"]))
			_, exists := existing[fjID]
			if fjID == "" || exists || newRooms[fjID] != nil {
				return failf(1, "扩建房间编号无效或重复。")
			}
			// 已删除的房间行仍留在 home.Rooms 里; 复用其编号不会清掉
			// IsDeleted, 客户端看不到花银票扩建出来的房间。
			if _, reused := home.Rooms[fjID]; reused {
				return failf(1, "扩建房间编号无效或重复。")
			}
			roomType := firstNonEmpty(valueString(row["roomid"]), valueString(row["roomType"]))
			if roomType == "" {
				roomType = "tsfangjian001"
			}
			if _, ok := s.content.RoomByID(roomType); !ok {
				return failf(1, "扩建房间类型无效。")
			}
			rowCopy := make(map[string]any, len(row)+1)
			for k, v := range row {
				rowCopy[k] = v
			}
			rowCopy["roomType"] = roomType
			newRooms[fjID] = rowCopy
		}
		if len(newRooms) != len(upload) {
			return failf(1, "扩建房间编号无效或重复。")
		}
		usedDirs := map[string]struct{}{}
		seenChild := map[string]struct{}{}
		links := make([][3]string, 0, len(upload))
		for _, row := range upload {
			if len(row) < 3 {
				return failf(1, "扩建连接数据不完整。")
			}
			parent, direction, child := strings.TrimSpace(row[0]), strings.TrimSpace(row[1]), strings.TrimSpace(row[2])
			inverse, ok := roomDirections[direction]
			if !ok || parent == "" || child == "" {
				return failf(1, "该方向已有房间，请重新选择扩建位置。")
			}
			parentRoom, parentOK := existing[parent]
			if !parentOK {
				return failf(1, "扩建连接无效。")
			}
			if _, exceeds := usedDirs[parent+"|"+direction]; exceeds {
				return failf(1, "该方向已有房间，请重新选择扩建位置。")
			}
			if _, dup := seenChild[child]; dup {
				return failf(1, "扩建房间编号无效或重复。")
			}
			if _, isNew := newRooms[child]; !isNew {
				return failf(1, "扩建连接无效。")
			}
			// Existing layout links and previously persisted extension links
			// must not be overwritten.
			if strings.TrimSpace(parentRoom.Link(direction)) != "" {
				return failf(1, "该方向已有房间，请重新选择扩建位置。")
			}
			if stateParent := st.home(resolvedMid).Rooms[parent]; stateParent != nil {
				if strings.TrimSpace(stateParent.Link[direction]) != "" {
					return failf(1, "该方向已有房间，请重新选择扩建位置。")
				}
			}
			if got := strings.TrimSpace(valueString(newRooms[child][inverse])); got != "" && got != parent {
				return failf(1, "扩建房间的连接不一致。")
			}
			usedDirs[parent+"|"+direction] = struct{}{}
			seenChild[child] = struct{}{}
			links = append(links, [3]string{parent, direction, child})
		}

		cost := int64(len(links)) * enlargeRoomPrice
		if role.Currency("yinpiao") < cost {
			return failf(1, "银票不足，扩建需要%d银票。", cost)
		}
		if err := spendRoleCurrency(role, "yinpiao", cost); err != nil {
			return err
		}
		for _, row := range attr {
			fjID := strings.TrimSpace(valueString(row["fjId"]))
			roomType := firstNonEmpty(valueString(row["roomid"]), valueString(row["roomType"]))
			if roomType == "" {
				roomType = "tsfangjian001"
			}
			tpl, _ := s.content.RoomByID(roomType)
			room := home.room(fjID)
			room.RoomType = roomType
			room.RoomID = roomType
			room.Ext = 1
			room.RoomName = firstNonEmpty(valueString(row["name"]), valueString(row["roomname"]), tpl.DisplayName(), "新房间")
			room.RoomDSC = firstNonEmpty(valueString(row["roomdsc"]), valueString(row["desc"]), valueString(row["dsc"]), defaultString(tpl.RoomDSC, tpl.Desc))
			room.Desc = room.RoomDSC
			room.DSC = room.RoomDSC
			room.FurnitureLimit = int64At(row, "furniturelimit", defaultInt64(tpl.FurnitureLimit, 4))
			if room.Link == nil {
				room.Link = map[string]string{}
			}
			for _, direction := range roomDirections {
				if v := strings.TrimSpace(valueString(row[direction])); v != "" {
					room.Link[direction] = v
				}
			}
			if room.Attrs == nil {
				room.Attrs = map[string]any{}
			}
			room.Attrs["roomType"] = roomType
			room.Attrs["roomid"] = roomType
			room.Attrs["roomname"] = room.RoomName
			room.Attrs["roomdsc"] = room.RoomDSC
			room.Attrs["furniturelimit"] = room.FurnitureLimit
		}
		for _, link := range links {
			parent, direction, child := link[0], link[1], link[2]
			childRoom := home.room(child)
			if childRoom.Link == nil {
				childRoom.Link = map[string]string{}
			}
			childRoom.Link[roomDirections[direction]] = parent
			parentRoom := home.room(parent)
			if parentRoom.Link == nil {
				parentRoom.Link = map[string]string{}
			}
			parentRoom.Link[direction] = child
		}
		// 官方 Room::extensionRoom 成功后按新房间数重算管家忠诚上限。
		st.GuanjiaLimit = int64(len(s.houseRooms(role, st, resolvedMid))) * 80
		stateVer := st.bumpVer()
		result = map[string]any{"remove_point": cost, "ver": stateVer}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}
