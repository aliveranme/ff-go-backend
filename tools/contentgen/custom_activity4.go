package main

import "fmt"

var currencyOrder = []string{
	"yuanbao", "canyechoice", "liujinye", "jinchanzhu", "jianghuling", "wuxueminglu",
	"yirenitem1", "baifangmingtie", "xiangnang", "baiduo", "miyao", "bianpao",
}

func init() {
	customGenerators["activity/assets/cuilian.json"] = genCuilian
	customGenerators["activity/assets/fistshop.json"] = genFistShop
	customGenerators["activity/assets/currencies.json"] = genCurrencies
}

func genCuilian(files map[string][]byte, _ *luaLoader) (any, error) {
	configRows, err := orderedBackendRows(files, "activity/GodweaponConfigure.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/GodweapongiftConfigure.json")
	if err != nil {
		return nil, err
	}
	exchangeRows, err := orderedBackendRows(files, "activity/GodweaponexchangeConfigure.json")
	if err != nil {
		return nil, err
	}
	if len(configRows) == 0 {
		return nil, fmt.Errorf("GodweaponConfigure.json has no rows")
	}
	gifts := make([]any, 0, len(giftRows))
	for _, row := range giftRows {
		rewards := make([]any, 0)
		for _, pairValue := range asList(row["giftContent"]) {
			pair := asList(pairValue)
			if len(pair) < 2 {
				continue
			}
			rewards = append(rewards, []any{strOf(pair[0]), intOf(pair[1])})
		}
		gifts = append(gifts, map[string]any{
			"id": intOf(row["id"]), "type": strOf(row["type"]), "name": strOf(row["giftName"]),
			"rewards": rewards, "originalPrice": intOf(row["originalcost"]),
			"needYuanbao": intOf(row["needYuanbao"]), "needIntegra": intOf(row["needIntegra"]),
			"inventory": intOf(row["inventory"]), "whetherSell": intOf(row["whetherSell"]),
		})
	}
	exchanges := make([]any, 0, len(exchangeRows))
	for _, row := range exchangeRows {
		exchanges = append(exchanges, map[string]any{
			"id": intOf(row["id"]), "type": strOf(row["type"]),
			"goodsId": strOf(row["goodsId"]), "integral": intOf(row["integral"]),
		})
	}
	return map[string]any{
		"integralLimit": intOf(configRows[0]["integralimit"]),
		"gifts":         gifts,
		"exchanges":     exchanges,
	}, nil
}

func genFistShop(files map[string][]byte, _ *luaLoader) (any, error) {
	dayRows, err := orderedBackendRowsNamed(files, "activity/dayConf.json", "天数设定")
	if err != nil {
		return nil, err
	}
	costRows, err := orderedBackendRowsNamed(files, "activity/costConf.json", "消耗设定")
	if err != nil {
		return nil, err
	}
	rewardRows, err := orderedBackendRowsNamed(files, "activity/rewardConf.json", "奖励设定")
	if err != nil {
		return nil, err
	}
	days := make(map[string]any, len(dayRows))
	for _, row := range dayRows {
		days[strOf(row["id"])] = row
	}
	rewardMap := map[string]any{}
	for _, row := range rewardRows {
		rewardMap[strOf(row["id"])] = map[string]any{
			"price": intOf(row["price"]), "goodsId": strOf(row["goodsId"]),
		}
	}
	if len(costRows) == 0 {
		return nil, fmt.Errorf("costConf.json has no rows")
	}
	costRow := costRows[0]
	return map[string]any{
		"days": days,
		"cost": map[string]any{
			"minlimit": intOf(costRow["minlimit"]), "maxlimit": intOf(costRow["maxlimit"]),
			"multiple": intOf(costRow["multiple"]), "rewards": costRow["rewards"], "icon": costRow["icon"],
		},
		"rewards": rewardMap,
	}, nil
}

func genCurrencies(files map[string][]byte, _ *luaLoader) (any, error) {
	monetary, err := backendJSON(files, "others/monetarymanagement.json")
	if err != nil {
		return nil, err
	}
	sheet := asMap(asMap(monetary)["Sheet1"])
	out := make(map[string]any, len(currencyOrder))
	for _, id := range currencyOrder {
		if row := asMap(sheet[id]); row != nil {
			out[id] = map[string]any{"name": strOf(row["name"]), "icon": strOf(row["icon"])}
			continue
		}
		// Non-currency tokens fall back to their raw key with no icon.
		out[id] = map[string]any{"name": id, "icon": ""}
	}
	return out, nil
}
