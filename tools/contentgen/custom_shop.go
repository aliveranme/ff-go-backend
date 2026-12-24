package main

import (
	"fmt"
	"sort"
)

func init() {
	customGenerators["shop/assets/sect_exchange.json"] = genShopSectExchange
	customGenerators["shop/assets/merit_store.json"] = genShopMeritStore
	customGenerators["shop/assets/prestige_goods.json"] = genShopPrestigeGoods
	customGenerators["shop/assets/storage_boxes.json"] = genShopStorageBoxes
}

func backendFamilyTable(files map[string][]byte, file string) (map[string]any, error) {
	raw, err := backendJSON(files, file)
	if err != nil {
		return nil, err
	}
	outer, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object", file)
	}
	table, ok := outer["1"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s has no [1] table", file)
	}
	return table, nil
}

func genShopSectExchange(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendFamilyTable(files, "family/exchangeStoreConfig.json")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(table[key])
		entries = append(entries, map[string]any{
			"id": strOf(row["commodity"]), "goods": row["resource"], "cost": row["donate"],
			"stock": intOf(row["inventory"]), "unlockText": strOf(row["unlockConditionText"]),
			"unlock": row["unlockCondition"],
		})
	}
	return map[string]any{"entries": entries}, nil
}

func genShopMeritStore(files map[string][]byte, _ *luaLoader) (any, error) {
	config, err := backendFamilyTable(files, "family/meritStoreConfig.json")
	if err != nil {
		return nil, err
	}
	shelfConfig, err := backendFamilyTable(files, "family/goodsShelfConfig.json")
	if err != nil {
		return nil, err
	}
	tiers := make(map[string]any, len(config))
	referenced := map[string]bool{}
	for key, raw := range config {
		row := asMap(raw)
		tiers[key] = map[string]any{
			"refresh": intOf(row["refresh"]), "purchaseCount": intOf(row["purchasecount"]),
			"quantity": row["quantity"],
		}
		for _, pairValue := range asList(row["quantity"]) {
			pair := asList(pairValue)
			if len(pair) > 0 {
				referenced[strOf(pair[0])] = true
			}
		}
	}
	goodsRows := make(map[string]any)
	for _, raw := range shelfConfig {
		row := asMap(raw)
		shelf := strOf(row["goodsshelf"])
		if !referenced[shelf] {
			continue
		}
		items := asList(row["Items"])
		if len(items) < 2 {
			return nil, fmt.Errorf("goodsShelfConfig %s has malformed Items", strOf(row["commodity"]))
		}
		goodsRows[strOf(row["commodity"])] = map[string]any{
			"itemId": strOf(items[0]), "quantity": intOf(items[1]),
			"stock": intOf(row["inventory"]), "price": intOf(row["reputation"]),
			"shelf": shelf, "thresholdText": strOf(row["thresholdtext"]), "threshold": row["threshold"],
		}
	}
	return map[string]any{"tiers": tiers, "goods": goodsRows}, nil
}

func genShopPrestigeGoods(files map[string][]byte, _ *luaLoader) (any, error) {
	shelfConfig, err := backendFamilyTable(files, "family/goodsShelfConfig.json")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0)
	for _, raw := range shelfConfig {
		row := asMap(raw)
		if strOf(row["goodsshelf"]) == "0" {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return intOf(rows[i]["commodity"]) < intOf(rows[j]["commodity"])
	})
	goods := make([]any, 0, len(rows))
	for _, row := range rows {
		items := asList(row["Items"])
		if len(items) < 2 {
			return nil, fmt.Errorf("goodsShelfConfig %s has malformed Items", strOf(row["commodity"]))
		}
		goods = append(goods, map[string]any{
			"id": strOf(row["commodity"]), "itemId": strOf(items[0]), "quantity": intOf(items[1]),
			"stock": intOf(row["inventory"]), "price": intOf(row["reputation"]),
			"thresholdText": strOf(row["thresholdtext"]),
		})
	}
	return map[string]any{"goods": goods}, nil
}

func genShopStorageBoxes(files map[string][]byte, loader *luaLoader) (any, error) {
	fl, err := familyList(loader)
	if err != nil {
		return nil, err
	}
	rows := asMap(fl["储物箱"])
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	boxes := make([]any, 0, len(keys))
	for _, key := range keys {
		boxes = append(boxes, copyRow(asMap(rows[key])))
	}
	return map[string]any{"boxes": boxes}, nil
}
