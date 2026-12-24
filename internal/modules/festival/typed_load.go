package festival

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeConfig(raw []byte) (configData, error) {
	typed, err := contentmeta.DecodeTableFestivalConfig(raw)
	if err != nil {
		return configData{}, fmt.Errorf("festival: decoding embedded config: %w", err)
	}
	config := configData{}

	// caishenbang
	caishenGifts := make(map[string][]itemPair, len(typed.Caishenbang.Gifts))
	for key, rows := range typed.Caishenbang.Gifts {
		pairs := make([]itemPair, 0, len(rows))
		for _, row := range rows {
			num, err := festivalNumber(row.Num)
			if err != nil {
				return configData{}, fmt.Errorf("festival: caishen gift %s: %w", key, err)
			}
			pairs = append(pairs, itemPair{ID: row.Id, Num: num})
		}
		caishenGifts[key] = pairs
	}
	caishenTiers := make([]caishenTier, 0, len(typed.Caishenbang.Tiers))
	for _, row := range typed.Caishenbang.Tiers {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: caishen tier id: %w", err)
		}
		idType, err := festivalInt(row.IdType)
		if err != nil {
			return configData{}, fmt.Errorf("festival: caishen tier %d idType: %w", id, err)
		}
		needMoney, err := festivalInt(row.NeedMoney)
		if err != nil {
			return configData{}, fmt.Errorf("festival: caishen tier %d needMoney: %w", id, err)
		}
		giftIDs, err := festivalIntsToInt(row.GiftIds)
		if err != nil {
			return configData{}, fmt.Errorf("festival: caishen tier %d gift_ids: %w", id, err)
		}
		caishenTiers = append(caishenTiers, caishenTier{
			ID: int(id), IDType: int(idType), NeedMoney: needMoney, GiftIDs: giftIDs,
		})
	}
	config.Caishenbang = caishenConfig{Tiers: caishenTiers, Gifts: caishenGifts}

	// mibao
	mibaoWindows := make([]mibaoWindow, 0, len(typed.Mibao.Windows))
	for _, row := range typed.Mibao.Windows {
		products, err := festivalIntsToInt(row.ProductList)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao %s productList: %w", row.ActivityId, err)
		}
		start, err := festivalInts(row.StartTime)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao %s startTime: %w", row.ActivityId, err)
		}
		end, err := festivalInts(row.EndTime)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao %s endTime: %w", row.ActivityId, err)
		}
		mibaoWindows = append(mibaoWindows, mibaoWindow{
			ActivityID: row.ActivityId, ProductList: products, StartTime: start, EndTime: end,
		})
	}
	mibaoGifts := make([]mibaoGift, 0, len(typed.Mibao.Gifts))
	for _, row := range typed.Mibao.Gifts {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao gift id: %w", err)
		}
		rid, err := festivalInt(row.Rid)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao gift %d rid: %w", id, err)
		}
		count, err := festivalInt(row.Count)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao gift %d count: %w", id, err)
		}
		payType, err := festivalInt(row.PayType)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao gift %d payType: %w", id, err)
		}
		limitType, err := festivalInt(row.LimitType)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao gift %d limitType: %w", id, err)
		}
		rewards, err := festivalPairs(row.Rewards)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mibao gift %d rewards: %w", id, err)
		}
		mibaoGifts = append(mibaoGifts, mibaoGift{
			ID: int(id), RID: int(rid), Name: row.Name, Count: count, Price: row.Price,
			ProductKey: row.ProductKey, PayType: int(payType), LimitType: int(limitType), Rewards: rewards,
		})
	}
	config.Mibao = mibaoConfig{Windows: mibaoWindows, Gifts: mibaoGifts}

	// mingshi
	mingshiGifts := make(map[string][]itemPair, len(typed.Mingshi.Gifts))
	for key, pairs := range typed.Mingshi.Gifts {
		converted, err := festivalPairs(pairs)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mingshi gift %s: %w", key, err)
		}
		mingshiGifts[key] = converted
	}
	mingshiPools := make([]mingshiPool, 0, len(typed.Mingshi.Pools))
	for _, row := range typed.Mingshi.Pools {
		id, err := festivalInt(row.Poolid)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mingshi pool id: %w", err)
		}
		daily := make([][2]int, 0, len(row.Dailyreward))
		for _, pair := range row.Dailyreward {
			if len(pair) != 2 {
				return configData{}, fmt.Errorf("festival: mingshi pool %d dailyreward length %d", id, len(pair))
			}
			day, err := festivalInt(pair[0])
			if err != nil {
				return configData{}, fmt.Errorf("festival: mingshi pool %d day: %w", id, err)
			}
			rewardID, err := festivalInt(pair[1])
			if err != nil {
				return configData{}, fmt.Errorf("festival: mingshi pool %d reward: %w", id, err)
			}
			daily = append(daily, [2]int{int(day), int(rewardID)})
		}
		mingshiPools = append(mingshiPools, mingshiPool{
			ID: int(id), Name: row.Poolname, Lock: nil, LockDesc: row.Lockdesc, DailyReward: daily,
		})
		if row.Poollock != nil {
			lock, ok := row.Poollock.([]any)
			if !ok {
				return configData{}, fmt.Errorf("festival: mingshi pool %d poollock is %T, want array", id, row.Poollock)
			}
			mingshiPools[len(mingshiPools)-1].Lock = lock
		}
	}
	mingshiWindows := make([]mingshiWindow, 0, len(typed.Mingshi.Windows))
	for _, row := range typed.Mingshi.Windows {
		getType, err := festivalInt(row.Gettype)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mingshi %s gettype: %w", row.ActivityId, err)
		}
		pools, err := festivalIntsToInt(row.Poollist)
		if err != nil {
			return configData{}, fmt.Errorf("festival: mingshi %s poollist: %w", row.ActivityId, err)
		}
		mingshiWindows = append(mingshiWindows, mingshiWindow{
			ActivityID: row.ActivityId, PoolList: pools, GetType: int(getType),
		})
	}
	config.Mingshi = mingshiConfig{Windows: mingshiWindows, Pools: mingshiPools, Gifts: mingshiGifts}

	// nian
	nianTiers := make([]nianTier, 0, len(typed.Nian.Tiers))
	for _, row := range typed.Nian.Tiers {
		rid, err := festivalInt(row.Rid)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian rid: %w", err)
		}
		rtype, err := festivalInt(row.Rtype)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian %d rtype: %w", rid, err)
		}
		limit, err := festivalInt(row.AwardLimit)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian %d award_limit: %w", rid, err)
		}
		level, err := festivalInt(row.Level)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian %d level: %w", rid, err)
		}
		giftIDs, err := festivalIntsToInt(row.GiftIds)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian %d gift_ids: %w", rid, err)
		}
		nianTiers = append(nianTiers, nianTier{
			RID: int(rid), RType: int(rtype), AwardLimit: limit, GiftIDs: giftIDs, Level: int(level),
		})
	}
	nianGifts := map[string][]itemPair{}
	if err := eachFestivalField(reflect.ValueOf(typed.Nian.Gifts), func(key string, field reflect.Value) error {
		pairs := make([]itemPair, 0, field.Len())
		for i := 0; i < field.Len(); i++ {
			row := field.Index(i)
			num, err := festivalNumber(row.FieldByName("Num").Interface().(json.Number))
			if err != nil {
				return fmt.Errorf("festival: nian gift %s: %w", key, err)
			}
			pairs = append(pairs, itemPair{ID: row.FieldByName("Id").String(), Num: num})
		}
		nianGifts[key] = pairs
		return nil
	}); err != nil {
		return configData{}, err
	}
	nianJackpot := make([]struct {
		GoodsID string `json:"goodsId"`
		ID      int    `json:"id"`
		Number  int64  `json:"number"`
		Prob    int    `json:"prob"`
	}, 0, len(typed.Nian.Jackpot))
	for _, row := range typed.Nian.Jackpot {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian jackpot id: %w", err)
		}
		number, err := festivalInt(row.Number)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian jackpot %d number: %w", id, err)
		}
		prob, err := festivalInt(row.Prob)
		if err != nil {
			return configData{}, fmt.Errorf("festival: nian jackpot %d prob: %w", id, err)
		}
		nianJackpot = append(nianJackpot, struct {
			GoodsID string `json:"goodsId"`
			ID      int    `json:"id"`
			Number  int64  `json:"number"`
			Prob    int    `json:"prob"`
		}{GoodsID: row.GoodsId, ID: int(id), Number: number, Prob: int(prob)})
	}
	config.Nian = nianConfig{Tiers: nianTiers, Gifts: nianGifts, Jackpot: nianJackpot}

	// practice
	practiceFields := make([]practiceField, 0, len(typed.Practice.Fields))
	for _, row := range typed.Practice.Fields {
		fieldType, err := festivalInt(row.Type)
		if err != nil {
			return configData{}, fmt.Errorf("festival: practice field %s type: %w", row.JackpotId, err)
		}
		payType, err := festivalInt(row.PayType)
		if err != nil {
			return configData{}, fmt.Errorf("festival: practice field %s payType: %w", row.JackpotId, err)
		}
		payNumber, err := festivalInt(row.PayNumber)
		if err != nil {
			return configData{}, fmt.Errorf("festival: practice field %s payNumber: %w", row.JackpotId, err)
		}
		practiceFields = append(practiceFields, practiceField{
			ActivityID: row.ActivityId, JackpotID: row.JackpotId, Type: int(fieldType),
			PayText: row.PayText, PayType: int(payType), PayNumber: payNumber,
			ProductKey: row.ProductKey,
		})
	}
	practiceGifts := make([]practiceGift, 0, len(typed.Practice.Gifts))
	for _, row := range typed.Practice.Gifts {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: practice gift id: %w", err)
		}
		rewards, err := festivalPairs(row.Rewards)
		if err != nil {
			return configData{}, fmt.Errorf("festival: practice gift %d rewards: %w", id, err)
		}
		condition, err := festivalNumber(row.ConditionNumber.Second)
		if err != nil {
			return configData{}, fmt.Errorf("festival: practice gift %d conditionNumber: %w", id, err)
		}
		practiceGifts = append(practiceGifts, practiceGift{
			ID: int(id), SkillID: row.SkillId, JackpotID: row.JackpotId,
			JackpotName: row.JackpotName, Text: row.Text, GiftText: row.GiftText,
			ConditionNumber: []any{row.ConditionNumber.First, condition}, Rewards: rewards,
		})
	}
	config.Practice = practiceConfig{Fields: practiceFields, Gifts: practiceGifts}

	// wumen
	wumen := make([]wumenTask, 0, len(typed.Wumen))
	for _, row := range typed.Wumen {
		gift := make([]wumenGift, 0, len(row.Gift))
		for _, giftRow := range row.Gift {
			number, err := festivalInt(giftRow.Number)
			if err != nil {
				return configData{}, fmt.Errorf("festival: wumen %s gift number: %w", row.Id, err)
			}
			giftType, err := festivalInt(giftRow.Type)
			if err != nil {
				return configData{}, fmt.Errorf("festival: wumen %s gift type: %w", row.Id, err)
			}
			gift = append(gift, wumenGift{
				ID: giftRow.Id, Name: giftRow.Name, Number: number, Type: int(giftType),
			})
		}
		conditions := make([][]any, 0, len(row.Conditions))
		for _, condition := range row.Conditions {
			first, err := festivalNumber(condition.First)
			if err != nil {
				return configData{}, fmt.Errorf("festival: wumen %s condition: %w", row.Id, err)
			}
			third, err := festivalNumber(condition.Third)
			if err != nil {
				return configData{}, fmt.Errorf("festival: wumen %s condition: %w", row.Id, err)
			}
			conditions = append(conditions, []any{first, condition.Second, third})
		}
		groupId, err := festivalInt(row.GroupId)
		if err != nil {
			return configData{}, fmt.Errorf("festival: wumen %s groupId: %w", row.Id, err)
		}
		taskType, err := festivalInt(row.Type)
		if err != nil {
			return configData{}, fmt.Errorf("festival: wumen %s type: %w", row.Id, err)
		}
		wumen = append(wumen, wumenTask{
			ID: row.Id, Text: row.Text, Type: int(taskType), GroupID: int(groupId),
			GroupName: row.GroupName, Conditions: conditions, Gift: gift, GiftText: row.GiftText,
		})
	}
	config.Wumen = wumen

	// smithy
	smithy := make([]smithyTier, 0, len(typed.Smithy))
	for _, row := range typed.Smithy {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: smithy id: %w", err)
		}
		condition, err := festivalInt(row.Condition)
		if err != nil {
			return configData{}, fmt.Errorf("festival: smithy %d condition: %w", id, err)
		}
		rewards := make([]rewardEntry, 0, len(row.Rewards))
		for _, reward := range row.Rewards {
			number, err := festivalInt(reward.Number)
			if err != nil {
				return configData{}, fmt.Errorf("festival: smithy %d reward number: %w", id, err)
			}
			itype, err := festivalInt(reward.Itype)
			if err != nil {
				return configData{}, fmt.Errorf("festival: smithy %d reward itype: %w", id, err)
			}
			rewards = append(rewards, rewardEntry{
				ID: reward.Id, Name: reward.Name, Number: number, IType: int(itype),
			})
		}
		smithy = append(smithy, smithyTier{ID: int(id), Text: row.Text, Condition: condition, Rewards: rewards})
	}
	config.Smithy = smithy

	// waking
	wakingPools := make([]wakingPool, 0, len(typed.Waking.Pools))
	for _, row := range typed.Waking.Pools {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: waking pool id: %w", err)
		}
		poolType, err := festivalInt(row.Type)
		if err != nil {
			return configData{}, fmt.Errorf("festival: waking pool %d type: %w", id, err)
		}
		payType, err := festivalInt(row.PayType)
		if err != nil {
			return configData{}, fmt.Errorf("festival: waking pool %d payType: %w", id, err)
		}
		payNumber, err := festivalInt(row.PayNumber)
		if err != nil {
			return configData{}, fmt.Errorf("festival: waking pool %d payNumber: %w", id, err)
		}
		wakingPools = append(wakingPools, wakingPool{
			ID: int(id), JackpotID: row.JackpotId, Type: int(poolType), Name: row.Name,
			PayType: int(payType), PayNumber: payNumber, ProductKey: row.ProductKey,
		})
	}
	wakingGifts := make([]wakingGift, 0, len(typed.Waking.Gifts))
	for _, row := range typed.Waking.Gifts {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: waking gift id: %w", err)
		}
		condition, err := festivalInt(row.Condition)
		if err != nil {
			return configData{}, fmt.Errorf("festival: waking gift %d condition: %w", id, err)
		}
		rewards := make([]rewardEntry, 0, len(row.Rewards))
		for _, reward := range row.Rewards {
			number, err := festivalInt(reward.Number)
			if err != nil {
				return configData{}, fmt.Errorf("festival: waking gift %d reward number: %w", id, err)
			}
			rewardType, err := festivalInt(reward.Type)
			if err != nil {
				return configData{}, fmt.Errorf("festival: waking gift %d reward type: %w", id, err)
			}
			rewards = append(rewards, rewardEntry{
				ID: reward.Id, Name: reward.Name, Number: number, Type: int(rewardType),
			})
		}
		wakingGifts = append(wakingGifts, wakingGift{
			ID: int(id), JackpotID: row.JackpotId, Condition: condition, GiftText: row.GiftText,
			Text: row.Text, Rewards: rewards,
		})
	}
	config.Waking = wakingConfig{Pools: wakingPools, Gifts: wakingGifts}

	// ybconsume
	yb := make([]ybTier, 0, len(typed.Ybconsume))
	for _, row := range typed.Ybconsume {
		id, err := festivalInt(row.Id)
		if err != nil {
			return configData{}, fmt.Errorf("festival: ybconsume id: %w", err)
		}
		consume, err := festivalInt(row.Consume)
		if err != nil {
			return configData{}, fmt.Errorf("festival: ybconsume %d consume: %w", id, err)
		}
		rewards, err := festivalPairs(row.Rewards)
		if err != nil {
			return configData{}, fmt.Errorf("festival: ybconsume %d rewards: %w", id, err)
		}
		yb = append(yb, ybTier{ID: int(id), Consume: consume, Rewards: rewards})
	}
	config.YBConsume = yb

	return config, nil
}

