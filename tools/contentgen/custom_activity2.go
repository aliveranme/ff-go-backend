package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func init() {
	customGenerators["activity/assets/dailypay.json"] = genDailyPay
	customGenerators["activity/assets/duobao.json"] = genDuobao
	customGenerators["activity/assets/sutra.json"] = genSutra
	customGenerators["activity/assets/danqing.json"] = genDanqing
}

func genDailyPay(files map[string][]byte, _ *luaLoader) (any, error) {
	configs, err := orderedBackendRows(files, "activity/DailyPayConfig.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/DailyPayGift.json")
	if err != nil {
		return nil, err
	}
	goodsRows, err := orderedBackendRows(files, "activity/DailyPayGoods.json")
	if err != nil {
		return nil, err
	}
	tiers := make([]any, 0, len(configs))
	for _, row := range configs {
		tiers = append(tiers, map[string]any{
			"id": intOf(row["id"]), "money": intOf(row["money"]), "gifts": row["gift"],
		})
	}
	gifts := make(map[string]any, len(giftRows))
	for _, row := range giftRows {
		gifts[strOf(row["giftid"])] = map[string]any{
			"name": strOf(row["giftname"]), "type": intOf(row["type"]),
			"icon": strOf(row["gifticon"]), "goods": row["giftgoods"],
		}
	}
	goods := make(map[string]any, len(goodsRows))
	for key, row := range rowMapsByKey(files, "activity/DailyPayGoods.json") {
		goods[key] = map[string]any{
			"id": strOf(row["goods"]), "num": intOf(row["number"]), "weight": intOf(row["weight"]),
		}
	}
	return map[string]any{"tiers": tiers, "gifts": gifts, "goods": goods}, nil
}

func genDuobao(files map[string][]byte, _ *luaLoader) (any, error) {
	levelRows, err := orderedBackendRows(files, "activity/activityduobao.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/activityduobaogift.json")
	if err != nil {
		return nil, err
	}
	levels := make([]any, 0, len(levelRows))
	for _, row := range levelRows {
		level, err := levelNumber(row["level"])
		if err != nil {
			return nil, fmt.Errorf("activityduobao level: %w", err)
		}
		levels = append(levels, map[string]any{
			"id": intOf(row["id"]), "level": level, "money": intOf(row["money"]),
			"condition": intOf(row["condition"]), "breakeven": intOf(row["ifBreakeven"]),
			"lowest": intOf(row["lowest"]), "highest": intOf(row["highest"]),
		})
	}
	gifts := make([]any, 0, len(giftRows))
	for _, row := range giftRows {
		level, err := levelNumber(row["level"])
		if err != nil {
			return nil, fmt.Errorf("activityduobaogift level: %w", err)
		}
		rewards := make([]any, 0)
		for _, item := range asList(row["reward"]) {
			entry := asMap(item)
			rewards = append(rewards, []any{strOf(entry["rid"]), intOf(entry["number"])})
		}
		gifts = append(gifts, map[string]any{
			"rid": intOf(row["rid"]), "level": level, "rewardType": intOf(row["rewardType"]),
			"rewards": rewards, "text": strOf(row["text"]), "weight": intOf(row["weight"]),
			"num": intOf(row["num"]), "icon": strOf(row["icon"]),
		})
	}
	return map[string]any{"levels": levels, "gifts": gifts}, nil
}

func genSutra(files map[string][]byte, _ *luaLoader) (any, error) {
	configRows, err := orderedBackendRows(files, "activity/SutraPavilionConfigure.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/SutraPavilionCornucopiagift.json")
	if err != nil {
		return nil, err
	}
	if len(configRows) == 0 {
		return nil, fmt.Errorf("SutraPavilionConfigure.json has no rows")
	}
	gifts := make([]any, 0, len(giftRows))
	for _, row := range giftRows {
		gifts = append(gifts, map[string]any{
			"giftId": intOf(row["giftId"]), "goodsId": strOf(row["goodsId"]),
			"number": intOf(row["goodsNum"]), "levelType": intOf(row["levelType"]),
			"inventory": intOf(row["inventory"]), "weight": intOf(row["weight"]),
			"moneyNumber": intOf(row["moneyNumber"]), "originalCost": row["originalCost"],
			"discountPrice": intOf(row["discountPrice"]), "sell": intOf(row["whetherSell"]),
		})
	}
	return map[string]any{"config": configRows[0], "gifts": gifts}, nil
}

func rowMapsByKey(files map[string][]byte, rel string) map[string]map[string]any {
	raw, ok := files["backend/"+rel]
	if !ok {
		return map[string]map[string]any{}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return map[string]map[string]any{}
	}
	sheetRaw := envelope["Sheet1"]
	decoder := json.NewDecoder(bytes.NewReader(sheetRaw))
	if _, err := decoder.Token(); err != nil {
		return map[string]map[string]any{}
	}
	out := map[string]map[string]any{}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			break
		}
		var row map[string]any
		if err := decoder.Decode(&row); err != nil {
			break
		}
		if key, ok := keyToken.(string); ok {
			out[key] = row
		}
	}
	return out
}

func levelNumber(value any) (int64, error) {
	text := strOf(value)
	trimmed := strings.TrimPrefix(text, "level")
	parsed, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid level %q", text)
	}
	return parsed, nil
}

func genDanqing(files map[string][]byte, _ *luaLoader) (any, error) {
	windowRows, err := orderedBackendRows(files, "activity/danqingpavilionPZ.json")
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRows(files, "activity/danqingpaviliongift.json")
	if err != nil {
		return nil, err
	}
	poolRows, err := orderedBackendRows(files, "activity/danqingpavilionrewardPool.json")
	if err != nil {
		return nil, err
	}
	gifts := make([]any, 0, len(giftRows))
	for _, row := range giftRows {
		gifts = append(gifts, map[string]any{
			"id": intOf(row["id"]), "type": intOf(row["type"]), "money": strOf(row["money"]),
			"condition": intOf(row["condition"]), "discount": row["discount"],
			"number": intOf(row["number"]), "rewardNumber": intOf(row["rewardNumber"]),
			"jackpotId": strOf(row["jackpotId"]), "reduplicate": intOf(row["reduplicate"]),
			"retrievaltype": intOf(row["retrievaltype"]), "text": stripKnownColorCodes(strOf(row["giftText"])),
		})
	}
	pools := make([]any, 0, len(poolRows))
	for _, row := range poolRows {
		pairs := make([]any, 0)
		for _, pairValue := range asList(row["giftId"]) {
			pair := asList(pairValue)
			if len(pair) < 2 {
				continue
			}
			pairs = append(pairs, []any{strOf(pair[0]), intOf(pair[1])})
		}
		pools = append(pools, map[string]any{
			"rid": intOf(row["rid"]), "jackpotId": strOf(row["jackpotId"]),
			"gifts": pairs, "weight": intOf(row["weight"]),
		})
	}
	return map[string]any{"windows": mapsToAny(windowRows), "gifts": gifts, "pools": pools}, nil
}

var knownColorCodes = []string{"HIW", "HIY", "HIG", "HIB", "HIR", "YEL", "WHT", "NOR", "BLU", "GRN", "RED"}

func stripKnownColorCodes(text string) string {
	changed := true
	for changed {
		changed = false
		for _, code := range knownColorCodes {
			if strings.HasPrefix(text, code) {
				text = strings.TrimPrefix(text, code)
				changed = true
			}
			if strings.HasSuffix(text, code) {
				text = strings.TrimSuffix(text, code)
				changed = true
			}
		}
	}
	return text
}
