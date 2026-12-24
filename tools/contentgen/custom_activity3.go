package main

import (
	"fmt"
	"strconv"
)

func init() {
	customGenerators["activity/assets/treasury.json"] = genTreasury
	customGenerators["activity/assets/sachet.json"] = genSachet
	customGenerators["activity/assets/luck.json"] = genLuck
	customGenerators["activity/assets/training.json"] = genTraining
}

func genTreasury(files map[string][]byte, _ *luaLoader) (any, error) {
	progressRows, err := orderedBackendRows(files, "activity/wareHouseProgressAwards.json")
	if err != nil {
		return nil, err
	}
	randomRows, err := orderedBackendRows(files, "activity/wareHouseRandomAwards.json")
	if err != nil {
		return nil, err
	}
	shopRaw, err := backendJSON(files, "store/shoplist.json")
	if err != nil {
		return nil, err
	}
	shop := asMap(asMap(shopRaw)["Sheet1"])
	random := make([]any, 0, len(randomRows))
	for _, row := range randomRows {
		comment := "无"
		if pair := asList(row["gift"]); len(pair) > 0 {
			if entry := asMap(shop[strOf(pair[0])]); entry != nil {
				if name := strOf(entry["name"]); name != "" {
					comment = name
				}
			}
		}
		random = append(random, map[string]any{
			"id": intOf(row["id"]), "jackpottype": intOf(row["jackpottype"]),
			"gift": row["gift"], "gifttype": intOf(row["gifttype"]),
			"weight": intOf(row["weight"]), "comment": comment,
		})
	}
	return map[string]any{"progress": mapsToAny(progressRows), "random": random}, nil
}

func genSachet(files map[string][]byte, _ *luaLoader) (any, error) {
	levelRows, err := orderedBackendRows(files, "activity/xiangnangmige.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/xiangnangmigegift.json")
	if err != nil {
		return nil, err
	}
	levels := make([]any, 0, len(levelRows))
	for _, row := range levelRows {
		levels = append(levels, map[string]any{
			"level": intOf(row["giftLevel"]), "type": intOf(row["idType"]),
			"text": strOf(row["startText"]), "startTime": row["startTime"], "endTime": row["endTime"],
		})
	}
	gifts := make([]any, 0, len(giftRows))
	for _, row := range giftRows {
		gifts = append(gifts, map[string]any{
			"id": intOf(row["id"]), "level": intOf(row["giftLevel"]),
			"price": intOf(row["arg2"]), "text": strOf(row["giftText"]),
			"rewards": row["gift"],
		})
	}
	return map[string]any{"levels": levels, "gifts": gifts}, nil
}

func genLuck(files map[string][]byte, _ *luaLoader) (any, error) {
	configRows, err := orderedBackendRowsNamed(files, "activity/tianyuanqihePZ.json", "tianyuanqihePZ")
	if err != nil {
		return nil, err
	}
	rewardRows, err := orderedBackendRowsNamed(files, "activity/tianyuanqiheJC.json", "tianyuanqiheJL")
	if err != nil {
		return nil, err
	}
	discountRows, err := orderedBackendRowsNamed(files, "activity/tianyuanqiheZK.json", "tianyuanqiheZK")
	if err != nil {
		return nil, err
	}
	configs := make([]any, 0, len(configRows))
	for _, row := range configRows {
		configs = append(configs, map[string]any{
			"activityId": strOf(row["act_id"]), "freeTimes": intOf(row["free_times"]),
			"refreshCurrency": strOf(row["refresh_currency"]), "refreshCost": intOf(row["refresh_cost"]),
			"menpaiNum": intOf(row["menpai_items_num"]), "preciousNum": intOf(row["precious_items_num"]),
			"rareNum": intOf(row["rare_items_num"]), "ordinaryNum": intOf(row["ordinary_items_num"]),
			"maxLimit": intOf(row["max_limit"]), "discountId": intOf(row["discount_id"]),
		})
	}
	rewards := make([]any, 0, len(rewardRows))
	for _, row := range rewardRows {
		rewards = append(rewards, map[string]any{
			"rid": intOf(row["rid"]), "rtype": intOf(row["rtype"]),
			"constraintType": intOf(row["constraint_type"]), "limitParameter": strOf(row["limit_parameter"]),
			"goodsId": strOf(row["goodsId"]), "name": stripKnownColorCodes(strOf(row["name"])), "describe": stripKnownColorCodes(strOf(row["describe"])),
			"number": intOf(row["number"]), "buyCurrency": strOf(row["buy_currency"]), "buyCost": intOf(row["buy_cost"]),
		})
	}
	discounts := make([]any, 0, len(discountRows))
	for _, row := range discountRows {
		rate, err := strconv.ParseFloat(strOf(row["discount_rate"]), 64)
		if err != nil {
			return nil, fmt.Errorf("tianyuanqiheZK discount rate %q: %w", row["discount_rate"], err)
		}
		discounts = append(discounts, map[string]any{
			"id": intOf(row["id"]), "discountId": intOf(row["discount_id"]),
			"rate": rate, "probability": intOf(row["probability"]),
		})
	}
	return map[string]any{"configs": configs, "rewards": rewards, "discounts": discounts}, nil
}

func genTraining(files map[string][]byte, _ *luaLoader) (any, error) {
	activityRows, err := orderedBackendRows(files, "activity/limitedTimeActivity.json")
	if err != nil {
		return nil, err
	}
	taskRows, err := orderedBackendRows(files, "activity/limitedTimeExperience.json")
	if err != nil {
		return nil, err
	}
	tierRows, err := orderedBackendRows(files, "activity/limitedTimeGfit.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/limitedTimeGfitPZ.json")
	if err != nil {
		return nil, err
	}
	tasks := make([]any, 0, len(taskRows))
	for _, row := range taskRows {
		tasks = append(tasks, map[string]any{
			"id": intOf(row["id"]), "tasktype": strOf(row["tasktype"]), "name": strOf(row["name"]),
			"desc": strOf(row["dsc"]), "cnumber": intOf(row["cnumber"]), "needpoints": intOf(row["needpoints"]),
			"weight": intOf(row["weight"]), "starttime": strOf(row["starttime"]), "endtime": strOf(row["endtime"]),
		})
	}
	tiers := make([]any, 0, len(tierRows))
	for _, row := range tierRows {
		tiers = append(tiers, map[string]any{
			"id": intOf(row["id"]), "needpoints": intOf(row["needpoints"]), "giftIds": row["giftid"],
		})
	}
	gifts := make(map[string]any, len(giftRows))
	for _, row := range giftRows {
		gifts[strOf(row["giftId"])] = row["gift"]
	}
	return map[string]any{
		"activities": mapsToAny(activityRows), "tasks": tasks, "tiers": tiers, "gifts": gifts,
	}, nil
}
