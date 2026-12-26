package activity

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeGoods(raw []byte) ([]Good, error) {
	typed, err := contentmeta.DecodeTableActivityGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("activity: decoding embedded goods.json: %w", err)
	}
	out := make([]Good, 0, len(typed))
	for _, row := range typed {
		out = append(out, Good{
			ID: row.Id, ItemID: row.ItemId, Name: row.Name, Dsc: row.Dsc, Icon: row.Icon,
		})
	}
	return out, nil
}

func decodeStoreGoods(raw []byte) (map[string]StoreGood, error) {
	typed, err := contentmeta.DecodeTableActivityStoreGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("activity: decoding embedded store_goods.json: %w", err)
	}
	out := make(map[string]StoreGood, len(typed))
	for id, row := range typed {
		itype, err := numberInt64(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("activity: decoding embedded store_goods.json: %s itype: %w", id, err)
		}
		out[id] = StoreGood{ItemID: row.ItemId, Name: row.Name, Icon: row.Icon, IType: itype}
	}
	return out, nil
}

func decodeDailyTasks(raw []byte) ([]DailyTask, error) {
	typed, err := contentmeta.DecodeTableActivityDailyTasks(raw)
	if err != nil {
		return nil, fmt.Errorf("activity: decoding embedded daily_tasks.json: %w", err)
	}
	out := make([]DailyTask, 0, len(typed))
	for _, row := range typed {
		id, err := numberInt64(row.Id)
		if err != nil {
			return nil, fmt.Errorf("activity: decoding embedded daily_tasks.json: %s id: %w", row.Taskid, err)
		}
		points, err := numberInt64(row.Points)
		if err != nil {
			return nil, fmt.Errorf("activity: decoding embedded daily_tasks.json: %s points: %w", row.Taskid, err)
		}
		out = append(out, DailyTask{
			ID: id, TaskID: row.Taskid, Name: row.Name, Dsc: row.Dsc, Points: points,
		})
	}
	return out, nil
}

func decodeDailyChest(raw []byte) ([]DailyChest, error) {
	typed, err := contentmeta.DecodeTableActivityDailygift(raw)
	if err != nil {
		return nil, fmt.Errorf("activity: decoding embedded dailygift.json: %w", err)
	}
	out := make([]DailyChest, 0, len(typed))
	for _, row := range typed {
		id, err := numberInt64(row.Id)
		if err != nil {
			return nil, fmt.Errorf("activity: decoding embedded dailygift.json: chest id: %w", err)
		}
		need, err := numberInt64(row.Needpoints)
		if err != nil {
			return nil, fmt.Errorf("activity: decoding embedded dailygift.json: chest %d needpoints: %w", id, err)
		}
		rewards, err := tupleRewards(row.Rewards)
		if err != nil {
			return nil, fmt.Errorf("activity: decoding embedded dailygift.json: chest %d rewards: %w", id, err)
		}
		out = append(out, DailyChest{ID: id, NeedPoint: need, Rewards: rewards})
	}
	return out, nil
}

func decodeTreasury(raw []byte) (TreasuryContent, error) {
	typed, err := contentmeta.DecodeTableActivityTreasury(raw)
	if err != nil {
		return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: %w", err)
	}
	progress := make([]TreasuryProgress, 0, len(typed.Progress))
	for _, row := range typed.Progress {
		id, err := numberInt64(row.Id)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: progress id: %w", err)
		}
		condition, err := numberInt64(row.Condition)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: progress %d condition: %w", id, err)
		}
		gift, err := tuplePair(row.Gift)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: progress %d gift: %w", id, err)
		}
		progress = append(progress, TreasuryProgress{ID: id, Gift: gift, Condition: condition})
	}
	random := make([]TreasuryRandom, 0, len(typed.Random))
	for _, row := range typed.Random {
		id, err := numberInt64(row.Id)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: random id: %w", err)
		}
		jackpotType, err := numberInt64(row.Jackpottype)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: random %d jackpottype: %w", id, err)
		}
		gift, err := anyArray(row.Gift)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: random %d gift: %w", id, err)
		}
		giftType, err := numberInt64(row.Gifttype)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: random %d gifttype: %w", id, err)
		}
		weight, err := numberInt64(row.Weight)
		if err != nil {
			return TreasuryContent{}, fmt.Errorf("activity: decoding embedded treasury.json: random %d weight: %w", id, err)
		}
		random = append(random, TreasuryRandom{
			ID: id, JackpotType: jackpotType, Gift: gift, GiftType: giftType,
			Weight: weight, Comment: row.Comment,
		})
	}
	return TreasuryContent{Progress: progress, Random: random}, nil
}

