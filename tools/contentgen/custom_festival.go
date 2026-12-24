package main

import (
	"sort"
	"strconv"
	"strings"
)

func init() {
	customGenerators["festival/assets/config.json"] = genFestivalConfig
	customGenerators["festival/assets/lua.json"] = genFestivalLua
}

func sheetRows(files map[string][]byte, rel string) ([]map[string]any, error) {
	table, err := backendSheet(files, rel, "Sheet1")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	return rows, nil
}

func sortRowsBy(rows []map[string]any, field string) {
	sort.SliceStable(rows, func(i, j int) bool {
		return intOf(rows[i][field]) < intOf(rows[j][field])
	})
}

func objectPairs(raw any) []any {
	pairs := asList(raw)
	out := make([]any, 0, len(pairs))
	for _, rawPair := range pairs {
		pair := asList(rawPair)
		if len(pair) < 2 {
			continue
		}
		out = append(out, map[string]any{"id": strOf(pair[0]), "num": intOf(pair[1])})
	}
	return out
}

func normalizedPairs(raw any) []any {
	pairs := asList(raw)
	out := make([]any, 0, len(pairs))
	for _, rawPair := range pairs {
		pair := asList(rawPair)
		if len(pair) < 2 {
			continue
		}
		out = append(out, []any{strOf(pair[0]), intOf(pair[1])})
	}
	return out
}

