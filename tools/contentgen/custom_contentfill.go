package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

func init() {
	customGenerators["contentfill/assets/teacher_goods.json"] = genContentfillTeacherGoods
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