func decodeGoods(raw []byte) (goodsData, error) {
	typed, err := contentmeta.DecodeTableFestivalGoods(raw)
	if err != nil {
		return goodsData{}, fmt.Errorf("festival: decoding embedded goods: %w", err)
	}
	out := goodsData{Store: make(map[string]goods, len(typed.Store)), Catalog: make([]goods, 0, len(typed.Catalog))}
	for _, row := range typed.Catalog {
		itype, err := festivalInt(row.Itype)
		if err != nil {
			return goodsData{}, fmt.Errorf("festival: catalog %s itype: %w", row.Id, err)
		}
		out.Catalog = append(out.Catalog, goods{
			ID: row.Id, ItemID: row.ItemId, Name: row.Name, Dsc: row.Dsc, Icon: row.Icon, IType: int(itype),
		})
	}
	for key, row := range typed.Store {
		itype, err := festivalInt(row.Itype)
		if err != nil {
			return goodsData{}, fmt.Errorf("festival: store %s itype: %w", key, err)
		}
		out.Store[key] = goods{
			ID: key, ItemID: row.ItemId, Name: row.Name, Icon: row.Icon, IType: int(itype),
		}
	}
	return out, nil
}

func decodeLua(raw []byte) (luaData, error) {
	typed, err := contentmeta.DecodeTableFestivalLua(raw)
	if err != nil {
		return luaData{}, fmt.Errorf("festival: decoding embedded lua: %w", err)
	}
	out := luaData{}
	for _, row := range typed.Boats {
		far, err := festivalInt(row.Far)
		if err != nil {
			return luaData{}, fmt.Errorf("festival: boat far: %w", err)
		}
		out.Boats = append(out.Boats, struct {
			Far int64 `json:"far"`
		}{Far: far})
	}
	for _, row := range typed.Menpai {
		out.Menpai = append(out.Menpai, struct {
			Name   string `json:"name"`
			NoName string `json:"noname"`
		}{Name: row.Name, NoName: row.Noname})
	}
	for _, row := range typed.Goodluck {
		coin, err := festivalInt(row.Coin)
		if err != nil {
			return luaData{}, fmt.Errorf("festival: goodluck coin: %w", err)
		}
		id, err := festivalInt(row.Id)
		if err != nil {
			return luaData{}, fmt.Errorf("festival: goodluck id: %w", err)
		}
		limit, err := festivalInt(row.Limit)
		if err != nil {
			return luaData{}, fmt.Errorf("festival: goodluck %d limit: %w", id, err)
		}
		num, err := festivalInt(row.Num)
		if err != nil {
			return luaData{}, fmt.Errorf("festival: goodluck %d num: %w", id, err)
		}
		out.Goodluck = append(out.Goodluck, luckyRow{
			ID: id, Name: row.Name, ItemID: row.Itemid, Coin: coin, Num: num, Limit: limit,
		})
	}
	for _, row := range typed.Weeks {
		out.Weeks = append(out.Weeks, struct {
			Key            string `json:"key"`
			ID             any    `json:"id"`
			LaunchID       any    `json:"launchId"`
			StartValidTime string `json:"startValidTime"`
			EndValidTime   string `json:"endValidTime"`
		}{
			ID: row.Id, Key: row.Key, LaunchID: row.LaunchId,
			StartValidTime: row.StartValidTime, EndValidTime: row.EndValidTime,
		})
	}
	out.WeekNames = map[string]string{}
	if err := eachFestivalField(reflect.ValueOf(typed.WeekNames), func(key string, field reflect.Value) error {
		out.WeekNames[key] = field.String()
		return nil
	}); err != nil {
		return luaData{}, err
	}
	return out, nil
}

