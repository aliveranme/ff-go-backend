package main

import (
	"fmt"
	"regexp"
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

var fubenInsertPattern = regexp.MustCompile("(?s)INSERT INTO `tbl_fuben`\\s*\\(([^)]*)\\)\\s*VALUES\\s*\\(")

// parseTblFubenRows extracts every tbl_fuben INSERT seed row as column -> raw
// string value, using column names from each INSERT's column list.
func parseTblFubenRows(files map[string][]byte) ([]map[string]string, error) {
	raw, ok := files["sql/tbl_fuben_data.sql"]
	if !ok {
		return nil, fmt.Errorf("missing SQL seed sql/tbl_fuben_data.sql")
	}
	sqlText := string(raw)
	rows := make([]map[string]string, 0)
	for _, match := range fubenInsertPattern.FindAllStringSubmatchIndex(sqlText, -1) {
		columns := splitSQLLabels(sqlText[match[2]:match[3]])
		fields, err := parseSQLTuple(sqlText, match[1])
		if err != nil {
			return nil, err
		}
		if len(fields) != len(columns) {
			return nil, fmt.Errorf("tbl_fuben row has %d fields, want %d columns", len(fields), len(columns))
		}
		row := make(map[string]string, len(columns))
		for i, column := range columns {
			row[column] = unquoteSQL(fields[i])
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("no tbl_fuben rows found")
	}
	return rows, nil
}

// genWorldFuben extracts the fbId column from every tbl_fuben INSERT seed row.
func genWorldFuben(files map[string][]byte, _ *luaLoader) (any, error) {
	rows, err := parseTblFubenRows(files)
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	for _, row := range rows {
		fbID := row["fbId"]
		if fbID == "" {
			return nil, fmt.Errorf("tbl_fuben row has empty fbId")
		}
		seen[fbID] = struct{}{}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	return out, nil
}

func splitSQLLabels(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		out = append(out, strings.Trim(strings.TrimSpace(part), "`"))
	}
	return out
}

func parseSQLTuple(sqlText string, start int) ([]string, error) {
	fields := make([]string, 0)
	var current strings.Builder
	inQuote := false
	depth := 0
	for i := start; i < len(sqlText); i++ {
		ch := sqlText[i]
		if inQuote {
			if ch == '\\' && i+1 < len(sqlText) {
				current.WriteByte(ch)
				i++
				current.WriteByte(sqlText[i])
				continue
			}
			if ch == '\'' {
				if i+1 < len(sqlText) && sqlText[i+1] == '\'' {
					current.WriteString("''")
					i++
					continue
				}
				inQuote = false
				continue
			}
			current.WriteByte(ch)
			continue
		}
		switch ch {
		case '\'':
			inQuote = true
		case '(':
			depth++
			current.WriteByte(ch)
		case ')':
			if depth == 0 {
				fields = append(fields, strings.TrimSpace(current.String()))
				return fields, nil
			}
			depth--
			current.WriteByte(ch)
		case ',':
			if depth == 0 {
				fields = append(fields, strings.TrimSpace(current.String()))
				current.Reset()
				continue
			}
			current.WriteByte(ch)
		default:
			current.WriteByte(ch)
		}
	}
	return nil, fmt.Errorf("unterminated SQL tuple")
}

func unquoteSQL(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		value = value[1 : len(value)-1]
		value = strings.ReplaceAll(value, "''", "'")
	}
	return value
}

func init() {
	customGenerators["worldmap/assets/furniture.json"] = genWorldFurniture
	customGenerators["worldmap/assets/fuben.json"] = genWorldFuben
	customGenerators["worldmap/assets/rooms.json"] = genWorldRooms
	customGenerators["worldmap/assets/jobs.json"] = genWorldJobs
	customGenerators["worldmap/assets/deeds.json"] = genWorldDeeds
	customGenerators["worldmap/assets/houses.json"] = genWorldHouses
	customGenerators["homeland/assets/houses.json"] = genHomelandHouses
}
