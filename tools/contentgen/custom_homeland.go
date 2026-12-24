package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

func init() {
	customGenerators["homeland/assets/land.json"] = genHomelandLand
	customGenerators["homeland/assets/home.json"] = genHomelandHome
}

func normCRLF(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func pickRow(row map[string]any, fields []string) map[string]any {
	out := make(map[string]any, len(fields))
	for _, field := range fields {
		value, ok := row[field]
		if !ok {
			value = nil
		}
		if text, ok := value.(string); ok {
			value = normCRLF(text)
		}
		out[field] = value
	}
	return out
}

func genHomelandLand(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	deedFields := []string{"cost", "fqId", "hxId", "level", "levelcost", "levelid", "levelloyal", "levelup", "name", "randomweight", "roomid", "roomlist", "roomnum", "typedsc"}
	deedRows := asMap(fl["房契模板"])
	deedKeys := make([]string, 0, len(deedRows))
	for key := range deedRows {
		deedKeys = append(deedKeys, key)
	}
	sort.Slice(deedKeys, func(i, j int) bool {
		return strOf(asMap(deedRows[deedKeys[i]])["fqId"]) < strOf(asMap(deedRows[deedKeys[j]])["fqId"])
	})
	deeds := make([]any, 0, len(deedKeys))
	for _, key := range deedKeys {
		deeds = append(deeds, pickRow(asMap(deedRows[key]), deedFields))
	}
	landRows := asMap(fl["房屋地皮"])
	landKeys := make([]string, 0, len(landRows))
	for key := range landRows {
		landKeys = append(landKeys, key)
	}
	sort.Slice(landKeys, func(i, j int) bool {
		return strOf(asMap(landRows[landKeys[i]])["dpId"]) < strOf(asMap(landRows[landKeys[j]])["dpId"])
	})
	lands := make([]any, 0, len(landKeys))
	for _, key := range landKeys {
		lands = append(lands, pickRow(asMap(landRows[key]), []string{"color", "cost", "dirMark", "dpId", "dpRoomId", "dsc", "fbId", "name", "place", "roomdsc", "startprice"}))
	}

	mapRoomValue, err := loader.parse("res/script/map/mapRoom.lua")
	if err != nil {
		return nil, err
	}
	mapRoom := asMap(mapRoomValue)
	villages := map[string]any{}
	for _, fb := range []string{"fb206", "fb207", "fb208", "fb209"} {
		rows := make([]map[string]any, 0)
		for _, raw := range asMap(mapRoom[fb]) {
			row := asMap(raw)
			dpRoomID := strOf(row["dpRoomId"])
			if dpRoomID == "" {
				continue
			}
			rows = append(rows, map[string]any{
				"dpRoomId": dpRoomID, "dsc": normCRLF(strOf(row["dsc"])),
				"fbname": strOf(row["fbname"]), "name": strOf(row["name"]),
				"roomId": strOf(row["id"]),
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			return strOf(rows[i]["roomId"]) < strOf(rows[j]["roomId"])
		})
		list := make([]any, 0, len(rows))
		for index, row := range rows {
			row["loc_sort"] = int64(index + 1)
			list = append(list, row)
		}
		villages[fb] = list
	}
	return map[string]any{"deeds": deeds, "lands": lands, "villages": villages}, nil
}

var furnitureTypePattern = regexp.MustCompile(`\[(\d+)\]\s*=\s*"([^"]+)"`)

func genHomelandHome(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	// Couplets sorted by id.
	coupletRows := asMap(fl["对联"])
	coupletKeys := make([]string, 0, len(coupletRows))
	for key := range coupletRows {
		coupletKeys = append(coupletKeys, key)
	}
	sort.Slice(coupletKeys, func(i, j int) bool {
		return strOf(asMap(coupletRows[coupletKeys[i]])["id"]) < strOf(asMap(coupletRows[coupletKeys[j]])["id"])
	})
	couplets := make([]any, 0, len(coupletKeys))
	for _, key := range coupletKeys {
		couplets = append(couplets, pickRow(asMap(coupletRows[key]), []string{"cost", "doordsc", "dsc", "id", "roomdsc"}))
	}
	// Doors sorted by doorid.
	doorRows := asMap(fl["大门信息"])
	doorKeys := make([]string, 0, len(doorRows))
	for key := range doorRows {
		doorKeys = append(doorKeys, key)
	}
	sort.Slice(doorKeys, func(i, j int) bool {
		return strOf(asMap(doorRows[doorKeys[i]])["doorid"]) < strOf(asMap(doorRows[doorKeys[j]])["doorid"])
	})
	doors := make([]any, 0, len(doorKeys))
	for _, key := range doorKeys {
		doors = append(doors, pickRow(asMap(doorRows[key]), []string{"doorcost", "doordsc", "doorid", "doorname", "doorroomdsc"}))
	}
	// Furniture sorted by jjId.
	furnitureRows := asMap(fl["家具"])
	furnitureKeys := make([]string, 0, len(furnitureRows))
	for key := range furnitureRows {
		furnitureKeys = append(furnitureKeys, key)
	}
	sort.Slice(furnitureKeys, func(i, j int) bool {
		return strOf(asMap(furnitureRows[furnitureKeys[i]])["jjId"]) < strOf(asMap(furnitureRows[furnitureKeys[j]])["jjId"])
	})
	furniture := make([]any, 0, len(furnitureKeys))
	furnitureFields := []string{"dsc", "fangzhitext", "grade", "itype", "jjId", "name", "price", "shouqi", "shouqitext", "special", "takelimit", "useName", "usedsc", "usepossible"}
	for _, key := range furnitureKeys {
		furniture = append(furniture, pickRow(asMap(furnitureRows[key]), furnitureFields))
	}
	// Furniture type labels from the exact client model file.
	modelSource, ok := files["src/app/models/HomelandModel/FurnitureModel/FurnitureModel.lua"]
	if !ok {
		return nil, fmt.Errorf("missing official client model FurnitureModel.lua")
	}
	modelText := string(modelSource)
	start := strings.Index(modelText, "function FurnitureModel:getItypeCN")
	if start < 0 {
		return nil, fmt.Errorf("FurnitureModel.lua missing getItypeCN")
	}
	end := strings.Index(modelText[start:], "return CN")
	if end < 0 {
		return nil, fmt.Errorf("FurnitureModel.lua getItypeCN has no return CN")
	}
	block := modelText[start : start+end]
	itypes := map[string]any{}
	for _, match := range furnitureTypePattern.FindAllStringSubmatch(block, -1) {
		itypes[match[1]] = match[2]
	}
	if len(itypes) == 0 {
		return nil, fmt.Errorf("FurnitureModel.lua produced no furniture type labels")
	}
	// Rooms merged from 普通房间 + 特殊房屋; special admit comes from 特殊房间类型.
	admits := map[string]int64{}
	for _, raw := range asMap(fl["特殊房间类型"]) {
		row := asMap(raw)
		admits[strOf(row["roomtype"])] = intOf(row["admit"])
	}
	roomFields := []string{"desc", "flimit", "furniturelimit", "name", "neizhiitem", "roomdsc", "roomid", "roomname", "roomtype", "upgrade1", "upgrade2", "upgradecost"}
	roomsByID := map[string]map[string]any{}
	for _, tableName := range []string{"普通房间", "特殊房屋"} {
		for _, raw := range asMap(fl[tableName]) {
			row := asMap(raw)
			picked := pickRow(row, roomFields)
			name := strOf(row["name"])
			if name == "" {
				name = strOf(row["roomname"])
			}
			roomdsc := strOf(row["roomdsc"])
			if roomdsc == "" {
				roomdsc = strOf(row["desc"])
			}
			values := map[string]any{
				"admit": int64(0), "desc": row["desc"], "flimit": row["flimit"],
				"furniturelimit": intOf(row["furniturelimit"]), "name": name,
				"neizhiitem": picked["neizhiitem"], "roomdsc": roomdsc,
				"roomid": strOf(row["roomid"]), "roomname": picked["roomname"],
				"roomtype": picked["roomtype"], "upgrade1": picked["upgrade1"],
				"upgrade2": picked["upgrade2"], "upgradecost": picked["upgradecost"],
			}
			if tableName == "特殊房屋" {
				values["admit"] = admits[strOf(row["roomtype"])]
			}
			roomsByID[strOf(row["roomid"])] = values
		}
	}
	roomKeys := make([]string, 0, len(roomsByID))
	for key := range roomsByID {
		roomKeys = append(roomKeys, key)
	}
	sort.Strings(roomKeys)
	rooms := make([]any, 0, len(roomKeys))
	for _, key := range roomKeys {
		rooms = append(rooms, roomsByID[key])
	}
	return map[string]any{
		"couplets": couplets, "doors": doors, "furniture": furniture,
		"itypes": itypes, "rooms": rooms,
	}, nil
}
