package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// 本文件补齐 660eca7 新增的官方商店快照生成器。
// 数据源均来自官方基线：热更新 res/script/store/*.lua、
// template/src/game-server-109/.../res/store/*.json 与 family/*.json、
// 客户端 bookSkills/skill/Items 等表。不得改写为手工快照。

func init() {
	customGenerators["shop/assets/merchant_config.json"] = genShopMerchantConfig
	customGenerators["shop/assets/merchant_shelves.json"] = genShopMerchantShelves
	customGenerators["shop/assets/merchant_goods.json"] = genShopMerchantGoods
	customGenerators["shop/assets/shop_item_aliases.json"] = genShopShopItemAliases
	customGenerators["shop/assets/sect_sales_npcs.json"] = genShopSectSalesNpcs
	customGenerators["shop/assets/prestige_items.json"] = genShopPrestigeItems
	customGenerators["shop/assets/devote_items.json"] = genShopDevoteItems
}

func luaSheet(loader *luaLoader, path string) (map[string]any, error) {
	value, err := loader.parse(path)
	if err != nil {
		return nil, err
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object", path)
	}
	sheet, ok := root["Sheet1"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s has no Sheet1 table", path)
	}
	return sheet, nil
}

func stringItems(value any) []any {
	out := make([]any, 0)
	for _, item := range asList(value) {
		out = append(out, strOf(item))
	}
	return out
}

func intOfList(value any) []any {
	out := make([]any, 0)
	for _, item := range asList(value) {
		out = append(out, intOf(item))
	}
	return out
}

// mixedList 保留 refresh_type 里官方混排的字符串（如 "yuanbao"）和数值。
func mixedList(value any) []any {
	out := make([]any, 0)
	for _, item := range asList(value) {
		if text, ok := item.(string); ok {
			out = append(out, text)
			continue
		}
		out = append(out, intOf(item))
	}
	return out
}

func genShopMerchantConfig(_ map[string][]byte, loader *luaLoader) (any, error) {
	cfg, err := luaSheet(loader, "res/script/store/storeConfig.lua")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(cfg))
	for key := range cfg {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	merchants := make(map[string]any, len(keys))
	for _, key := range keys {
		row := asMap(cfg[key])
		groups := make([]any, 0)
		for _, group := range asList(row["goodsshelf"]) {
			groups = append(groups, stringItems(group))
		}
		merchants[key] = map[string]any{
			"id":               strOf(row["id"]),
			"location":         stringItems(row["location"]),
			"shelf_groups":     groups,
			"display_currency": stringItems(row["displaycurrency"]),
			"sell":             intOf(row["sell"]),
			"bag_type":         strOf(row["Backpacktype"]),
			"shownums":         intOf(row["shownums"]),
			"inventory_reset":  intOfList(row["inventoryreset"]),
			"shelf_rotation":   intOfList(row["shelfrotation"]),
			"refresh_type":     mixedList(row["Refreshtype"]),
			"refresh_time":     intOfList(row["Refreshtime"]),
			"refresh_recall":   intOf(row["refreshrecall"]),
			"merchant_type":    strOf(row["merchanttype"]),
		}
	}
	return map[string]any{"merchants": merchants}, nil
}