func decodeActivities(raw []byte) ([]activityEntry, error) {
	typed, err := contentmeta.DecodeTableFestivalActivities(raw)
	if err != nil {
		return nil, fmt.Errorf("festival: decoding embedded activities: %w", err)
	}
	out := make([]activityEntry, 0, len(typed))
	for _, row := range typed {
		id, err := festivalInt(row.Id)
		if err != nil {
			return nil, fmt.Errorf("festival: activity id: %w", err)
		}
		status, err := festivalInt(row.Status)
		if err != nil {
			return nil, fmt.Errorf("festival: activity %d status: %w", id, err)
		}
		isOpen, err := festivalInt(row.IsOpen)
		if err != nil {
			return nil, fmt.Errorf("festival: activity %d is_open: %w", id, err)
		}
		isShow, err := festivalInt(row.IsShow)
		if err != nil {
			return nil, fmt.Errorf("festival: activity %d is_show: %w", id, err)
		}
		var sortRaw json.RawMessage
		if row.Sort != nil {
			sortRaw, err = json.Marshal(row.Sort)
			if err != nil {
				return nil, fmt.Errorf("festival: activity %d sort: %w", id, err)
			}
		}
		out = append(out, activityEntry{
			ID: int(id), ActivityID: row.ActivityId, Name: row.Name, Desc: row.Desc,
			Gift: row.Gift, Start: row.Start, End: row.End, Status: status,
			IsOpen: isOpen, IsShow: isShow, DetailDesc: row.DetailDesc, RuleDesc: row.RuleDesc,
			Sort: sortRaw, CreateTime: row.CreateTime, UpdateTime: row.UpdateTime,
		})
	}
	return out, nil
}