func decodeDuobao(raw []byte) (DuobaoContent, error) {
	typed, err := contentmeta.DecodeTableActivityDuobao(raw)
	if err != nil {
		return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: %w", err)
	}
	levels := make([]DuobaoLevel, 0, len(typed.Levels))
	for _, row := range typed.Levels {
		id, err := numberInt64(row.Id)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level id: %w", err)
		}
		level, err := numberInt64(row.Level)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level %d level: %w", id, err)
		}
		money, err := numberInt64(row.Money)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level %d money: %w", id, err)
		}
		condition, err := numberInt64(row.Condition)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level %d condition: %w", id, err)
		}
		breakeven, err := numberInt64(row.Breakeven)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level %d breakeven: %w", id, err)
		}
		lowest, err := numberInt64(row.Lowest)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level %d lowest: %w", id, err)
		}
		highest, err := numberInt64(row.Highest)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: level %d highest: %w", id, err)
		}
		levels = append(levels, DuobaoLevel{
			ID: id, Level: level, Money: money, Condition: condition,
			Breakeven: breakeven, Lowest: lowest, Highest: highest,
		})
	}
	gifts := make([]DuobaoGift, 0, len(typed.Gifts))
	for _, row := range typed.Gifts {
		rid, err := numberInt64(row.Rid)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: gift rid: %w", err)
		}
		level, err := numberInt64(row.Level)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: gift %d level: %w", rid, err)
		}
		rewardType, err := numberInt64(row.RewardType)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: gift %d rewardType: %w", rid, err)
		}
		rewards, err := tupleRewards(row.Rewards)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: gift %d rewards: %w", rid, err)
		}
		weight, err := numberInt64(row.Weight)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: gift %d weight: %w", rid, err)
		}
		num, err := numberInt64(row.Num)
		if err != nil {
			return DuobaoContent{}, fmt.Errorf("activity: decoding embedded duobao.json: gift %d num: %w", rid, err)
		}
		gifts = append(gifts, DuobaoGift{
			RID: rid, Level: level, RewardType: rewardType, Rewards: rewards,
			Text: row.Text, Weight: weight, Num: num, Icon: row.Icon,
		})
	}
	return DuobaoContent{Levels: levels, Gifts: gifts}, nil
}

func decodeSutra(raw []byte) (SutraContent, error) {
	typed, err := contentmeta.DecodeTableActivitySutra(raw)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: %w", err)
	}
	freeTimes, err := numberInt64(typed.Config.FreeTimes)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config freeTimes: %w", err)
	}
	refreshMoney, err := numberInt64(typed.Config.RefreshMoney)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config refreshMoney: %w", err)
	}
	buyTimes, err := numberInt64(typed.Config.BuyTimes)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config buyTimes: %w", err)
	}
	shopSell, err := numberRows(typed.Config.ShopSell)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config shopSell: %w", err)
	}
	refreshType, err := numberInt64(typed.Config.RefreshType)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config refreshType: %w", err)
	}
	refreshDiscount, err := numberInt64(typed.Config.RefreshDiscount)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config refreshDiscount: %w", err)
	}
	discounts, err := numberInt64(typed.Config.Discounts)
	if err != nil {
		return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config discounts: %w", err)
	}
	discountsNum := 0.0
	if raw := strings.TrimSpace(typed.Config.DiscountsNum.String()); raw != "" {
		parsed, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: config discountsNum: %w", parseErr)
		}
		discountsNum = parsed
	}
	config := SutraConfig{
		FreeTimes: freeTimes, RefreshMoney: refreshMoney, RefreshType: refreshType,
		RefreshDiscount: refreshDiscount, BuyTimes: buyTimes,
		Discounts: discounts, DiscountsNum: discountsNum, ShopSell: shopSell,
	}
	gifts := make([]SutraGift, 0, len(typed.Gifts))
	for _, row := range typed.Gifts {
		giftID, err := numberInt64(row.GiftId)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift giftId: %w", err)
		}
		number, err := numberInt64(row.Number)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d number: %w", giftID, err)
		}
		levelType, err := numberInt64(row.LevelType)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d levelType: %w", giftID, err)
		}
		inventory, err := numberInt64(row.Inventory)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d inventory: %w", giftID, err)
		}
		weight, err := numberInt64(row.Weight)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d weight: %w", giftID, err)
		}
		moneyNumber, err := numberInt64(row.MoneyNumber)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d moneyNumber: %w", giftID, err)
		}
		discountPrice, err := numberInt64(row.DiscountPrice)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d discountPrice: %w", giftID, err)
		}
		sell, err := numberInt64(row.Sell)
		if err != nil {
			return SutraContent{}, fmt.Errorf("activity: decoding embedded sutra.json: gift %d sell: %w", giftID, err)
		}
		gifts = append(gifts, SutraGift{
			GiftID: giftID, GoodsID: row.GoodsId, Number: number, LevelType: levelType,
			Inventory: inventory, Weight: weight, MoneyNumber: moneyNumber,
			OriginalCost: row.OriginalCost, DiscountPrice: discountPrice, Sell: sell,
		})
	}
	return SutraContent{Config: config, Gifts: gifts}, nil
}

