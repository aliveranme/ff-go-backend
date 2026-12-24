package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	festivalColorPattern  = regexp.MustCompile(`(HIG|HIY|HIB|HIM|HIR|HIC|HIW|CYN|YEL|BLU|GRN|NOR|RED|WHT|DWT|GLD|MAG)`)
	roleTitleConstPattern = regexp.MustCompile(`(?m)YouLi_([A-Za-z0-9_]+)\s*=\s*"(\d+)"`)
	weekTitlePattern      = regexp.MustCompile(`(?m)\["([A-Za-z0-9_]+)"\]\s*=\s*\{\s*id\s*=\s*RoleTitleConst\.SpecialBasicTitleId\.([A-Za-z0-9_]+)`)
)

func genFestivalLua(files map[string][]byte, loader *luaLoader) (any, error) {
	dragonBoatTable, err := loader.parse("res/script/others/dragonBoat.lua")
	if err != nil {
		return nil, err
	}
	dragonBoat := asMap(dragonBoatTable)

	boatsRaw := asMap(dragonBoat["船只信息"])
	boats := make([]any, 0, len(boatsRaw))
	for _, key := range sortedStringKeys(boatsRaw) {
		row := asMap(boatsRaw[key])
		boats = append(boats, map[string]any{"far": intOf(row["far"])})
	}

	menpaiRaw := asMap(dragonBoat["门派信息"])
	menpai := make([]any, 0, len(menpaiRaw))
	for _, key := range sortedStringKeys(menpaiRaw) {
		row := asMap(menpaiRaw[key])
		menpai = append(menpai, map[string]any{
			"name":   stripFestivalColorCodes(strOf(row["name"])),
			"noname": strOf(row["noname"]),
		})
	}

	goodluckTable, err := loader.parse("res/script/others/goodluck.lua")
	if err != nil {
		return nil, err
	}
	goodluckRaw := asMap(asMap(goodluckTable)["Sheet1"])
	goodluck := make([]any, 0, len(goodluckRaw))
	for _, key := range sortedNumericKeys(goodluckRaw) {
		row := asMap(goodluckRaw[key])
		goodluck = append(goodluck, map[string]any{
			"coin": intOf(row["coin"]), "id": intOf(row["id"]), "itemid": strOf(row["itemid"]),
			"limit": intOf(row["limit"]), "name": strOf(row["name"]), "num": intOf(row["num"]),
		})
	}

	weekActivityTable, err := loader.parse("res/script/others/weekactivity.lua")
	if err != nil {
		return nil, err
	}
	weekRows := asMap(asMap(weekActivityTable)["activity"])
	weeks := make([]any, 0, len(weekRows))
	for _, key := range sortedStringKeys(weekRows) {
		row := asMap(weekRows[key])
		id := strOf(row["id"])
		weeks = append(weeks, map[string]any{
			"endValidTime": strOf(row["endValidTime"]), "id": id, "key": id,
			"launchId": row["launchId"], "startValidTime": strOf(row["startValidTime"]),
		})
	}

	titleConfTable, err := loader.parse("res/script/roleTitle/newRoleTitleConf.lua")
	if err != nil {
		return nil, err
	}
	titleRows := asMap(asMap(titleConfTable)["1"])
	weekNames := map[string]any{}
	for _, raw := range titleRows {
		row := asMap(raw)
		if intOf(row["type"]) != 20 {
			continue
		}
		weekNames[strOf(row["id"])] = strOf(row["text"])
	}
	roleTitleRaw, ok := files["src/app/models/role/titleSystem/RoleTitleConst.lua"]
	if !ok {
		return nil, fmt.Errorf("missing client RoleTitleConst.lua")
	}
	symbolIDs := map[string]string{}
	for _, match := range roleTitleConstPattern.FindAllStringSubmatch(string(roleTitleRaw), -1) {
		symbolIDs["YouLi_"+match[1]] = match[2]
	}
	calendarRaw, ok := files["src/app/models/Action/ActivityCalendarUtils.lua"]
	if !ok {
		return nil, fmt.Errorf("missing client ActivityCalendarUtils.lua")
	}
	for _, match := range weekTitlePattern.FindAllStringSubmatch(string(calendarRaw), -1) {
		id, ok := symbolIDs[match[2]]
		if !ok {
			return nil, fmt.Errorf("unknown title symbol %s", match[2])
		}
		text, ok := weekNames[id]
		if !ok {
			return nil, fmt.Errorf("missing title text for id %s", id)
		}
		weekNames[match[1]] = text
	}
	return map[string]any{
		"boats": boats, "goodluck": goodluck, "menpai": menpai,
		"weekNames": weekNames, "weeks": weeks,
	}, nil
}

func sortedStringKeys(table map[string]any) []string {
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedNumericKeys(table map[string]any) []string {
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ai, bi := intOf(keys[i]), intOf(keys[j])
		if ai != bi {
			return ai < bi
		}
		return strings.Compare(keys[i], keys[j]) < 0
	})
	return keys
}

func stripFestivalColorCodes(text string) string {
	return festivalColorPattern.ReplaceAllString(text, "")
}
