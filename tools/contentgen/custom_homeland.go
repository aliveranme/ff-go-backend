package main

import (
	"sort"
	"strings"
)

func init() {
	customGenerators["homeland/assets/land.json"] = genHomelandLand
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