func decodeSachet(raw []byte) (SachetContent, error) {
	typed, err := contentmeta.DecodeTableActivitySachet(raw)
	if err != nil {
		return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: %w", err)
	}
	levels := make([]SachetLevel, 0, len(typed.Levels))
	for _, row := range typed.Levels {
		level, err := numberInt64(row.Level)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: level: %w", err)
		}
		levelType, err := numberInt64(row.Type)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: level %d type: %w", level, err)
		}
		start, err := numberInt64s(row.StartTime)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: level %d startTime: %w", level, err)
		}
		end, err := numberInt64s(row.EndTime)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: level %d endTime: %w", level, err)
		}
		levels = append(levels, SachetLevel{
			Level: level, Type: levelType, Text: row.Text, StartTime: start, EndTime: end,
		})
	}
	gifts := make([]SachetGift, 0, len(typed.Gifts))
	for _, row := range typed.Gifts {
		id, err := numberInt64(row.Id)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: gift id: %w", err)
		}
		level, err := numberInt64(row.Level)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: gift %d level: %w", id, err)
		}
		price, err := numberInt64(row.Price)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: gift %d price: %w", id, err)
		}
		rewards, err := tupleRewards(row.Rewards)
		if err != nil {
			return SachetContent{}, fmt.Errorf("activity: decoding embedded sachet.json: gift %d rewards: %w", id, err)
		}
		gifts = append(gifts, SachetGift{ID: id, Level: level, Price: price, Text: row.Text, Rewards: rewards})
	}
	return SachetContent{Levels: levels, Gifts: gifts}, nil
}

func decodeDanqing(raw []byte) (DanqingContent, error) {
	typed, err := contentmeta.DecodeTableActivityDanqing(raw)
	if err != nil {
		return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: %w", err)
	}
	windows := make([]DanqingWindow, 0, len(typed.Windows))
	for _, row := range typed.Windows {
		id, err := numberInt64(row.Id)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: window id: %w", err)
		}
		start, err := numberInt64s(row.StartTime)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: window %d startTime: %w", id, err)
		}
		end, err := numberInt64s(row.EndTime)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: window %d endTime: %w", id, err)
		}
		pools, err := numberInt64s(row.PoolList)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: window %d poolList: %w", id, err)
		}
		windows = append(windows, DanqingWindow{
			ID: id, ActivityID: row.ActivityId, StartTime: start, EndTime: end, PoolList: pools,
		})
	}
	gifts := make([]DanqingGift, 0, len(typed.Gifts))
	for _, row := range typed.Gifts {
		id, err := numberInt64(row.Id)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift id: %w", err)
		}
		giftType, err := numberInt64(row.Type)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d type: %w", id, err)
		}
		condition, err := numberFloat64(row.Condition)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d condition: %w", id, err)
		}
		var discount *float64
		if row.Discount != "" {
			value, err := numberFloat64(row.Discount)
			if err != nil {
				return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d discount: %w", id, err)
			}
			discount = &value
		}
		number, err := numberInt64(row.Number)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d number: %w", id, err)
		}
		rewardNumber, err := numberInt64(row.RewardNumber)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d rewardNumber: %w", id, err)
		}
		reduplicate, err := numberInt64(row.Reduplicate)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d reduplicate: %w", id, err)
		}
		retrieval, err := numberInt64(row.Retrievaltype)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: gift %d retrievaltype: %w", id, err)
		}
		gifts = append(gifts, DanqingGift{
			ID: id, Type: giftType, Money: row.Money, Condition: condition, Discount: discount,
			Number: number, RewardNumber: rewardNumber, JackpotID: row.JackpotId,
			Reduplicate: reduplicate, Retrieval: retrieval, Text: row.Text,
		})
	}
	pools := make([]DanqingPool, 0, len(typed.Pools))
	for _, row := range typed.Pools {
		rid, err := numberInt64(row.Rid)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: pool rid: %w", err)
		}
		gifts, err := tupleRewards(row.Gifts)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: pool %d gifts: %w", rid, err)
		}
		weight, err := numberFloat64(row.Weight)
		if err != nil {
			return DanqingContent{}, fmt.Errorf("activity: decoding embedded danqing.json: pool %d weight: %w", rid, err)
		}
		pools = append(pools, DanqingPool{RID: rid, JackpotID: row.JackpotId, Gifts: gifts, Weight: weight})
	}
	return DanqingContent{Windows: windows, Gifts: gifts, Pools: pools}, nil
}

