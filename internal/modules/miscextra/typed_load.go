package miscextra

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeFamilies(raw []byte) ([]*family, error) {
	typed, err := contentmeta.DecodeTableMiscextraFamilies(raw)
	if err != nil {
		return nil, fmt.Errorf("miscextra: decoding families: %w", err)
	}
	out := make([]*family, 0, len(typed.Families))
	for _, row := range typed.Families {
		out = append(out, &family{ID: row.Id, Name: row.Name})
	}
	return out, nil
}

func decodeBarter(raw []byte) ([]*shelf, []*commodity, error) {
	typed, err := contentmeta.DecodeTableMiscextraBarter(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("miscextra: decoding barter: %w", err)
	}
	shelves := make([]*shelf, 0, len(typed.Shelves))
	for _, row := range typed.Shelves {
		count, err := extraInt(row.PurchaseCount)
		if err != nil {
			return nil, nil, fmt.Errorf("miscextra: shelf %s purchaseCount: %w", row.Id, err)
		}
		shopList, err := extraInts(row.ShopList)
		if err != nil {
			return nil, nil, fmt.Errorf("miscextra: shelf %s shopList: %w", row.Id, err)
		}
		shelves = append(shelves, &shelf{ID: row.Id, PurchaseCount: count, ShopList: shopList})
	}
	commodities := make([]*commodity, 0, len(typed.Commodities))
	for _, row := range typed.Commodities {
		id, err := extraInt(row.Commodity)
		if err != nil {
			return nil, nil, fmt.Errorf("miscextra: commodity id: %w", err)
		}
		unlock, err := extraPairArrays(row.UnlockCondition)
		if err != nil {
			return nil, nil, fmt.Errorf("miscextra: commodity %d unlockCondition: %w", id, err)
		}
		cons, err := extraPairArrays(row.ConsList)
		if err != nil {
			return nil, nil, fmt.Errorf("miscextra: commodity %d consList: %w", id, err)
		}
		get, err := extraPairArrays(row.GetList)
		if err != nil {
			return nil, nil, fmt.Errorf("miscextra: commodity %d getList: %w", id, err)
		}
		commodities = append(commodities, &commodity{
			Commodity: id, TitleText: row.TitleText, ContentText: row.ContentText,
			UnlockText: row.UnlockText, UnlockCondition: unlock, ConsList: cons, GetList: get,
		})
	}
	return shelves, commodities, nil
}

func decodeYashiGifts(raw []byte) ([]*yashiGood, error) {
	typed, err := contentmeta.DecodeTableMiscextraYashiGifts(raw)
	if err != nil {
		return nil, fmt.Errorf("miscextra: decoding yashi gifts: %w", err)
	}
	out := make([]*yashiGood, 0, len(typed.Gifts))
	for _, row := range typed.Gifts {
		id, err := extraInt(row.Id)
		if err != nil {
			return nil, fmt.Errorf("miscextra: yashi gift id: %w", err)
		}
		cost, err := extraInt(row.Cost)
		if err != nil {
			return nil, fmt.Errorf("miscextra: yashi gift %d cost: %w", id, err)
		}
		out = append(out, &yashiGood{ID: id, GoodsID: row.GoodsId, Cost: cost})
	}
	return out, nil
}

func decodeRecharge(raw []byte) ([]*rechargeGift, map[string]*rechargeGoods, []*rechargeTier, error) {
	typed, err := contentmeta.DecodeTableMiscextraRecharge(raw)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("miscextra: decoding recharge: %w", err)
	}
	gifts := make([]*rechargeGift, 0, len(typed.GiftList))
	for _, row := range typed.GiftList {
		id, err := extraInt(row.GiftId)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: recharge gift id: %w", err)
		}
		giftType, err := extraInt(row.GiftType)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: recharge gift %d type: %w", id, err)
		}
		rids, err := extraInts(row.RidList)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: recharge gift %d ridList: %w", id, err)
		}
		gifts = append(gifts, &rechargeGift{
			GiftID: id, GiftName: row.GiftName, GiftIcon: row.GiftIcon,
			GiftType: giftType, RidList: rids,
		})
	}
	goodsList := map[string]*rechargeGoods{}
	if err := eachExtraField(reflect.ValueOf(typed.GoodsList), func(key string, field reflect.Value) error {
		num, err := extraInt(field.FieldByName("Num").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("miscextra: recharge goods %s num: %w", key, err)
		}
		weight, err := extraInt(field.FieldByName("Weight").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("miscextra: recharge goods %s weight: %w", key, err)
		}
		goodsList[key] = &rechargeGoods{
			GoodsID: field.FieldByName("GoodsId").String(), Num: num, Weight: weight,
		}
		return nil
	}); err != nil {
		return nil, nil, nil, err
	}
	tiers := make([]*rechargeTier, 0, len(typed.Tiers))
	for _, row := range typed.Tiers {
		id, err := extraInt(row.Id)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: recharge tier id: %w", err)
		}
		needMoney, err := extraInt(row.NeedMoney)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: recharge tier %d needMoney: %w", id, err)
		}
		gift := make([][2]any, 0, len(row.Gift))
		for _, pair := range row.Gift {
			if len(pair) < 2 {
				return nil, nil, nil, fmt.Errorf("miscextra: recharge tier %d gift pair needs two elements", id)
			}
			gift = append(gift, [2]any{pair[0], pair[1]})
		}
		tiers = append(tiers, &rechargeTier{ID: id, NeedMoney: needMoney, Gift: gift})
	}
	return gifts, goodsList, tiers, nil
}