func genShopMerchantShelves(files map[string][]byte, _ *luaLoader) (any, error) {
	raw, err := backendJSON(files, "store/goodsShelfConfig.json")
	if err != nil {
		return nil, err
	}
	table := asMap(asMap(raw)["Sheet1"])
	shelves := map[string][]map[string]any{}
	for _, value := range table {
		row := asMap(value)
		limit := asList(row["purchaselimitation"])
		limitType, limitCount := int64(0), int64(0)
		if len(limit) > 0 {
			limitType = intOf(limit[0])
		}
		if len(limit) > 1 {
			limitCount = intOf(limit[1])
		}
		shelf := strOf(row["goodsshelf"])
		shelves[shelf] = append(shelves[shelf], map[string]any{
			"store_id":    strOf(row["id"]),
			"goods_id":    strOf(row["goodsID"]),
			"currency":    strOf(row["buycurrencytype"]),
			"price":       intOf(row["buyingprice"]),
			"quantity":    intOf(row["purchasequantity"]),
			"stock":       intOf(row["repertory"]),
			"weight":      intOf(row["weight"]),
			"reset":       intOf(row["reset"]),
			"recall":      intOf(row["recall"]),
			"limit_type":  limitType,
			"limit_count": limitCount,
		})
	}
	out := make(map[string]any, len(shelves))
	for shelf, rows := range shelves {
		sort.Slice(rows, func(i, j int) bool {
			return intOf(rows[i]["store_id"]) < intOf(rows[j]["store_id"])
		})
		list := make([]any, 0, len(rows))
		for _, row := range rows {
			list = append(list, row)
		}
		out[shelf] = list
	}
	return map[string]any{"shelves": out}, nil
}

func genShopMerchantGoods(files map[string][]byte, loader *luaLoader) (any, error) {
	raw, err := backendJSON(files, "store/goodsShelfConfig.json")
	if err != nil {
		return nil, err
	}
	shelves := asMap(asMap(raw)["Sheet1"])
	referenced := map[string]bool{}
	for _, value := range shelves {
		referenced[strOf(asMap(value)["goodsID"])] = true
	}
	shoplist, err := luaSheet(loader, "res/script/store/shoplist.lua")
	if err != nil {
		return nil, err
	}
	goods := make(map[string]any, len(referenced))
	for id := range referenced {
		row, ok := shoplist[id]
		if !ok {
			return nil, fmt.Errorf("merchant goods %s missing from shoplist.lua", id)
		}
		item := asMap(row)
		goods[id] = map[string]any{
			"itemId": strOf(item["itemId"]),
			"name":   strOf(item["name"]),
			"icon":   strOf(item["icon"]),
			"itype":  intOf(item["itype"]),
			"dsc":    strOf(item["dsc"]),
		}
	}
	return map[string]any{"goods": goods}, nil
}

func genShopShopItemAliases(_ map[string][]byte, loader *luaLoader) (any, error) {
	shoplist, err := luaSheet(loader, "res/script/store/shoplist.lua")
	if err != nil {
		return nil, err
	}
	aliases := make(map[string]any, len(shoplist))
	for id, value := range shoplist {
		aliases[id] = strOf(asMap(value)["itemId"])
	}
	return map[string]any{
		"source":  "official store/shoplist.lua Sheet1 id->itemId aliases",
		"aliases": aliases,
	}, nil
}

type familyMap struct {
	id   string
	name string
	mid  string
}

// familyMaps 用官方 family.json 的中文名匹配 mapInfo.lua 的 mapType=4 门派地图。
func familyMaps(files map[string][]byte, loader *luaLoader) ([]familyMap, map[string]string, error) {
	raw, err := backendJSON(files, "family/family.json")
	if err != nil {
		return nil, nil, err
	}
	families := asMap(asMap(raw)["familys"])
	infoValue, err := loader.parse("res/script/newmap/map/mapInfo.lua")
	if err != nil {
		return nil, nil, err
	}
	byName := map[string]string{}
	for _, rawEntry := range asList(infoValue) {
		entry := asMap(rawEntry)
		if id := strOf(entry["id"]); id != "" {
			byName[strOf(entry["name"])] = id
		}
	}
	// 少林派在官方地图表中的名称是「少林寺」，是同一门派的展示别名。
	aliases := map[string]string{"少林派": "少林寺"}
	keys := make([]string, 0, len(families))
	for key := range families {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]familyMap, 0, len(keys))
	nameToID := map[string]string{}
	for _, id := range keys {
		name := strOf(asMap(families[id])["name"])
		nameToID[name] = id
		mapName := name
		if alias, ok := aliases[name]; ok {
			mapName = alias
		}
		if mid, ok := byName[mapName]; ok {
			out = append(out, familyMap{id: id, name: name, mid: mid})
		}
	}
	return out, nameToID, nil
}

