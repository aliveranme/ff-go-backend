package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/luaparse"
)

func init() {
	customGenerators["homeland/assets/land.json"] = genHomelandLand
	customGenerators["homeland/assets/home.json"] = genHomelandHome
	customGenerators["homeland/assets/person.json"] = genHomelandPerson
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

func copyRow(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for key, value := range row {
		out[key] = value
	}
	return out
}

func sortedRowsBy(table map[string]any, field string) []any {
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	sort.Slice(rows, func(i, j int) bool { return strOf(rows[i][field]) < strOf(rows[j][field]) })
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, copyRow(row))
	}
	return out
}

func extractLuaTableLiteral(text string, start int) (string, error) {
	if start >= len(text) || text[start] != '{' {
		return "", fmt.Errorf("expected '{' at %d", start)
	}
	depth := 0
	var quote byte
	escaped := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return text[start : i+1], nil
			}
		}
	}
	return "", fmt.Errorf("unterminated table literal")
}

func extractLuaArrayAssignment(text, variable string) ([]any, error) {
	pattern := regexp.MustCompile(`(?m)\b` + regexp.QuoteMeta(variable) + `\s*=\s*\{`)
	loc := pattern.FindStringIndex(text)
	if loc == nil {
		return nil, fmt.Errorf("assignment %s not found", variable)
	}
	brace := loc[1] - 1
	literal, err := extractLuaTableLiteral(text, brace)
	if err != nil {
		return nil, err
	}
	value, err := luaparse.Parse([]byte("return " + literal))
	if err != nil {
		return nil, err
	}
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("assignment %s is %T, want array", variable, value)
	}
	return items, nil
}

func extractLuaArrayAssignmentInRegion(region, variable string) ([]any, error) {
	pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(variable) + `\s*=\s*\{`)
	matches := pattern.FindAllStringIndex(region, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("assignment %s not found in region", variable)
	}
	for i := len(matches) - 1; i >= 0; i-- {
		literal, err := extractLuaTableLiteral(region, matches[i][1]-1)
		if err != nil {
			return nil, err
		}
		value, err := luaparse.Parse([]byte("return " + literal))
		if err != nil {
			return nil, err
		}
		items, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("assignment %s is %T, want array", variable, value)
		}
		if len(items) > 0 {
			return items, nil
		}
	}
	return []any{}, nil
}

func genHomelandPerson(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	specialValue, err := loader.parse("res/script/others/familyspecial.lua")
	if err != nil {
		return nil, err
	}
	special := asMap(specialValue)
	lives := sortedRowsBy(asMap(special["Life"]), "id")
	traits := sortedRowsBy(asMap(special["trait"]), "id")
	characters := sortedRowsBy(asMap(special["character"]), "id")
	careers := sortedRowsBy(asMap(special["career"]), "charactertype")
	jobs := sortedRowsBy(asMap(fl["人物类型"]), "peopletYpe")
	mobans := sortedRowsBy(asMap(fl["人物模板设计"]), "mobanid")
	menke := sortedRowsBy(asMap(fl["高级门客招募需求"]), "mobanid")

	characterNames := map[string]any{}
	for _, raw := range asMap(special["character"]) {
		row := asMap(raw)
		characterNames[strOf(row["id"])] = strings.TrimSpace(strOf(row["character"]))
	}

	roleUtil, ok := files["src/app/models/HomelandModel/HomelandRoleUtil.lua"]
	if !ok {
		return nil, fmt.Errorf("missing official client file HomelandRoleUtil.lua")
	}
	roleText := string(roleUtil)
	start := strings.Index(roleText, "function HomelandRoleUtil:getCHAJobTypeName")
	if start < 0 {
		return nil, fmt.Errorf("HomelandRoleUtil.lua missing getCHAJobTypeName")
	}
	region := roleText[start:]
	if next := strings.Index(region[len("function"):], "\nfunction "); next >= 0 {
		region = region[:len("function")+next]
	}
	jobNamePattern := regexp.MustCompile(`([a-zA-Z0-9_]+001)\s*=\s*"([^"]+)"`)
	jobNames := map[string]any{}
	for _, match := range jobNamePattern.FindAllStringSubmatch(region, -1) {
		jobNames[match[1]] = match[2]
	}
	if len(jobNames) == 0 {
		return nil, fmt.Errorf("HomelandRoleUtil.lua produced no job names")
	}

	itemTypes := map[string]any{}
	itemsValue, err := loader.parse("res/script/map/mapItemAttr.lua")
	if err != nil {
		return nil, err
	}
	items := asMap(asMap(itemsValue)["Items"])
	for _, id := range []string{"homebw1", "homebw2", "homebw3", "homebw4", "menkecard1"} {
		row := asMap(items[id])
		if row == nil {
			return nil, fmt.Errorf("mapItemAttr Items missing %s", id)
		}
		itemTypes[id] = strOf(row["type"])
	}

	helperRaw, ok := files["src/app/Helper.lua"]
	if !ok {
		return nil, fmt.Errorf("missing official Helper.lua")
	}
	helperText := string(helperRaw)
	surnames, err := extractLuaArrayAssignment(helperText, "xing")
	if err != nil {
		return nil, fmt.Errorf("Helper.lua xing: %w", err)
	}
	male, err := extractLuaArrayAssignment(helperText, "nanMing")
	if err != nil {
		return nil, fmt.Errorf("Helper.lua nanMing: %w", err)
	}
	female, err := extractLuaArrayAssignment(helperText, "nvMing")
	if err != nil {
		return nil, fmt.Errorf("Helper.lua nvMing: %w", err)
	}
	purenRaw, ok := files["src/app/models/HomelandModel/HomelandRoleModel/PuRenModel.lua"]
	if !ok {
		return nil, fmt.Errorf("missing official PuRenModel.lua")
	}
	purenText := string(purenRaw)
	purenStart := strings.Index(purenText, "function PuRenModel:getNamebySex")
	if purenStart < 0 {
		return nil, fmt.Errorf("PuRenModel.lua missing getNamebySex")
	}
	purenRegion := purenText[purenStart:]
	if next := strings.Index(purenRegion[len("function"):], "\nfunction "); next >= 0 {
		purenRegion = purenRegion[:len("function")+next]
	}
	purenA, err := extractLuaArrayAssignmentInRegion(purenRegion, "A")
	if err != nil {
		return nil, err
	}
	purenB, err := extractLuaArrayAssignmentInRegion(purenRegion, "B")
	if err != nil {
		return nil, err
	}
	purenC, err := extractLuaArrayAssignmentInRegion(purenRegion, "C")
	if err != nil {
		return nil, err
	}
	purenD, err := extractLuaArrayAssignmentInRegion(purenRegion, "D")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"careers": careers, "characterNames": characterNames, "characters": characters,
		"itemTypes": itemTypes, "jobNames": jobNames, "jobs": jobs, "lives": lives,
		"menkeDemands": menke, "mobans": mobans,
		"names": map[string]any{
			"female": female, "male": male, "surnames": surnames,
			"purenFemaleNames": purenD, "purenFemaleSurnames": purenC,
			"purenMaleNames": purenB, "purenMaleSurnames": purenA,
		},
		"traits": traits,
	}, nil
}
