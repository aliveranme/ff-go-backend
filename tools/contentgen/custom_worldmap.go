package main

import (
	"sort"
	"strings"
)

// Shared official client table loaders for worldmap and homeland.

func familyList(loader *luaLoader) (map[string]any, error) {
	value, err := loader.parse("res/script/others/familylist.lua")
	if err != nil {
		return nil, err
	}
	return asMap(value), nil
}

func familyType(loader *luaLoader) (map[string]any, error) {
	value, err := loader.parse("res/script/others/familytype.lua")
	if err != nil {
		return nil, err
	}
	return asMap(value), nil
}

func genWorldFurniture(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, raw := range asMap(fl["家具"]) {
		row := asMap(raw)
		out[strOf(row["jjId"])] = map[string]any{
			"itype": intOf(row["itype"]), "name": strOf(row["name"]),
			"special": strOf(row["special"]) == "Y",
		}
	}
	return out, nil
}

func genWorldRooms(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, tableName := range []string{"普通房间", "特殊房屋"} {
		for _, raw := range asMap(fl[tableName]) {
			row := asMap(raw)
			name := strOf(row["name"])
			if name == "" {
				name = strOf(row["roomname"])
			}
			roomdsc := strOf(row["roomdsc"])
			desc := strOf(row["desc"])
			if roomdsc == "" {
				roomdsc = desc
			}
			out[strOf(row["roomid"])] = map[string]any{
				"desc": desc, "furniturelimit": intOf(row["furniturelimit"]),
				"name": name, "neizhiitem": strOf(row["neizhiitem"]),
				"roomdsc": roomdsc, "roomname": strOf(row["roomname"]), "roomtype": strOf(row["roomtype"]),
			}
		}
	}
	return out, nil
}

func genWorldJobs(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, raw := range asMap(fl["人物类型"]) {
		row := asMap(raw)
		out[strOf(row["peopletYpe"])] = strOf(row["roomtyPe"])
	}
	return out, nil
}

func genWorldDeeds(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, raw := range asMap(fl["房契模板"]) {
		row := asMap(raw)
		typedsc := strings.ReplaceAll(strOf(row["typedsc"]), "\r\n", "\n")
		out[strOf(row["fqId"])] = map[string]any{
			"hxId": strOf(row["hxId"]), "levelcost": intOf(row["levelcost"]),
			"levelid": strOf(row["levelid"]), "name": strOf(row["name"]),
			"typedsc": typedsc,
		}
	}
	return out, nil
}

var houseDirections = []string{"up", "down", "left", "right", "leftUp", "rightUp", "leftDown", "rightDown"}

// buildHouseLayout turns one familytype[hxId] table into the room/link layout
// shared by worldmap and homeland snapshots.
func buildHouseLayout(fl, ft map[string]any, hx string) (any, error) {
	special := map[string]string{}
	for _, raw := range asMap(fl["特殊房屋"]) {
		row := asMap(raw)
		name := strings.TrimSpace(strOf(row["roomname"]))
		if name == "" {
			name = strings.TrimSpace(strOf(row["name"]))
		}
		special[name] = strOf(row["roomid"])
	}
	rooms := make([]any, 0)
	for _, raw := range asMap(ft[hx]) {
		row := asMap(raw)
		fj := strOf(row["roomId"])
		if fj == "" {
			fj = strOf(row["id"])
		}
		name := strOf(row["name"])
		roomType := strOf(row["roomType"])
		if roomType == "" {
			trimmed := strings.TrimSpace(name)
			roomType = special[trimmed]
			if roomType == "" && trimmed == "饰品室" {
				roomType = special["饰品房"]
			}
		}
		room := map[string]any{"fjId": fj, "name": name, "roomType": roomType}
		for _, dir := range houseDirections {
			if link := strOf(row[dir]); link != "" {
				room[dir] = link
			}
		}
		rooms = append(rooms, room)
	}
	sort.Slice(rooms, func(i, j int) bool {
		return strOf(asMap(rooms[i])["fjId"]) < strOf(asMap(rooms[j])["fjId"])
	})
	return map[string]any{"hxId": hx, "rooms": rooms}, nil
}

func genWorldHouses(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	ft, err := familyType(loader)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for hx := range ft {
		if hx == "户型总览" {
			continue
		}
		layout, err := buildHouseLayout(fl, ft, hx)
		if err != nil {
			return nil, err
		}
		out[hx] = layout
	}
	return out, nil
}

func genHomelandHouses(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	ft, err := familyType(loader)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, raw := range asMap(fl["房契模板"]) {
		row := asMap(raw)
		fqID := strOf(row["fqId"])
		layout, err := buildHouseLayout(fl, ft, strOf(row["hxId"]))
		if err != nil {
			return nil, err
		}
		out[fqID] = layout
	}
	return out, nil
}

func init() {
	customGenerators["worldmap/assets/furniture.json"] = genWorldFurniture
	customGenerators["worldmap/assets/rooms.json"] = genWorldRooms
	customGenerators["worldmap/assets/jobs.json"] = genWorldJobs
	customGenerators["worldmap/assets/deeds.json"] = genWorldDeeds
	customGenerators["worldmap/assets/houses.json"] = genWorldHouses
	customGenerators["homeland/assets/houses.json"] = genHomelandHouses
}