func mapUnits(loader *luaLoader, mid string) (map[string]bool, error) {
	value, err := loader.parse("res/script/newmap/map/maps/" + mid + ".lua")
	if err != nil {
		return nil, err
	}
	units := map[string]bool{}
	for _, rawRoom := range asList(asMap(value)["roomList"]) {
		for key, unit := range asMap(rawRoom) {
			if strings.HasPrefix(key, "unit") {
				units[strOf(unit)] = true
			}
		}
	}
	return units, nil
}

func findUnit(units map[string]bool, match func(string) bool) (string, error) {
	found := make([]string, 0, 1)
	for unit := range units {
		if match(unit) {
			found = append(found, unit)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("expected one matching unit, got %v", found)
	}
	return found[0], nil
}

func genShopSectSalesNpcs(files map[string][]byte, loader *luaLoader) (any, error) {
	families, _, err := familyMaps(files, loader)
	if err != nil {
		return nil, err
	}
	npcByFamily := map[string]any{}
	for _, family := range families {
		units, err := mapUnits(loader, family.mid)
		if err != nil {
			return nil, err
		}
		npc, err := findUnit(units, func(unit string) bool {
			return strings.HasPrefix(unit, "22") && strings.HasSuffix(unit, "cynpc")
		})
		if err != nil {
			return nil, fmt.Errorf("family %s: %w", family.id, err)
		}
		npcByFamily[family.id] = npc
	}
	// 散人/归隐共用一个门派页面商人（官方 storeConfig 22sanrencynpc）。
	sc, err := luaSheet(loader, "res/script/store/storeConfig.lua")
	if err != nil {
		return nil, err
	}
	if _, ok := sc["22sanrencynpc"]; !ok {
		return nil, fmt.Errorf("22sanrencynpc missing from storeConfig.lua")
	}
	npcByFamily["youxia"] = "22sanrencynpc"
	npcByFamily["seclusion"] = "22sanrencynpc"
	return map[string]any{
		"source":        "official storeConfig 22*cynpc by family map",
		"npc_by_family": npcByFamily,
	}, nil
}

func genShopPrestigeItems(files map[string][]byte, loader *luaLoader) (any, error) {
	families, _, err := familyMaps(files, loader)
	if err != nil {
		return nil, err
	}
	raw, err := backendJSON(files, "family/goodsShelfConfig.json")
	if err != nil {
		return nil, err
	}
	table := asMap(asMap(raw)["1"])
	shoplist, err := luaSheet(loader, "res/script/store/shoplist.lua")
	if err != nil {
		return nil, err
	}
	byFamily := map[string][]map[string]any{}
	for _, value := range table {
		row := asMap(value)
		if intOf(row["goodsshelf"]) != 0 {
			continue
		}
		items := asList(row["Items"])
		if len(items) < 2 {
			return nil, fmt.Errorf("prestige shelf %s has malformed Items", strOf(row["commodity"]))
		}
		goodsID := strOf(items[0])
		good, ok := shoplist[goodsID]
		if !ok {
			return nil, fmt.Errorf("prestige item %s missing from shoplist.lua", goodsID)
		}
		itemID := strOf(asMap(good)["itemId"])
		familyID := ""
		for _, family := range families {
			if strings.HasPrefix(itemID, family.id) {
				familyID = family.id
				break
			}
		}
		if familyID == "" {
			continue
		}
		thresholds := asList(row["threshold"])
		threshold := int64(0)
		if len(thresholds) > 0 {
			pair := asList(thresholds[0])
			if len(pair) > 1 {
				threshold = intOf(pair[1])
			}
		}
		goodMap := asMap(good)
		byFamily[familyID] = append(byFamily[familyID], map[string]any{
			"shelf_id":      strOf(row["commodity"]),
			"goods_id":      goodsID,
			"itemId":        itemID,
			"name":          strOf(goodMap["name"]),
			"icon":          strOf(goodMap["icon"]),
			"itype":         intOf(goodMap["itype"]),
			"dsc":           strOf(goodMap["dsc"]),
			"price":         intOf(row["reputation"]),
			"stock":         intOf(row["inventory"]),
			"quantity":      intOf(items[1]),
			"threshold":     threshold,
			"thresholdText": strOf(row["thresholdtext"]),
		})
	}
	out := map[string]any{}
	for _, family := range families {
		rows := byFamily[family.id]
		if len(rows) == 0 {
			continue
		}
		sort.Slice(rows, func(i, j int) bool {
			return intOf(rows[i]["shelf_id"]) < intOf(rows[j]["shelf_id"])
		})
		units, err := mapUnits(loader, family.mid)
		if err != nil {
			return nil, err
		}
		npc, err := findUnit(units, func(unit string) bool {
			return strings.HasPrefix(unit, "shengwang")
		})
		if err != nil {
			return nil, fmt.Errorf("family %s prestige npc: %w", family.id, err)
		}
		list := make([]any, 0, len(rows))
		for _, row := range rows {
			list = append(list, row)
		}
		out[family.id] = map[string]any{"npc_id": npc, "items": list}
	}
	return map[string]any{"families": out}, nil
}

func genShopDevoteItems(_ map[string][]byte, loader *luaLoader) (any, error) {
	itemsValue, err := loader.parse("res/script/map/mapItemAttr/Items.lua")
	if err != nil {
		return nil, err
	}
	skillsValue, err := loader.parse("res/script/skill/skill.lua")
	if err != nil {
		return nil, err
	}
	booksValue, err := loader.parse("res/script/book/bookSkills.lua")
	if err != nil {
		return nil, err
	}
	skills := asMap(asMap(skillsValue)["skills"])
	books := asMap(booksValue)
	owner := map[string][]string{}
	for _, tableName := range []string{"activeZhao", "skills"} {
		for skillID, rawRow := range asMap(books[tableName]) {
			row := asMap(rawRow)
			for i := 1; i <= 5; i++ {
				page := strOf(row["pageName"+strconv.Itoa(i)])
				if page != "" {
					owner[page] = append(owner[page], skillID)
				}
			}
		}
	}
	strongByPrice := map[int64]int64{500: 1, 750: 2, 1000: 3, 1500: 4}
	items := map[string]any{}
	for id, rawItem := range asMap(itemsValue) {
		item := asMap(rawItem)
		if strOf(item["type"]) != "秘籍残页" {
			continue
		}
		families := make([]any, 0, 1)
		seen := map[string]bool{}
		for _, skillID := range owner[id] {
			skill := asMap(skills[skillID])
			familyID := strings.Split(strOf(skill["familyId"]), "#")[0]
			if familyID == "" || strOf(skill["familyList"]) == "逍遥" {
				familyID = "youxia"
			}
			if !seen[familyID] {
				seen[familyID] = true
				families = append(families, familyID)
			}
		}
		if len(families) == 0 {
			families = append(families, "youxia")
		}
		price := intOf(item["buyPrice"])
		strong, ok := strongByPrice[price]
		if !ok {
			return nil, fmt.Errorf("devote item %s has unexpected buyPrice %d", id, price)
		}
		items[id] = map[string]any{
			"itemId":   id,
			"name":     strOf(item["name"]),
			"dsc":      strOf(item["dsc"]),
			"icon":     strOf(item["icon"]),
			"price":    price,
			"sale":     intOf(item["salePrice"]),
			"unit":     strOf(item["priceUnit"]),
			"families": families,
			"strong":   strong,
		}
	}
	return map[string]any{
		"source": "official baseline: script/book/bookSkills.lua + skill/skill.lua + family/family.lua + map/mapItemAttr/Items.lua",
		"items":  items,
	}, nil
}
