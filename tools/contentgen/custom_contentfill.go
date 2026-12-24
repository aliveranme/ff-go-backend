package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func init() {
	customGenerators["contentfill/assets/teacher_goods.json"] = genContentfillTeacherGoods
	customGenerators["contentfill/assets/festival_maps.json"] = genContentfillFestivalMaps
	customGenerators["contentfill/assets/festival_products.json"] = genContentfillFestivalProducts
	customGenerators["contentfill/assets/sect_buildings.json"] = genContentfillSectBuildings
}

func genContentfillTeacherGoods(files map[string][]byte, loader *luaLoader) (any, error) {
	raw, ok := files["php/TeacherShop.php"]
	if !ok {
		return nil, fmt.Errorf("missing official PHP source php/TeacherShop.php")
	}
	text := string(raw)
	keyPos := strings.Index(text, `"goods_conf"`)
	if keyPos < 0 {
		return nil, fmt.Errorf("TeacherShop.php has no goods_conf JSON block")
	}
	start := strings.LastIndex(text[:keyPos], "{")
	if start < 0 {
		return nil, fmt.Errorf("TeacherShop.php goods_conf JSON has no opening brace")
	}
	end := strings.Index(text[start:], "*/")
	if end < 0 {
		return nil, fmt.Errorf("TeacherShop.php goods_conf block is unterminated")
	}
	var config struct {
		GoodsConf   []map[string]any `json:"goods_conf"`
		BaseYuanbao any              `json:"base_yuanbao"`
		GoodsNum    any              `json:"goods_num"`
	}
	block := strings.TrimSpace(text[start : start+end])
	if err := json.Unmarshal([]byte(block), &config); err != nil {
		return nil, fmt.Errorf("decoding TeacherShop.php goods_conf: %w", err)
	}
	shopValue, err := loader.parse("res/script/store/shoplist.lua")
	if err != nil {
		return nil, err
	}
	shop := asMap(asMap(shopValue)["Sheet1"])
	byItem := map[string]map[string]any{}
	for key, rawRow := range shop {
		row := asMap(rawRow)
		itemID := strOf(row["itemId"])
		if itemID == "" {
			continue
		}
		if _, exists := byItem[itemID]; !exists {
			entry := copyRow(row)
			entry["id"] = key
			byItem[itemID] = entry
		}
	}
	goods := make([]any, 0)
	for _, row := range config.GoodsConf {
		if strOf(row["menpai"]) != "normal" {
			continue
		}
		itemID := strOf(row["itemId"])
		shopKey := itemID
		dsc, icon := "", ""
		if shopRow, ok := byItem[itemID]; ok {
			shopKey = strOf(shopRow["id"])
			dsc = strOf(shopRow["dsc"])
			icon = strOf(shopRow["icon"])
		}
		goods = append(goods, map[string]any{
			"itemId": itemID, "shopKey": shopKey, "name": strOf(row["name"]),
			"dsc": dsc, "icon": icon, "price": intOf(row["price"]),
			"rand": intOf(row["rand"]), "menpai": strOf(row["menpai"]),
		})
	}
	return map[string]any{
		"baseYuanbao": intOf(config.BaseYuanbao), "goodsNum": intOf(config.GoodsNum),
		"goods": goods,
	}, nil
}

func genContentfillFestivalMaps(_ map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/challengeMap/mapInfo.lua")
	if err != nil {
		return nil, err
	}
	table := asMap(asMap(value)["map"])
	groups := map[string][]map[string]any{}
	for id, raw := range table {
		row := asMap(raw)
		if intOf(row["type"]) != 2 {
			continue
		}
		section := asList(row["section"])
		if len(section) != 2 {
			continue
		}
		group := strconv.FormatInt(intOf(section[0]), 10)
		groups[group] = append(groups[group], map[string]any{
			"id": id, "index": intOf(section[1]), "daily": intOf(row["daily"]),
			"activity": intOf(row["activity"]),
		})
	}
	out := make(map[string]any, len(groups))
	for group, rows := range groups {
		sort.Slice(rows, func(i, j int) bool { return intOf(rows[i]["index"]) < intOf(rows[j]["index"]) })
		items := make([]any, 0, len(rows))
		for _, row := range rows {
			items = append(items, row)
		}
		out[group] = items
	}
	return out, nil
}

func genContentfillFestivalProducts(files map[string][]byte, _ *luaLoader) (any, error) {
	raw, ok := files["php/SpringFestival.php"]
	if !ok {
		return nil, fmt.Errorf("missing official PHP source php/SpringFestival.php")
	}
	value, err := parsePHPProperty(string(raw), "_money")
	if err != nil {
		return nil, fmt.Errorf("SpringFestival::$_money: %w", err)
	}
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("SpringFestival::$_money is %T, want associative array", value)
	}
	products := make(map[string]any, len(table))
	for key, rawRow := range table {
		products[key] = intOf(asMap(rawRow)["real_price"])
	}
	return products, nil
}
