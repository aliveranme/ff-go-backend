package main

import (
	"fmt"
	"sort"
)

func init() {
	customGenerators["social/assets/titles.json"] = genSocialTitles
	customGenerators["social/assets/gifts.json"] = genSocialGifts
	customGenerators["social/assets/npcs.json"] = genSocialNPCs
	customGenerators["miscextra/assets/families.json"] = genMiscextraFamilies
	customGenerators["miscextra/assets/challenge_tasks.json"] = genMiscextraChallengeTasks
	customGenerators["miscextra/assets/recharge.json"] = genMiscextraRecharge
	customGenerators["miscextra/assets/yashi_gifts.json"] = genMiscextraYashiGifts
	customGenerators["miscextra/assets/goods_map.json"] = genMiscextraGoodsMap
}

func genSocialTitles(_ map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/roleTitle/shengwangtouxian.lua")
	if err != nil {
		return nil, err
	}
	sheet := asMap(asMap(value)["Sheet1"])
	rows := make([]map[string]any, 0)
	for _, raw := range sheet {
		row := asMap(raw)
		if intOf(row["rank"]) != 0 {
			continue
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if n, m := intOf(rows[i]["shengwang"]), intOf(rows[j]["shengwang"]); n != m {
			return n < m
		}
		return strOf(rows[i]["title"]) < strOf(rows[j]["title"])
	})
	titles := make([]any, 0, len(rows))
	for _, row := range rows {
		titles = append(titles, map[string]any{
			"family": strOf(row["family"]), "shengwang": intOf(row["shengwang"]),
			"title": strOf(row["title"]),
		})
	}
	return map[string]any{"titles": titles}, nil
}

func genSocialGifts(_ map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/others/fgTemplate.lua")
	if err != nil {
		return nil, err
	}
	moban := asMap(asMap(value)["moban"])
	families := make(map[string]any, len(moban))
	giftSet := map[string]struct{}{}
	for _, raw := range moban {
		row := asMap(raw)
		family := strOf(row["family"])
		if family == "" {
			continue
		}
		gifts := make([]any, 0, 4)
		for _, field := range []string{"item1", "item2", "item3", "item4"} {
			gift := strOf(row[field])
			if gift == "" {
				continue
			}
			gifts = append(gifts, gift)
			giftSet[gift] = struct{}{}
		}
		families[family] = gifts
	}
	giftList := make([]string, 0, len(giftSet))
	for gift := range giftSet {
		giftList = append(giftList, gift)
	}
	sort.Strings(giftList)
	gifts := make([]any, 0, len(giftList))
	for _, gift := range giftList {
		gifts = append(gifts, gift)
	}
	return map[string]any{"families": families, "gifts": gifts}, nil
}

func genSocialNPCs(_ map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/others/bfrw.lua")
	if err != nil {
		return nil, err
	}
	table := asMap(asMap(value)["npc生成表"])
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	sort.Slice(rows, func(i, j int) bool { return strOf(rows[i]["id"]) < strOf(rows[j]["id"]) })
	npcs := make([]any, 0, len(rows))
	for _, row := range rows {
		level := intOf(row["lv"])
		if level == 0 {
			// Missing or formula-driven lv values (e.g. math.min(...)) share
			// the snapshot's default level 120.
			level = 120
		}
		npcs = append(npcs, map[string]any{
			"id": strOf(row["id"]), "lv": level, "name": strOf(row["name"]), "sex": strOf(row["sex"]),
			// 官方 bfrw.lua 只给 age；looks 在客户端生成同门时按 80 容貌基线展示。
			"looks": int64(80), "age": intOf(row["age"]),
		})
	}
	return map[string]any{"npcs": npcs}, nil
}

func genMiscextraFamilies(files map[string][]byte, _ *luaLoader) (any, error) {
	raw, err := backendJSON(files, "family/family.json")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0)
	for _, rawRow := range asMap(asMap(raw)["familys"]) {
		rows = append(rows, asMap(rawRow))
	}
	sort.Slice(rows, func(i, j int) bool { return strOf(rows[i]["id"]) < strOf(rows[j]["id"]) })
	families := make([]any, 0, len(rows))
	for _, row := range rows {
		families = append(families, map[string]any{"id": strOf(row["id"]), "name": strOf(row["name"])})
	}
	return map[string]any{"families": families}, nil
}

