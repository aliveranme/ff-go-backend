package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	sectMaterialLimitPattern    = regexp.MustCompile(`建筑材料储存上限到(\d+)个`)
	sectMaterialOverridePattern = regexp.MustCompile(`储存上限增加(\d+)个`)
	phpMaterialKeyPattern       = regexp.MustCompile(`accumulation_name\s*=\s*'([^']+)'`)
	phpMaterialNamePattern      = regexp.MustCompile(`currency_name\s*=\s*'([^']+)'`)
)

func genContentfillSectBuildings(files map[string][]byte, _ *luaLoader) (any, error) {
	rowsTable, err := backendFamilyTable(files, "family/sectBuildInfo.json")
	if err != nil {
		return nil, err
	}
	byBuilding := map[string][]map[string]any{}
	allRows := make([]map[string]any, 0, len(rowsTable))
	for _, raw := range rowsTable {
		row := asMap(raw)
		allRows = append(allRows, row)
		bid := strOf(row["buildingid"])
		byBuilding[bid] = append(byBuilding[bid], row)
	}
	buildingIDs := make([]string, 0, len(byBuilding))
	for bid := range byBuilding {
		buildingIDs = append(buildingIDs, bid)
	}
	sort.Slice(buildingIDs, func(i, j int) bool { return intOf(buildingIDs[i]) < intOf(buildingIDs[j]) })
	buildings := make([]any, 0, len(buildingIDs))
	for _, bid := range buildingIDs {
		rows := byBuilding[bid]
		sort.Slice(rows, func(i, j int) bool { return intOf(rows[i]["buildlv"]) < intOf(rows[j]["buildlv"]) })
		name := strOf(rows[0]["buildname"])
		levels := make([]any, 0, len(rows))
		for _, row := range rows {
			effectIDs := make([]any, 0)
			if rawEffects, ok := row["effectid"].([]any); ok {
				for _, id := range rawEffects {
					effectIDs = append(effectIDs, strOf(id))
				}
			}
			levels = append(levels, map[string]any{
				"effectIds": effectIDs,
				"level":     intOf(row["buildlv"]),
				"maxExp":    intOf(row["maxupresources"]),
			})
		}
		buildings = append(buildings, map[string]any{"id": bid, "levels": levels, "name": name})
	}

	limitsByLevel := map[int64]int64{}
	for _, row := range allRows {
		for _, match := range sectMaterialLimitPattern.FindAllStringSubmatch(strOf(row["effecttext"]), -1) {
			limitsByLevel[intOf(row["buildlv"])] = intOf(match[1])
		}
	}
	levels := make([]int64, 0, len(limitsByLevel))
	for level := range limitsByLevel {
		levels = append(levels, level)
	}
	sort.Slice(levels, func(i, j int) bool { return levels[i] < levels[j] })
	materialLimits := make([]any, 0, len(levels))
	for _, level := range levels {
		materialLimits = append(materialLimits, map[string]any{"level": level, "limit": limitsByLevel[level]})
	}

	materialNames := map[string]any{}
	materialOverrides := map[string]any{}
	for _, letter := range []string{"A", "B", "C", "D", "E", "F"} {
		raw, ok := files["php/Bmaterials"+letter+".php"]
		if !ok {
			return nil, fmt.Errorf("missing official PHP source php/Bmaterials%s.php", letter)
		}
		text := string(raw)
		keyMatch := phpMaterialKeyPattern.FindStringSubmatch(text)
		nameMatch := phpMaterialNamePattern.FindStringSubmatch(text)
		if len(keyMatch) < 2 || len(nameMatch) < 2 {
			return nil, fmt.Errorf("Bmaterials%s.php lacks accumulation_name/currency_name", letter)
		}
		key, name := keyMatch[1], nameMatch[1]
		materialNames[key] = name
		for _, row := range allRows {
			effectText := strOf(row["effecttext"])
			if !strings.Contains(effectText, name) {
				continue
			}
			if match := sectMaterialOverridePattern.FindStringSubmatch(effectText); len(match) >= 2 {
				value := intOf(match[1])
				if current, ok := materialOverrides[key]; !ok || intOf(current) < value {
					materialOverrides[key] = value
				}
			}
		}
	}
	return map[string]any{
		"buildings": buildings, "materialLimits": materialLimits,
		"materialNames": materialNames, "materialOverrides": materialOverrides,
	}, nil
}