func decodeTraining(raw []byte) (TrainingContent, error) {
	typed, err := contentmeta.DecodeTableActivityTraining(raw)
	if err != nil {
		return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: %w", err)
	}
	activities := make([]TrainingActivity, 0, len(typed.Activities))
	for _, row := range typed.Activities {
		id, err := numberInt64(row.Id)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: activity id: %w", err)
		}
		refreshMoney, err := numberInt64(row.RefreshMoney)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: activity %d refreshMoney: %w", id, err)
		}
		taskTimes, err := numberInt64(row.TaskTimes)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: activity %d taskTimes: %w", id, err)
		}
		levelID, err := numberInt64s(row.LevelId)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: activity %d levelId: %w", id, err)
		}
		activities = append(activities, TrainingActivity{
			ID: id, ActivityID: row.ActivityId, RefreshMoney: refreshMoney,
			TaskTimes: taskTimes, LevelID: levelID,
		})
	}
	tasks := make([]TrainingTask, 0, len(typed.Tasks))
	for _, row := range typed.Tasks {
		id, err := numberInt64(row.Id)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: task id: %w", err)
		}
		cnum, err := numberInt64(row.Cnumber)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: task %d cnumber: %w", id, err)
		}
		needPoints, err := numberInt64(row.Needpoints)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: task %d needpoints: %w", id, err)
		}
		weight, err := numberInt64(row.Weight)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: task %d weight: %w", id, err)
		}
		tasks = append(tasks, TrainingTask{
			ID: id, TaskType: row.Tasktype, Name: row.Name, Desc: row.Desc,
			CNum: cnum, NeedPoints: needPoints, Weight: weight,
			StartTime: row.Starttime, EndTime: row.Endtime,
		})
	}
	tiers := make([]TrainingTier, 0, len(typed.Tiers))
	for _, row := range typed.Tiers {
		id, err := numberInt64(row.Id)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: tier id: %w", err)
		}
		needPoints, err := numberInt64(row.Needpoints)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: tier %d needpoints: %w", id, err)
		}
		giftIDs, err := numberInt64s(row.GiftIds)
		if err != nil {
			return TrainingContent{}, fmt.Errorf("activity: decoding embedded training.json: tier %d giftIds: %w", id, err)
		}
		tiers = append(tiers, TrainingTier{ID: id, NeedPoints: needPoints, GiftIDs: giftIDs})
	}
	gifts := make(map[string][][]any)
	if err := forTaggedFields(reflect.ValueOf(typed.Gifts), func(key string, field reflect.Value) error {
		rows, err := tupleRewards(field.Interface().([]contentmeta.Tuple2[string, json.Number]))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded training.json: gifts %s: %w", key, err)
		}
		gifts[key] = rows
		return nil
	}); err != nil {
		return TrainingContent{}, err
	}
	return TrainingContent{Activities: activities, Tasks: tasks, Tiers: tiers, Gifts: gifts}, nil
}