func festivalPairs(pairs []contentmeta.Tuple2[string, json.Number]) ([]itemPair, error) {
	out := make([]itemPair, 0, len(pairs))
	for i, pair := range pairs {
		num, err := festivalNumber(pair.Second)
		if err != nil {
			return nil, fmt.Errorf("pair %d: %w", i, err)
		}
		out = append(out, itemPair{ID: pair.First, Num: num})
	}
	return out, nil
}

func festivalInts(numbers []json.Number) ([]int64, error) {
	out := make([]int64, 0, len(numbers))
	for i, number := range numbers {
		value, err := festivalInt(number)
		if err != nil {
			return nil, fmt.Errorf("element %d: %w", i, err)
		}
		out = append(out, value)
	}
	return out, nil
}

func festivalIntsToInt(numbers []json.Number) ([]int, error) {
	values, err := festivalInts(numbers)
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(values))
	for _, value := range values {
		out = append(out, int(value))
	}
	return out, nil
}

func festivalInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func festivalNumber(number json.Number) (int64, error) {
	return festivalInt(number)
}

func eachFestivalField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("festival: generated map value is %s, want struct", value.Kind())
	}
	valueType := value.Type()
	for i := 0; i < value.NumField(); i++ {
		key := strings.Split(valueType.Field(i).Tag.Get("json"), ",")[0]
		if key == "" || key == "-" {
			continue
		}
		if err := fn(key, value.Field(i)); err != nil {
			return err
		}
	}
	return nil
}