func genFestivalConfig(files map[string][]byte, _ *luaLoader) (any, error) {
	caishenTiers, err := sheetRows(files, "activity/caishenbangConfigure.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(caishenTiers, "id")
	tiers := make([]any, 0, len(caishenTiers))
	for _, row := range caishenTiers {
		tiers = append(tiers, map[string]any{
			"gift_ids": row["giftId"], "id": intOf(row["id"]),
			"idType": intOf(row["idType"]), "needMoney": intOf(row["needMoney"]),
		})
	}
	caishenGifts, err := sheetRows(files, "activity/caishenbangCornucopiagift.json")
	if err != nil {
		return nil, err
	}
	caishenGiftMap := make(map[string]any, len(caishenGifts))
	for _, row := range caishenGifts {
		caishenGiftMap[strconv.FormatInt(intOf(row["giftId"]), 10)] = objectPairs(row["gift"])
	}
	caishen := map[string]any{"gifts": caishenGiftMap, "tiers": tiers}

	mibaoWindows, err := sheetRows(files, "activity/jianghumibao.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(mibaoWindows, "id")
	windows := make([]any, 0, len(mibaoWindows))
	for _, row := range mibaoWindows {
		windows = append(windows, map[string]any{
			"activityId": strOf(row["act_id"]), "endTime": row["act_end"],
			"id": intOf(row["id"]), "productList": row["product_list"], "startTime": row["act_start"],
		})
	}
	mibaoGifts, err := sheetRows(files, "activity/jianghumibaogift.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(mibaoGifts, "id")
	gifts := make([]any, 0, len(mibaoGifts))
	for _, row := range mibaoGifts {
		gifts = append(gifts, map[string]any{
			"count": intOf(row["count"]), "id": intOf(row["id"]),
			"limitType": intOf(row["limit_type"]), "name": strOf(row["libaoName"]),
			"payType": intOf(row["pay_type"]), "price": strOf(row["price"]),
			"productKey": strOf(row["productKey"]), "rewards": row["reward"],
			"rid": intOf(row["rid"]),
		})
	}
	mibao := map[string]any{"gifts": gifts, "windows": windows}

	mingshiWindows, err := sheetRows(files, "activity/MingShiLogin.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(mingshiWindows, "id")
	windows = make([]any, 0, len(mingshiWindows))
	for _, row := range mingshiWindows {
		windows = append(windows, map[string]any{
			"activityId": strOf(row["activityId"]), "endTime": row["endTime"],
			"gettype": intOf(row["gettype"]), "id": intOf(row["id"]),
			"poollist": row["poollist"], "startTime": row["startTime"],
		})
	}
	mingshiPools, err := sheetRows(files, "activity/MingShiLoginPZ.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(mingshiPools, "poolid")
	pools := make([]any, 0, len(mingshiPools))
	for _, row := range mingshiPools {
		pools = append(pools, map[string]any{
			"dailyreward": row["dailyreward"], "lockdesc": strOf(row["lockdesc"]),
			"poolid": intOf(row["poolid"]), "poollock": row["poollock"],
			"poolname": strOf(row["poolname"]),
		})
	}
	mingshiGifts, err := sheetRows(files, "activity/MingShiLoginGift.json")
	if err != nil {
		return nil, err
	}
	mingshiGiftMap := make(map[string]any, len(mingshiGifts))
	for _, row := range mingshiGifts {
		mingshiGiftMap[strconv.FormatInt(intOf(row["rewardid"]), 10)] = normalizedPairs(row["reward"])
	}
	mingshi := map[string]any{"gifts": mingshiGiftMap, "pools": pools, "windows": windows}

	nianTiers, err := sheetRows(files, "activity/NienConfigure.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(nianTiers, "rid")
	tiers = make([]any, 0, len(nianTiers))
	for _, row := range nianTiers {
		tiers = append(tiers, map[string]any{
			"award_limit": intOf(row["award_limit"]), "gift_ids": row["giftId"],
			"level": intOf(row["level"]), "rid": intOf(row["rid"]), "rtype": intOf(row["rtype"]),
		})
	}
	nianGifts, err := sheetRows(files, "activity/NienCornucopiagift.json")
	if err != nil {
		return nil, err
	}
	nianGiftMap := make(map[string]any, len(nianGifts))
	for _, row := range nianGifts {
		nianGiftMap[strconv.FormatInt(intOf(row["giftId"]), 10)] = objectPairs(row["gift"])
	}
	nianJackpot, err := sheetRows(files, "activity/NienJackpot.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(nianJackpot, "id")
	jackpot := make([]any, 0, len(nianJackpot))
	for _, row := range nianJackpot {
		jackpot = append(jackpot, map[string]any{
			"goodsId": strOf(row["goodsId"]), "id": intOf(row["id"]),
			"number": intOf(row["number"]), "prob": intOf(row["prob"]),
		})
	}
	nian := map[string]any{"gifts": nianGiftMap, "jackpot": jackpot, "tiers": tiers}

	practiceFields, err := sheetRows(files, "activity/practiceField.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(practiceFields, "id")
	fields := make([]any, 0, len(practiceFields))
	for _, row := range practiceFields {
		fields = append(fields, copyRow(row))
	}
	practiceGifts, err := sheetRows(files, "activity/practiceFieldgift.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(practiceGifts, "id")
	gifts = make([]any, 0, len(practiceGifts))
	for _, row := range practiceGifts {
		gifts = append(gifts, map[string]any{
			"conditionNumber": row["conditionNumber"], "conditionType": intOf(row["conditionType"]),
			"giftText": strOf(row["giftText"]), "id": intOf(row["id"]),
			"jackpotId": strOf(row["jackpotId"]), "jackpotName": strOf(row["jackpotName"]),
			"rewards": normalizedPairs(row["rewards"]), "skillId": strOf(row["skillId"]),
			"text": strOf(row["text"]),
		})
	}
	practice := map[string]any{"fields": fields, "gifts": gifts}

	smithyRows, err := sheetRows(files, "activity/smithy.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(smithyRows, "id")
	smithy := make([]any, 0, len(smithyRows))
	for _, row := range smithyRows {
		rewards := make([]any, 0, 3)
		for slot := 1; slot <= 3; slot++ {
			suffix := strconv.Itoa(slot)
			giftID, ok := row["giftId"+suffix]
			if !ok {
				continue
			}
			rewards = append(rewards, map[string]any{
				"id": strOf(giftID), "itype": intOf(row["itemType"+suffix]),
				"name": strOf(row["name"+suffix]), "number": intOf(row["number"+suffix]),
			})
		}
		smithy = append(smithy, map[string]any{
			"condition": intOf(row["condition"]), "id": intOf(row["id"]),
			"rewards": rewards, "text": strOf(row["text"]),
		})
	}

	wakingGifts, err := sheetRows(files, "activity/activitydreamgift.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(wakingGifts, "id")
	gifts = make([]any, 0, len(wakingGifts))
	for _, row := range wakingGifts {
		gifts = append(gifts, map[string]any{
			"condition": intOf(row["condition"]), "giftText": strOf(row["giftText"]),
			"id": intOf(row["id"]), "jackpotId": strOf(row["jackpotId"]),
			"rewards": row["rewards"], "text": strOf(row["text"]),
		})
	}
	wakingPools, err := sheetRows(files, "activity/activitydream.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(wakingPools, "id")
	pools = make([]any, 0, len(wakingPools))
	for _, row := range wakingPools {
		pools = append(pools, map[string]any{
			"id": intOf(row["id"]), "jackpotId": strOf(row["jackpotId"]),
			"name": strOf(row["jackpotName"]), "payNumber": intOf(row["payNumber"]),
			"payType": intOf(row["payType"]), "productKey": strOf(row["productKey"]),
			"type": intOf(row["type"]),
		})
	}
	waking := map[string]any{"gifts": gifts, "pools": pools}

	wumenRows, err := sheetRows(files, "activity/WuMenTrialQJ.json")
	if err != nil {
		return nil, err
	}
	sort.SliceStable(wumenRows, func(i, j int) bool {
		return trailingNumber(strOf(wumenRows[i]["id"])) < trailingNumber(strOf(wumenRows[j]["id"]))
	})
	wumen := make([]any, 0, len(wumenRows))
	for _, row := range wumenRows {
		conditions := make([]any, 0)
		for _, rawCondition := range asList(row["condition"]) {
			condition := asList(rawCondition)
			if len(condition) < 3 {
				continue
			}
			conditions = append(conditions, []any{
				intOf(condition[0]), strconv.FormatInt(intOf(condition[1]), 10), intOf(condition[2]),
			})
		}
		wumen = append(wumen, map[string]any{
			"conditions": conditions, "gift": row["gift"], "giftText": strOf(row["giftText"]),
			"groupId": intOf(row["GreeceId"]), "groupName": strOf(row["GreeceName"]),
			"id": strOf(row["id"]), "text": strOf(row["taskText"]), "type": intOf(row["type"]),
		})
	}

	ybRows, err := sheetRows(files, "activity/ConsumeYuanbao.json")
	if err != nil {
		return nil, err
	}
	sortRowsBy(ybRows, "id")
	ybconsume := make([]any, 0, len(ybRows))
	for _, row := range ybRows {
		ybconsume = append(ybconsume, map[string]any{
			"consume": intOf(row["consume"]), "id": intOf(row["id"]), "rewards": row["rewards"],
		})
	}

	return map[string]any{
		"caishenbang": caishen, "mibao": mibao, "mingshi": mingshi, "nian": nian,
		"practice": practice, "smithy": smithy, "waking": waking, "wumen": wumen,
		"ybconsume": ybconsume,
	}, nil
}

func trailingNumber(value string) int64 {
	start := len(value)
	for start > 0 && value[start-1] >= '0' && value[start-1] <= '9' {
		start--
	}
	if start == len(value) {
		return 0
	}
	number, _ := strconv.ParseInt(strings.TrimSpace(value[start:]), 10, 64)
	return number
}
