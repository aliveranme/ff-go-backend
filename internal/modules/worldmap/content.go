package worldmap

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

// The embedded tables are derived from the client's own Lua resources. They are
// not a copy of the homeland asset bundle: houses.json holds the eleven
// distinct 户型 layouts (the 152 fqIds share them, so it is keyed by hxId);
// rooms/furniture/jobs/deeds keep only the fields this package reads, trimmed
// from familylist.lua and 房契模板. fuben.json lists the fbId values of the
// shipped tbl_fuben rows (57), because getCommonFuben rejects an unknown id.
//
//go:embed assets/houses.json assets/rooms.json assets/furniture.json assets/jobs.json assets/deeds.json assets/fuben.json
var assetsFS embed.FS

// HouseRoom is one room of a house layout.
type HouseRoom struct {
	FjID     string
	Name     string
	RoomType string
	Links    map[string]string
}

// Link returns one direction of the layout ("up"/"down"/"left"/"right" and
// the diagonal variants).
func (r HouseRoom) Link(name string) string {
	if r.Links == nil {
		return ""
	}
	return r.Links[name]
}

// HouseLayout is the exact room set of one fqId.
type HouseLayout struct {
	HxID  string
	Rooms []HouseRoom
}

// RoomInfo is the subset of 普通房间/特殊房屋 this package needs.
type RoomInfo struct {
	Name           string `json:"name"`
	RoomName       string `json:"roomname"`
	RoomDSC        string `json:"roomdsc"`
	Desc           string `json:"desc"`
	FurnitureLimit int64  `json:"furniturelimit"`
	NeizhiItem     string `json:"neizhiitem"`
	RoomType       string `json:"roomtype"`
}

// DisplayName mirrors Room::DisplayName for the two client tables.
func (r RoomInfo) DisplayName() string {
	if strings.TrimSpace(r.RoomName) != "" {
		return strings.TrimSpace(r.RoomName)
	}
	return strings.TrimSpace(r.Name)
}

// DSC mirrors the room description the official insert copies to tbl_map_room.
func (r RoomInfo) DSC() string {
	if strings.TrimSpace(r.RoomDSC) != "" {
		return strings.TrimSpace(r.RoomDSC)
	}
	return strings.TrimSpace(r.Desc)
}

// FurnitureInfo is the displayed name/type of one familylist 家具 row.
type FurnitureInfo struct {
	Name    string `json:"name"`
	IType   int64  `json:"itype"`
	Special bool   `json:"special"`
}

// Deed is the subset of 房契模板 used by upgrade_user_map.
type Deed struct {
	Name      string `json:"name"`
	HxID      string `json:"hxId"`
	LevelCost int64  `json:"levelcost"`
	LevelID   string `json:"levelid"`
	TypeDSC   string `json:"typedsc"`
}

// Land is the subset of 房屋地皮 used by the map list and dirMark.
type Land struct {
	FBID     string `json:"fbId"`
	DPRoomID string `json:"dpRoomId"`
	DirMark  int64  `json:"dirMark"`
}

// Content is the immutable client-table snapshot.
type Content struct {
	houses    map[string]HouseLayout
	rooms     map[string]RoomInfo
	furniture map[string]FurnitureInfo
	jobs      map[string]string
	deeds     map[string]Deed
	fuben     map[string]struct{}
}

type houseFileRoom struct {
	FjID      string `json:"fjId"`
	Name      string `json:"name"`
	RoomType  string `json:"roomType"`
	Up        string `json:"up"`
	Down      string `json:"down"`
	Left      string `json:"left"`
	Right     string `json:"right"`
	LeftUp    string `json:"leftUp"`
	RightUp   string `json:"rightUp"`
	LeftDown  string `json:"leftDown"`
	RightDown string `json:"rightDown"`
}

type houseFileLayout struct {
	HxID  string          `json:"hxId"`
	Rooms []houseFileRoom `json:"rooms"`
}

func (r houseFileRoom) links() map[string]string {
	out := map[string]string{}
	for name, value := range map[string]string{
		"up": r.Up, "down": r.Down, "left": r.Left, "right": r.Right,
		"leftUp": r.LeftUp, "rightUp": r.RightUp,
		"leftDown": r.LeftDown, "rightDown": r.RightDown,
	} {
		if value = strings.TrimSpace(value); value != "" {
			out[name] = value
		}
	}
	return out
}