func genMiscextraChallengeTasks(files map[string][]byte, _ *luaLoader) (any, error) {
	hd, err := backendSheet(files, "activity/challengetaskHD.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	hdRows := make([]map[string]any, 0, len(hd))
	for _, raw := range hd {
		hdRows = append(hdRows, asMap(raw))
	}
	sort.Slice(hdRows, func(i, j int) bool { return intOf(hdRows[i]["id"]) < intOf(hdRows[j]["id"]) })
	activities := make([]any, 0, len(hdRows))
	for _, row := range hdRows {
		activities = append(activities, map[string]any{
			"id": intOf(row["id"]), "actId": strOf(row["act_id"]),
			"start": row["act_start"], "end": row["act_end"], "taskList": row["task_list"],
		})
	}
	pz, err := backendSheet(files, "activity/challengetaskPZ.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	pzRows := make([]map[string]any, 0, len(pz))
	for _, raw := range pz {
		pzRows = append(pzRows, asMap(raw))
	}
	sort.Slice(pzRows, func(i, j int) bool { return intOf(pzRows[i]["id"]) < intOf(pzRows[j]["id"]) })
	tasks := make([]any, 0, len(pzRows))
	for _, row := range pzRows {
		tasks = append(tasks, map[string]any{
			"id": intOf(row["id"]), "title": strOf(row["tasktitle"]), "desc": strOf(row["taskdesc"]),
			"rewards": row["rewards"], "condition": row["condition"],
		})
	}
	tj, err := backendSheet(files, "activity/challengetaskTJ.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	tjRows := make([]map[string]any, 0, len(tj))
	for _, raw := range tj {
		tjRows = append(tjRows, asMap(raw))
	}
	sort.Slice(tjRows, func(i, j int) bool { return intOf(tjRows[i]["id"]) < intOf(tjRows[j]["id"]) })
	conditions := make([]any, 0, len(tjRows))
	for _, row := range tjRows {
		conditions = append(conditions, map[string]any{
			"id": intOf(row["id"]), "text": strOf(row["conditiontext"]),
			"fbid": row["fbid"], "times": intOf(row["times"]),
		})
	}
	return map[string]any{"activities": activities, "tasks": tasks, "conditions": conditions}, nil
}

func genMiscextraRecharge(files map[string][]byte, _ *luaLoader) (any, error) {
	giftTable, err := backendSheet(files, "activity/DailyPayGift.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	giftRows := make([]map[string]any, 0, len(giftTable))
	for _, raw := range giftTable {
		giftRows = append(giftRows, asMap(raw))
	}
	sort.Slice(giftRows, func(i, j int) bool { return intOf(giftRows[i]["giftid"]) < intOf(giftRows[j]["giftid"]) })
	giftList := make([]any, 0, len(giftRows))
	for _, row := range giftRows {
		giftList = append(giftList, map[string]any{
			"giftId": intOf(row["giftid"]), "giftName": strOf(row["giftname"]),
			"giftIcon": strOf(row["gifticon"]), "giftType": intOf(row["type"]),
			"ridList": row["giftgoods"],
		})
	}
	goodsTable, err := backendSheet(files, "activity/DailyPayGoods.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	goodsList := make(map[string]any, len(goodsTable))
	for key, raw := range goodsTable {
		row := asMap(raw)
		goodsList[key] = map[string]any{
			"goodsId": strOf(row["goods"]), "num": intOf(row["number"]), "weight": intOf(row["weight"]),
		}
	}
	configTable, err := backendSheet(files, "activity/DailyPayConfig.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	configRows := make([]map[string]any, 0, len(configTable))
	for _, raw := range configTable {
		configRows = append(configRows, asMap(raw))
	}
	sort.Slice(configRows, func(i, j int) bool { return intOf(configRows[i]["id"]) < intOf(configRows[j]["id"]) })
	tiers := make([]any, 0, len(configRows))
	for _, row := range configRows {
		tiers = append(tiers, map[string]any{
			"id": intOf(row["id"]), "needMoney": intOf(row["money"]), "gift": row["gift"],
		})
	}
	return map[string]any{"giftList": giftList, "goodsList": goodsList, "tiers": tiers}, nil
}

func genMiscextraYashiGifts(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendSheet(files, "activity/Monthlycardysgift.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	sort.Slice(rows, func(i, j int) bool { return intOf(rows[i]["giftId"]) < intOf(rows[j]["giftId"]) })
	if len(rows) < 3 {
		return nil, fmt.Errorf("Monthlycardysgift has %d rows, want at least 3", len(rows))
	}
	gifts := make([]any, 0, 3)
	for _, row := range rows[:3] {
		gifts = append(gifts, map[string]any{
			"id": intOf(row["giftId"]), "goodsId": strOf(row["goodsId"]), "cost": intOf(row["moneyNumber"]),
		})
	}
	return map[string]any{"gifts": gifts}, nil
}

func genMiscextraGoodsMap(files map[string][]byte, loader *luaLoader) (any, error) {
	shopValue, err := loader.parse("res/script/store/shoplist.lua")
	if err != nil {
		return nil, err
	}
	shop := asMap(asMap(shopValue)["Sheet1"])
	officialShop, err := backendSheet(files, "activity/shoplist.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	add := func(id string) {
		if id != "" {
			keys[id] = true
		}
	}
	pz, err := backendSheet(files, "activity/challengetaskPZ.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	for _, raw := range pz {
		for _, rawReward := range asList(asMap(raw)["rewards"]) {
			pair := asList(rawReward)
			if len(pair) > 0 {
				add(strOf(pair[0]))
			}
		}
	}
	dailyGoods, err := backendSheet(files, "activity/DailyPayGoods.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	for _, raw := range dailyGoods {
		add(strOf(asMap(raw)["goods"]))
	}
	monthly, err := backendSheet(files, "activity/Monthlycardysgift.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	monthlyRows := make([]map[string]any, 0, len(monthly))
	for _, raw := range monthly {
		monthlyRows = append(monthlyRows, asMap(raw))
	}
	sort.Slice(monthlyRows, func(i, j int) bool { return intOf(monthlyRows[i]["giftId"]) < intOf(monthlyRows[j]["giftId"]) })
	for _, row := range monthlyRows[:3] {
		add(strOf(row["goodsId"]))
	}
	// YaShiBenefit:getNingShenDanInfo() client constant (mirrored by
	// miscextra/state.go yashiNingshenGoods).
	add("400002")
	goods := make(map[string]any)
	for key := range keys {
		row := asMap(shop[key])
		if len(row) == 0 || len(asMap(officialShop[key])) == 0 {
			continue
		}
		goods[key] = map[string]any{
			"itemId": strOf(row["itemId"]), "itype": intOf(row["itype"]), "name": strOf(row["name"]),
		}
	}
	return map[string]any{"goods": goods}, nil
}