func decodeToast(raw []byte) (FestivalContent, error) {
	typed, err := contentmeta.DecodeTableActivityToast(raw)
	if err != nil {
		return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: %w", err)
	}
	tiers := make([]FestivalTier, 0, len(typed.Tiers))
	for _, row := range typed.Tiers {
		rid, err := numberInt64(row.Rid)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: tier rid: %w", err)
		}
		rtype, err := numberInt64(row.Rtype)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: tier %d rtype: %w", rid, err)
		}
		awardLim, err := numberInt64(row.AwardLimit)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: tier %d award_limit: %w", rid, err)
		}
		giftIDs, err := numberInt64s(row.GiftIds)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: tier %d gift_ids: %w", rid, err)
		}
		level, err := numberInt64(row.Level)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: tier %d level: %w", rid, err)
		}
		tiers = append(tiers, FestivalTier{
			RID: rid, RType: rtype, AwardLim: awardLim, GiftIDs: giftIDs, Level: level,
		})
	}
	gifts, err := festivalGifts(reflect.ValueOf(typed.Gifts), "toast.json")
	if err != nil {
		return FestivalContent{}, err
	}
	jackpot := make([]JackpotRow, 0, len(typed.Jackpot))
	for _, row := range typed.Jackpot {
		id, err := numberInt64(row.Id)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: jackpot id: %w", err)
		}
		number, err := numberInt64(row.Number)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: jackpot %d number: %w", id, err)
		}
		prob, err := numberInt64(row.Prob)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded toast.json: jackpot %d prob: %w", id, err)
		}
		jackpot = append(jackpot, JackpotRow{ID: id, GoodsID: row.GoodsId, Number: number, Prob: prob})
	}
	return FestivalContent{Tiers: tiers, Gifts: gifts, Jackpot: jackpot}, nil
}

func decodeNian(raw []byte) (FestivalContent, error) {
	typed, err := contentmeta.DecodeTableActivityNian(raw)
	if err != nil {
		return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: %w", err)
	}
	tiers := make([]FestivalTier, 0, len(typed.Tiers))
	for _, row := range typed.Tiers {
		rid, err := numberInt64(row.Rid)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: tier rid: %w", err)
		}
		rtype, err := numberInt64(row.Rtype)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: tier %d rtype: %w", rid, err)
		}
		awardLim, err := numberInt64(row.AwardLimit)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: tier %d award_limit: %w", rid, err)
		}
		giftIDs, err := numberInt64s(row.GiftIds)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: tier %d gift_ids: %w", rid, err)
		}
		level, err := numberInt64(row.Level)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: tier %d level: %w", rid, err)
		}
		tiers = append(tiers, FestivalTier{
			RID: rid, RType: rtype, AwardLim: awardLim, GiftIDs: giftIDs, Level: level,
		})
	}
	gifts, err := festivalGifts(reflect.ValueOf(typed.Gifts), "nian.json")
	if err != nil {
		return FestivalContent{}, err
	}
	jackpot := make([]JackpotRow, 0, len(typed.Jackpot))
	for _, row := range typed.Jackpot {
		id, err := numberInt64(row.Id)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: jackpot id: %w", err)
		}
		number, err := numberInt64(row.Number)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: jackpot %d number: %w", id, err)
		}
		prob, err := numberInt64(row.Prob)
		if err != nil {
			return FestivalContent{}, fmt.Errorf("activity: decoding embedded nian.json: jackpot %d prob: %w", id, err)
		}
		jackpot = append(jackpot, JackpotRow{ID: id, GoodsID: row.GoodsId, Number: number, Prob: prob})
	}
	return FestivalContent{Tiers: tiers, Gifts: gifts, Jackpot: jackpot}, nil
}

func decodeCuilian(raw []byte) (CuilianContent, error) {
	typed, err := contentmeta.DecodeTableActivityCuilian(raw)
	if err != nil {
		return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: %w", err)
	}
	limit, err := numberInt64(typed.IntegralLimit)
	if err != nil {
		return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: integralLimit: %w", err)
	}
	gifts := make([]CuilianGift, 0, len(typed.Gifts))
	for _, row := range typed.Gifts {
		id, err := numberInt64(row.Id)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift id: %w", err)
		}
		rewards, err := tupleRewards(row.Rewards)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift %d rewards: %w", id, err)
		}
		originalPrice, err := numberInt64(row.OriginalPrice)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift %d originalPrice: %w", id, err)
		}
		needYuanbao, err := numberInt64(row.NeedYuanbao)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift %d needYuanbao: %w", id, err)
		}
		needIntegra, err := numberInt64(row.NeedIntegra)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift %d needIntegra: %w", id, err)
		}
		inventory, err := numberInt64(row.Inventory)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift %d inventory: %w", id, err)
		}
		whetherSell, err := numberInt64(row.WhetherSell)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: gift %d whetherSell: %w", id, err)
		}
		gifts = append(gifts, CuilianGift{
			ID: id, Type: row.Type, Name: row.Name, Rewards: rewards,
			OriginalPrice: originalPrice, NeedYuanbao: needYuanbao, NeedIntegra: needIntegra,
			Inventory: inventory, WhetherSell: whetherSell,
		})
	}
	exchanges := make([]CuilianExchange, 0, len(typed.Exchanges))
	for _, row := range typed.Exchanges {
		id, err := numberInt64(row.Id)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: exchange id: %w", err)
		}
		integral, err := numberInt64(row.Integral)
		if err != nil {
			return CuilianContent{}, fmt.Errorf("activity: decoding embedded cuilian.json: exchange %d integral: %w", id, err)
		}
		exchanges = append(exchanges, CuilianExchange{
			ID: id, Type: row.Type, GoodsID: row.GoodsId, Integral: integral,
		})
	}
	return CuilianContent{IntegralLimit: limit, Gifts: gifts, Exchanges: exchanges}, nil
}

