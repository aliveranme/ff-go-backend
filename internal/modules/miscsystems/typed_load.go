package miscsystems

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeContent(raw []byte) (*Content, error) {
	typed, err := contentmeta.DecodeTableMiscsystemsMiscsystems(raw)
	if err != nil {
		return nil, fmt.Errorf("miscsystems: decoding embedded content: %w", err)
	}

	coolDown, err := miscsystemsInt(typed.CoolDown)
	if err != nil {
		return nil, fmt.Errorf("miscsystems: decoding embedded content: coolDown: %w", err)
	}

	viewRewards := make([]ViewReward, 0, len(typed.ViewRewards))
	for _, row := range typed.ViewRewards {
		number, err := miscsystemsInt(row.Number)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: viewReward %s number: %w", row.ItemId, err)
		}
		itemType, err := miscsystemsInt(row.ItemType)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: viewReward %s itemType: %w", row.ItemId, err)
		}
		awardType, err := miscsystemsInt(row.AwardType)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: viewReward %s awardType: %w", row.ItemId, err)
		}
		maxTimes, err := miscsystemsInt(row.MaxTimes)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: viewReward %s maxTimes: %w", row.ItemId, err)
		}
		needSecurities, err := miscsystemsInt(row.NeedSecurities)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: viewReward %s needSecurities: %w", row.ItemId, err)
		}
		id, err := miscsystemsInt(row.Id)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: viewReward %s id: %w", row.ItemId, err)
		}
		viewRewards = append(viewRewards, ViewReward{
			ID:             id,
			ItemID:         row.ItemId,
			Name:           row.Name,
			Number:         number,
			Icon:           row.Icon,
			ItemType:       itemType,
			AwardType:      awardType,
			MaxTimes:       maxTimes,
			NeedSecurities: needSecurities,
		})
	}

	maskRandomGroups := make([]MaskGroup, 0, len(typed.MaskRandomGroups))
	for _, group := range typed.MaskRandomGroups {
		items := make([]MaskItem, 0, len(group.List))
		for _, item := range group.List {
			items = append(items, MaskItem{ID: item.Id, Odds: item.Odds})
		}
		maskRandomGroups = append(maskRandomGroups, MaskGroup{Name: group.Name, List: items})
	}

	paySeries := make([]PaySeries, 0, len(typed.PaySeries))
	for _, series := range typed.PaySeries {
		masks := make([]PayMask, 0, len(series.List))
		for _, mask := range series.List {
			id, err := miscsystemsInt(mask.Id)
			if err != nil {
				return nil, fmt.Errorf("miscsystems: decoding embedded content: payMask %s id: %w", mask.GoodsId, err)
			}
			conditions := make([][2]any, 0, len(mask.Conditions))
			for index, condition := range mask.Conditions {
				if len(condition) < 2 {
					return nil, fmt.Errorf("miscsystems: decoding embedded content: payMask %d condition %d needs two elements", id, index)
				}
				first, err := miscsystemsInt(condition[0])
				if err != nil {
					return nil, fmt.Errorf("miscsystems: decoding embedded content: payMask %d condition %d[0]: %w", id, index, err)
				}
				second, err := miscsystemsInt(condition[1])
				if err != nil {
					return nil, fmt.Errorf("miscsystems: decoding embedded content: payMask %d condition %d[1]: %w", id, index, err)
				}
				conditions = append(conditions, [2]any{first, second})
			}
			masks = append(masks, PayMask{ID: id, GoodsID: mask.GoodsId, Conditions: conditions})
		}
		paySeries = append(paySeries, PaySeries{Name: series.Name, List: masks})
	}

	maskGifts := make([]MaskGift, 0, len(typed.MaskGifts))
	for _, row := range typed.MaskGifts {
		id, err := miscsystemsInt(row.Id)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: maskGift %s id: %w", row.GoodsId, err)
		}
		rewardsDays, err := miscsystemsInt(row.Rewardsdays)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: maskGift %d rewardsdays: %w", id, err)
		}
		beginTime, err := miscsystemsInt(row.Begintime)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: maskGift %d begintime: %w", id, err)
		}
		finishTime, err := miscsystemsInt(row.Finishtime)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: maskGift %d finishtime: %w", id, err)
		}
		limit, err := miscsystemsInt(row.Limit)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: maskGift %d limit: %w", id, err)
		}
		rewards, err := miscsystemsRewards(row.Rewards)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: maskGift %d rewards: %w", id, err)
		}
		maskGifts = append(maskGifts, MaskGift{
			ID:          id,
			GoodsID:     row.GoodsId,
			Rewards:     rewards,
			RewardsDays: rewardsDays,
			BeginTime:   beginTime,
			FinishTime:  finishTime,
			Limit:       limit,
		})
	}

	guanzhiTitles := make([]GuanzhiTitle, 0, len(typed.GuanzhiTitles))
	for _, row := range typed.GuanzhiTitles {
		id, err := miscsystemsInt(row.Id)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: guanzhiTitle id: %w", err)
		}
		titleType, err := miscsystemsInt(row.Type)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: guanzhiTitle %d type: %w", id, err)
		}
		integral, err := miscsystemsInt(row.Integral)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: guanzhiTitle %d integral: %w", id, err)
		}
		number, err := miscsystemsInt(row.Number)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: guanzhiTitle %d number: %w", id, err)
		}
		guanzhiTitles = append(guanzhiTitles, GuanzhiTitle{
			ID: id, Type: titleType, Integral: integral, Number: number, Text: row.Text,
		})
	}

	youxiaLevels := make([]YouxiaLevel, 0, len(typed.YouxiaLevels))
	for _, row := range typed.YouxiaLevels {
		id, err := miscsystemsInt(row.Id)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: youxiaLevel id: %w", err)
		}
		count, err := miscsystemsInt(row.Count)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: youxiaLevel %d count: %w", id, err)
		}
		mcMrestrict, err := miscsystemsInt(row.Mcmrestrict)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: youxiaLevel %d mcmrestrict: %w", id, err)
		}
		unlockCondition, err := miscsystemsPairs(row.Unlockcondition)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: youxiaLevel %d unlockcondition: %w", id, err)
		}
		youxiaLevels = append(youxiaLevels, YouxiaLevel{
			ID: id, Count: count, McMrestrict: mcMrestrict, UnlockCondition: unlockCondition,
		})
	}

	breakThroughItems := map[string]BTItem{}
	if err := eachMiscsystemsField(reflect.ValueOf(typed.BreakThroughItems), func(key string, field reflect.Value) error {
		breakThroughItems[key] = BTItem{
			Name: field.FieldByName("Name").String(),
			Type: field.FieldByName("Type").String(),
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("miscsystems: decoding embedded content: breakThroughItems: %w", err)
	}

	npcs := make([]NPC, 0, len(typed.Npcs))
	for _, row := range typed.Npcs {
		npcs = append(npcs, NPC{ID: row.Id, Name: row.Name, Sex: row.Sex})
	}

	goods := make(map[string]Good, len(typed.Goods))
	for key, row := range typed.Goods {
		itemType, err := miscsystemsInt(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: good %s itype: %w", key, err)
		}
		goods[key] = Good{ItemID: row.ItemId, Name: row.Name, Icon: row.Icon, IType: itemType}
	}

	shopGoods := make([]ShopGood, 0, len(typed.ShopGoods))
	for _, row := range typed.ShopGoods {
		itemType, err := miscsystemsInt(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: shopGood %s itype: %w", row.ItemId, err)
		}
		price, err := miscsystemsInt(row.Price)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: shopGood %s price: %w", row.ItemId, err)
		}
		slot, err := miscsystemsInt(row.Slot)
		if err != nil {
			return nil, fmt.Errorf("miscsystems: decoding embedded content: shopGood %s slot: %w", row.ItemId, err)
		}
		shopGoods = append(shopGoods, ShopGood{
			ItemID: row.ItemId, ID: row.Id, Name: row.Name, IType: itemType, Price: price, Slot: slot,
		})
	}

	threshold, err := miscsystemsInt(typed.Privilege.Threshold)
	if err != nil {
		return nil, fmt.Errorf("miscsystems: decoding embedded content: privilege threshold: %w", err)
	}
	days, err := miscsystemsInt(typed.Privilege.Days)
	if err != nil {
		return nil, fmt.Errorf("miscsystems: decoding embedded content: privilege days: %w", err)
	}

	return &Content{
		CoolDown:          coolDown,
		ViewRules:         append([]string(nil), typed.ViewRules...),
		ViewRewards:       viewRewards,
		MaskRandomGroups:  maskRandomGroups,
		PaySeries:         paySeries,
		MaskGifts:         maskGifts,
		GuanzhiTitles:     guanzhiTitles,
		YouxiaLevels:      youxiaLevels,
		BreakThroughItems: breakThroughItems,
		NPCs:              npcs,
		Goods:             goods,
		ShopGoods:         shopGoods,
		Privilege: PrivilegeConfig{
			Threshold: threshold, Days: days, ProductKey: typed.Privilege.ProductKey,
		},
	}, nil
}

func miscsystemsInt(number json.Number) (int64, error) {
	if number == "" {
		return 0, nil
	}
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func miscsystemsRewards(pairs []contentmeta.Tuple2[string, json.Number]) ([][2]any, error) {
	out := make([][2]any, 0, len(pairs))
	for index, pair := range pairs {
		value, err := miscsystemsInt(pair.Second)
		if err != nil {
			return nil, fmt.Errorf("pair %d: %w", index, err)
		}
		out = append(out, [2]any{pair.First, value})
	}
	return out, nil
}

func miscsystemsPairs(pairs []contentmeta.Tuple2[string, json.Number]) ([][2]any, error) {
	return miscsystemsRewards(pairs)
}

func eachMiscsystemsField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("miscsystems: generated map value is %s, want struct", value.Kind())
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