func decodeChallenge(raw []byte) ([]*challengeActivity, []*challengeTask, []*challengeCondition, error) {
	typed, err := contentmeta.DecodeTableMiscextraChallengeTasks(raw)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("miscextra: decoding challenge tasks: %w", err)
	}
	activities := make([]*challengeActivity, 0, len(typed.Activities))
	for _, row := range typed.Activities {
		id, err := extraInt(row.Id)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge activity id: %w", err)
		}
		start, err := extraInts(row.Start)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge activity %d start: %w", id, err)
		}
		end, err := extraInts(row.End)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge activity %d end: %w", id, err)
		}
		tasks, err := extraInts(row.TaskList)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge activity %d taskList: %w", id, err)
		}
		activities = append(activities, &challengeActivity{
			ID: id, ActID: row.ActId, Start: start, End: end, TaskList: tasks,
		})
	}
	tasks := make([]*challengeTask, 0, len(typed.Tasks))
	for _, row := range typed.Tasks {
		id, err := extraInt(row.Id)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge task id: %w", err)
		}
		rewards, err := extraPairArray2(row.Rewards)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge task %d rewards: %w", id, err)
		}
		condition, _ := row.Condition.([]any)
		tasks = append(tasks, &challengeTask{
			ID: id, Title: row.Title, Desc: row.Desc, Rewards: rewards, Condition: condition,
		})
	}
	conditions := make([]*challengeCondition, 0, len(typed.Conditions))
	for _, row := range typed.Conditions {
		id, err := extraInt(row.Id)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge condition id: %w", err)
		}
		times, err := extraInt(row.Times)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("miscextra: challenge condition %d times: %w", id, err)
		}
		conditions = append(conditions, &challengeCondition{
			ID: id, Text: row.Text, FBID: row.Fbid, Times: times,
		})
	}
	return activities, tasks, conditions, nil
}

func decodeGoodsMap(raw []byte) (map[string]*goodsRef, error) {
	typed, err := contentmeta.DecodeTableMiscextraGoodsMap(raw)
	if err != nil {
		return nil, fmt.Errorf("miscextra: decoding goods map: %w", err)
	}
	out := map[string]*goodsRef{}
	if err := eachExtraField(reflect.ValueOf(typed.Goods), func(key string, field reflect.Value) error {
		itype, err := extraInt(field.FieldByName("Itype").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("miscextra: goods %s itype: %w", key, err)
		}
		out[key] = &goodsRef{
			ItemID: field.FieldByName("ItemId").String(),
			IType:  itype, Name: field.FieldByName("Name").String(),
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeBoards(raw []byte) ([]descTier, []descTier, []descTier, error) {
	typed, err := contentmeta.DecodeTableMiscextraBoards(raw)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("miscextra: decoding boards: %w", err)
	}
	convert := func(rows []struct {
		Score json.Number `json:"score"`
		Text  string      `json:"text"`
	}) ([]descTier, error) {
		out := make([]descTier, 0, len(rows))
		for _, row := range rows {
			score, err := extraInt(row.Score)
			if err != nil {
				return nil, err
			}
			out = append(out, descTier{Score: score, Text: row.Text})
		}
		return out, nil
	}
	kongfu, err := convert(typed.KongfuDesc)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("miscextra: kongfuDesc: %w", err)
	}
	money, err := convert(typed.MoneyDesc)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("miscextra: moneyDesc: %w", err)
	}
	yueli, err := convert(typed.YueliDesc)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("miscextra: yueliDesc: %w", err)
	}
	return kongfu, money, yueli, nil
}

func extraPairArray2(pairs []contentmeta.Tuple2[string, json.Number]) ([][2]any, error) {
	out := make([][2]any, 0, len(pairs))
	for i, pair := range pairs {
		if _, err := extraInt(pair.Second); err != nil {
			return nil, fmt.Errorf("pair %d: %w", i, err)
		}
		out = append(out, [2]any{pair.First, pair.Second})
	}
	return out, nil
}

func extraPairArrays(pairs []contentmeta.Tuple2[string, json.Number]) ([][]any, error) {
	out := make([][]any, 0, len(pairs))
	for i, pair := range pairs {
		if _, err := extraInt(pair.Second); err != nil {
			return nil, fmt.Errorf("pair %d: %w", i, err)
		}
		out = append(out, []any{pair.First, pair.Second})
	}
	return out, nil
}

func extraInts(numbers []json.Number) ([]int64, error) {
	out := make([]int64, 0, len(numbers))
	for i, number := range numbers {
		value, err := extraInt(number)
		if err != nil {
			return nil, fmt.Errorf("element %d: %w", i, err)
		}
		out = append(out, value)
	}
	return out, nil
}

func extraInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func eachExtraField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("miscextra: generated map value is %s, want struct", value.Kind())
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