func decodeLuck(raw []byte) (LuckContent, error) {
	typed, err := contentmeta.DecodeTableActivityLuck(raw)
	if err != nil {
		return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %w", err)
	}
	configs := make([]LuckConfig, 0, len(typed.Configs))
	for _, row := range typed.Configs {
		free, err := numberInt64(row.FreeTimes)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s freeTimes: %w", row.ActivityId, err)
		}
		refreshCost, err := numberInt64(row.RefreshCost)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s refreshCost: %w", row.ActivityId, err)
		}
		menpai, err := numberInt64(row.MenpaiNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s menpaiNum: %w", row.ActivityId, err)
		}
		precious, err := numberInt64(row.PreciousNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s preciousNum: %w", row.ActivityId, err)
		}
		rare, err := numberInt64(row.RareNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s rareNum: %w", row.ActivityId, err)
		}
		ordinary, err := numberInt64(row.OrdinaryNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s ordinaryNum: %w", row.ActivityId, err)
		}
		maxLimit, err := numberInt64(row.MaxLimit)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s maxLimit: %w", row.ActivityId, err)
		}
		discount, err := numberInt64(row.DiscountId)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: %s discountId: %w", row.ActivityId, err)
		}
		configs = append(configs, LuckConfig{
			ActivityID: row.ActivityId, FreeTimes: free, RefreshCurrency: row.RefreshCurrency,
			RefreshCost: refreshCost, MenpaiNum: menpai, PreciousNum: precious,
			RareNum: rare, OrdinaryNum: ordinary, MaxLimit: maxLimit, DiscountID: discount,
		})
	}
	rewards := make([]LuckReward, 0, len(typed.Rewards))
	for _, row := range typed.Rewards {
		rid, err := numberInt64(row.Rid)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: reward rid: %w", err)
		}
		rtype, err := numberInt64(row.Rtype)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: reward %d rtype: %w", rid, err)
		}
		constraint, err := numberInt64(row.ConstraintType)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: reward %d constraintType: %w", rid, err)
		}
		number, err := numberInt64(row.Number)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: reward %d number: %w", rid, err)
		}
		cost, err := numberInt64(row.BuyCost)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: reward %d buyCost: %w", rid, err)
		}
		rewards = append(rewards, LuckReward{
			RID: rid, RType: rtype, ConstraintType: constraint, LimitParam: row.LimitParameter,
			GoodsID: row.GoodsId, Name: row.Name, Describe: row.Describe, Number: number,
			BuyCurrency: row.BuyCurrency, BuyCost: cost,
		})
	}
	discounts := make([]LuckDiscount, 0, len(typed.Discounts))
	for _, row := range typed.Discounts {
		id, err := numberInt64(row.Id)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: discount id: %w", err)
		}
		discountID, err := numberInt64(row.DiscountId)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: discount %d discountId: %w", id, err)
		}
		rate, err := numberFloat64(row.Rate)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: discount %d rate: %w", id, err)
		}
		probability, err := numberInt64(row.Probability)
		if err != nil {
			return LuckContent{}, fmt.Errorf("activity: decoding embedded luck.json: discount %d probability: %w", id, err)
		}
		discounts = append(discounts, LuckDiscount{
			ID: id, DiscountID: discountID, Rate: rate, Probability: probability,
		})
	}
	return LuckContent{Configs: configs, Rewards: rewards, Discounts: discounts}, nil
}