func loadContent() (*Content, error) {
	content := &Content{
		houses:    map[string]HouseLayout{},
		rooms:     map[string]RoomInfo{},
		furniture: map[string]FurnitureInfo{},
		jobs:      map[string]string{},
		deeds:     map[string]Deed{},
		fuben:     map[string]struct{}{},
	}

	var houses map[string]houseFileLayout
	if err := decodeAsset("houses.json", &houses); err != nil {
		return nil, err
	}
	for fqID, layout := range houses {
		rooms := make([]HouseRoom, 0, len(layout.Rooms))
		for _, room := range layout.Rooms {
			rooms = append(rooms, HouseRoom{
				FjID: room.FjID, Name: room.Name, RoomType: room.RoomType,
				Links: room.links(),
			})
		}
		content.houses[fqID] = HouseLayout{HxID: layout.HxID, Rooms: rooms}
	}
	if err := decodeAsset("rooms.json", &content.rooms); err != nil {
		return nil, err
	}
	if err := decodeAsset("furniture.json", &content.furniture); err != nil {
		return nil, err
	}
	if err := decodeAsset("jobs.json", &content.jobs); err != nil {
		return nil, err
	}
	if err := decodeAsset("deeds.json", &content.deeds); err != nil {
		return nil, err
	}
	var fuben []string
	if err := decodeAsset("fuben.json", &fuben); err != nil {
		return nil, err
	}
	for _, id := range fuben {
		content.fuben[strings.TrimSpace(id)] = struct{}{}
	}
	return content, nil
}

func decodeAsset(name string, dst any) error {
	raw, err := assetsFS.ReadFile("assets/" + name)
	if err != nil {
		return fmt.Errorf("worldmap: reading %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("worldmap: decoding %s: %w", name, err)
	}
	return nil
}

// House returns the room layout of one fqId. The client table keys the layout
// by 户型 (hxId); all fqIds of one huxing share it.
func (c *Content) House(fqID string) (HouseLayout, bool) {
	deed, ok := c.Deed(fqID)
	if !ok {
		return HouseLayout{}, false
	}
	row, ok := c.houses[strings.TrimSpace(deed.HxID)]
	return row, ok
}

// Room returns one 普通房间/特殊房屋 row.
func (c *Content) Room(roomType string) (RoomInfo, bool) {
	row, ok := c.rooms[strings.TrimSpace(roomType)]
	return row, ok
}

// Furniture returns one familylist 家具 row.
func (c *Content) Furniture(jjID string) (FurnitureInfo, bool) {
	row, ok := c.furniture[strings.TrimSpace(jjID)]
	return row, ok
}

// JobRoom is 人物类型.roomtyPe: the room a servant of this job occupies.
func (c *Content) JobRoom(job string) string {
	return c.jobs[strings.TrimSpace(job)]
}

// Deed returns one 房契模板 row.
func (c *Content) Deed(fqID string) (Deed, bool) {
	row, ok := c.deeds[strings.TrimSpace(fqID)]
	return row, ok
}

// cityFB is the 房屋地皮 city-prefix → 公共副本 mapping of the client table
// (yangzhou/changan/suzhou/xiangyang). Every shipped dpId belongs to one of
// them; dirMark/dpRoomId are per-plot and are not stored in this build, so the
// map view reports the official fbId and a zero rotation.
var cityFB = map[string]string{
	"yangzhou":  "fb10",
	"suzhou":    "fb15",
	"xiangyang": "fb20",
	"changan":   "fb25",
}

// Land returns the 公共副本 of one plot from its city prefix.
func (c *Content) Land(dpID string) (Land, bool) {
	dpID = strings.TrimSpace(dpID)
	prefix := strings.TrimRight(dpID, "0123456789")
	fbID, ok := cityFB[prefix]
	if !ok {
		return Land{}, false
	}
	return Land{FBID: fbID}, true
}

// ValidFuben reports whether tbl_fuben contains fbId.
func (c *Content) ValidFuben(fbID string) bool {
	_, ok := c.fuben[strings.TrimSpace(fbID)]
	return ok
}

// BuiltinItems is 特殊房屋.neizhiitem: the initial furniture of a room.
func (c *Content) BuiltinItems(roomType string) []string {
	row, ok := c.Room(roomType)
	if !ok {
		return nil
	}
	raw := strings.TrimSpace(row.NeizhiItem)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// RoomLimit is familylist furniturelimit with the official fallback of four.
func (c *Content) RoomLimit(roomType string) int64 {
	if row, ok := c.Room(roomType); ok && row.FurnitureLimit > 0 {
		return row.FurnitureLimit
	}
	return 4
}

// RoomIType mirrors tbl_map_room.itype: 1 for 特殊房屋 (tsfangjian*), 0 for
// 普通房间 (ptfangjian*).
func RoomIType(roomType string) int64 {
	if strings.HasPrefix(strings.TrimSpace(roomType), "ts") {
		return 1
	}
	return 0
}

// markNumbers is HomelandBase::convertMark: address letters become the numbers
// the client uses to place the house on its map.
func markNumbers(mark string) []int64 {
	out := make([]int64, 0, len(mark))
	for i := range len(mark) {
		if mark[i] < 'a' {
			continue
		}
		out = append(out, int64(mark[i]-'a')+1)
	}
	return out
}