func decodeDailypay(raw []byte) (DailypayContent, error) {
	typed, err := contentmeta.DecodeTableActivityDailypay(raw)
	if err != nil {
		return DailypayContent{}, fmt.Errorf("activity: decoding embedded dailypay.json: %w", err)
	}
	tiers := make([]DailypayTier, 0, len(typed.Tiers))
	for _, row := range typed.Tiers {
		id, err := numberInt64(row.Id)
		if err != nil {
			return DailypayContent{}, fmt.Errorf("activity: decoding embedded dailypay.json: tier id: %w", err)
		}
		money, err := numberInt64(row.Money)
		if err != nil {
			return DailypayContent{}, fmt.Errorf("activity: decoding embedded dailypay.json: tier %d money: %w", id, err)
		}
		gifts, err := numberRows(row.Gifts)
		if err != nil {
			return DailypayContent{}, fmt.Errorf("activity: decoding embedded dailypay.json: tier %d gifts: %w", id, err)
		}
		tiers = append(tiers, DailypayTier{ID: id, Money: money, Gifts: gifts})
	}
	gifts := make(map[string]DailypayGift)
	if err := forTaggedFields(reflect.ValueOf(typed.Gifts), func(key string, field reflect.Value) error {
		giftType, err := numberInt64(field.FieldByName("Type").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded dailypay.json: gift %s type: %w", key, err)
		}
		goods, err := numberInt64s(field.FieldByName("Goods").Interface().([]json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded dailypay.json: gift %s goods: %w", key, err)
		}
		gifts[key] = DailypayGift{
			Name: field.FieldByName("Name").String(), Type: giftType,
			Icon: field.FieldByName("Icon").String(), Goods: goods,
		}
		return nil
	}); err != nil {
		return DailypayContent{}, err
	}
	goods := make(map[string]DailypayGood)
	if err := forTaggedFields(reflect.ValueOf(typed.Goods), func(key string, field reflect.Value) error {
		num, err := numberInt64(field.FieldByName("Num").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded dailypay.json: goods %s num: %w", key, err)
		}
		weight, err := numberInt64(field.FieldByName("Weight").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded dailypay.json: goods %s weight: %w", key, err)
		}
		goods[key] = DailypayGood{
			ID: field.FieldByName("Id").String(), Num: num, Weight: weight,
		}
		return nil
	}); err != nil {
		return DailypayContent{}, err
	}
	return DailypayContent{Tiers: tiers, Gifts: gifts, Goods: goods}, nil
}

func decodeFistShop(raw []byte) (FistShopContent, error) {
	typed, err := contentmeta.DecodeTableActivityFistshop(raw)
	if err != nil {
		return FistShopContent{}, fmt.Errorf("activity: decoding embedded fistshop.json: %w", err)
	}
	minLimit, err := numberInt64(typed.Cost.Minlimit)
	if err != nil {
		return FistShopContent{}, fmt.Errorf("activity: decoding embedded fistshop.json: cost minlimit: %w", err)
	}
	maxLimit, err := numberInt64(typed.Cost.Maxlimit)
	if err != nil {
		return FistShopContent{}, fmt.Errorf("activity: decoding embedded fistshop.json: cost maxlimit: %w", err)
	}
	multiple, err := numberInt64(typed.Cost.Multiple)
	if err != nil {
		return FistShopContent{}, fmt.Errorf("activity: decoding embedded fistshop.json: cost multiple: %w", err)
	}
	costRewards, err := tupleRewards(typed.Cost.Rewards)
	if err != nil {
		return FistShopContent{}, fmt.Errorf("activity: decoding embedded fistshop.json: cost rewards: %w", err)
	}
	cost := FistCost{
		MinLimit: minLimit, MaxLimit: maxLimit, Multiple: multiple,
		Rewards: costRewards, Icon: typed.Cost.Icon,
	}
	days := make(map[string]FistDay)
	if err := forTaggedFields(reflect.ValueOf(typed.Days), func(key string, field reflect.Value) error {
		id, err := numberInt64(field.FieldByName("Id").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded fistshop.json: day %s id: %w", key, err)
		}
		discount, err := numberInt64(field.FieldByName("Discount").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded fistshop.json: day %s discount: %w", key, err)
		}
		probability, err := numberInt64s(field.FieldByName("Probability").Interface().([]json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded fistshop.json: day %s probability: %w", key, err)
		}
		bonus, err := numberInt64s(field.FieldByName("Bonus").Interface().([]json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded fistshop.json: day %s bonus: %w", key, err)
		}
		rewards, err := tupleRewards(field.FieldByName("Rewards").Interface().([]contentmeta.Tuple2[string, json.Number]))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded fistshop.json: day %s rewards: %w", key, err)
		}
		days[key] = FistDay{
			ID: id, Discount: discount, Probability: probability, Bonus: bonus, Rewards: rewards,
		}
		return nil
	}); err != nil {
		return FistShopContent{}, err
	}
	rewards := make(map[string]FistReward)
	if err := forTaggedFields(reflect.ValueOf(typed.Rewards), func(key string, field reflect.Value) error {
		price, err := numberInt64(field.FieldByName("Price").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("activity: decoding embedded fistshop.json: reward %s price: %w", key, err)
		}
		rewards[key] = FistReward{Price: price, GoodsID: field.FieldByName("GoodsId").String()}
		return nil
	}); err != nil {
		return FistShopContent{}, err
	}
	return FistShopContent{Days: days, Cost: cost, Rewards: rewards}, nil
}

func decodeCurrencies(raw []byte) (map[string]CurrencyMeta, error) {
	typed, err := contentmeta.DecodeTableActivityCurrencies(raw)
	if err != nil {
		return nil, fmt.Errorf("activity: decoding embedded currencies.json: %w", err)
	}
	out := make(map[string]CurrencyMeta)
	if err := forTaggedFields(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		out[key] = CurrencyMeta{
			Name: field.FieldByName("Name").String(), Icon: field.FieldByName("Icon").String(),
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func festivalGifts(value reflect.Value, name string) (map[string][]RewardPair, error) {
	out := make(map[string][]RewardPair)
	if err := forTaggedFields(value, func(key string, field reflect.Value) error {
		rows := make([]RewardPair, 0, field.Len())
		for i := range field.Len() {
			row := field.Index(i)
			num, err := numberInt64(row.FieldByName("Num").Interface().(json.Number))
			if err != nil {
				return fmt.Errorf("activity: decoding embedded %s: gift %s row %d num: %w", name, key, i, err)
			}
			rows = append(rows, RewardPair{ID: row.FieldByName("Id").String(), Num: num})
		}
		out[key] = rows
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func forTaggedFields(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("activity: generated map value is %s, want struct", value.Kind())
	}
	valueType := value.Type()
	for i := range value.NumField() {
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

func tupleRewards(rows []contentmeta.Tuple2[string, json.Number]) ([][]any, error) {
	if rows == nil {
		return nil, nil
	}
	out := make([][]any, 0, len(rows))
	for i, row := range rows {
		num, err := numberFloat64(row.Second)
		if err != nil {
			return nil, fmt.Errorf("reward %d: %w", i, err)
		}
		out = append(out, []any{row.First, num})
	}
	return out, nil
}

func tuplePair(row contentmeta.Tuple2[string, json.Number]) ([]any, error) {
	num, err := numberFloat64(row.Second)
	if err != nil {
		return nil, err
	}
	return []any{row.First, num}, nil
}

func anyArray(value any) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	rows, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("gift is %T, want array", value)
	}
	return rows, nil
}

func numberRows(rows [][]json.Number) ([][]any, error) {
	if rows == nil {
		return nil, nil
	}
	out := make([][]any, 0, len(rows))
	for i, row := range rows {
		if row == nil {
			out = append(out, nil)
			continue
		}
		values := make([]any, len(row))
		for j, number := range row {
			value, err := numberFloat64(number)
			if err != nil {
				return nil, fmt.Errorf("row %d value %d: %w", i, j, err)
			}
			values[j] = value
		}
		out = append(out, values)
	}
	return out, nil
}

func numberInt64s(numbers []json.Number) ([]int64, error) {
	if numbers == nil {
		return nil, nil
	}
	out := make([]int64, 0, len(numbers))
	for i, number := range numbers {
		value, err := numberInt64(number)
		if err != nil {
			return nil, fmt.Errorf("value %d: %w", i, err)
		}
		out = append(out, value)
	}
	return out, nil
}

func numberInt64(number json.Number) (int64, error) {
	if number == "" {
		return 0, nil
	}
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func numberFloat64(number json.Number) (float64, error) {
	if number == "" {
		return 0, nil
	}
	value, err := number.Float64()
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", number.String(), err)
	}
	return value, nil
}
