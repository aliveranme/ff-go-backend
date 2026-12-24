package common

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeLuck(raw []byte) (LuckContent, error) {
	typed, err := contentmeta.DecodeTableCommonLuck(raw)
	if err != nil {
		return LuckContent{}, fmt.Errorf("decoding embedded luck: %w", err)
	}
	configs := make([]LuckConfig, 0, len(typed.Configs))
	for _, row := range typed.Configs {
		free, err := numberInt(row.FreeTimes)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s freeTimes: %w", row.ActivityId, err)
		}
		refreshCost, err := numberInt(row.RefreshCost)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s refreshCost: %w", row.ActivityId, err)
		}
		menpai, err := numberInt(row.MenpaiNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s menpaiNum: %w", row.ActivityId, err)
		}
		precious, err := numberInt(row.PreciousNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s preciousNum: %w", row.ActivityId, err)
		}
		rare, err := numberInt(row.RareNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s rareNum: %w", row.ActivityId, err)
		}
		ordinary, err := numberInt(row.OrdinaryNum)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s ordinaryNum: %w", row.ActivityId, err)
		}
		maxLimit, err := numberInt(row.MaxLimit)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s maxLimit: %w", row.ActivityId, err)
		}
		discount, err := numberInt(row.DiscountId)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck %s discountId: %w", row.ActivityId, err)
		}
		configs = append(configs, LuckConfig{
			ActivityID: row.ActivityId, FreeTimes: free, RefreshCurrency: row.RefreshCurrency,
			RefreshCost: refreshCost, MenpaiNum: menpai, PreciousNum: precious,
			RareNum: rare, OrdinaryNum: ordinary, MaxLimit: maxLimit, DiscountID: discount,
		})
	}
	rewards := make([]LuckReward, 0, len(typed.Rewards))
	for _, row := range typed.Rewards {
		rid, err := numberInt(row.Rid)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck reward rid: %w", err)
		}
		rtype, err := numberInt(row.Rtype)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck reward %d rtype: %w", rid, err)
		}
		constraint, err := numberInt(row.ConstraintType)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck reward %d constraintType: %w", rid, err)
		}
		number, err := numberInt(row.Number)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck reward %d number: %w", rid, err)
		}
		cost, err := numberInt(row.BuyCost)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck reward %d buyCost: %w", rid, err)
		}
		rewards = append(rewards, LuckReward{
			RID: rid, RType: rtype, ConstraintType: constraint, LimitParam: row.LimitParameter,
			GoodsID: row.GoodsId, Name: row.Name, Describe: row.Describe, Number: number,
			BuyCurrency: row.BuyCurrency, BuyCost: cost,
		})
	}
	discounts := make([]LuckDiscount, 0, len(typed.Discounts))
	for _, row := range typed.Discounts {
		id, err := numberInt(row.Id)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck discount id: %w", err)
		}
		discountID, err := numberInt(row.DiscountId)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck discount %d discountId: %w", id, err)
		}
		rate, err := numberFloat(row.Rate)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck discount %d rate: %w", id, err)
		}
		probability, err := numberInt(row.Probability)
		if err != nil {
			return LuckContent{}, fmt.Errorf("luck discount %d probability: %w", id, err)
		}
		discounts = append(discounts, LuckDiscount{
			ID: id, DiscountID: discountID, Rate: rate, Probability: probability,
		})
	}
	return LuckContent{Configs: configs, Rewards: rewards, Discounts: discounts}, nil
}

func decodeGoods(raw []byte) (map[string]Good, error) {
	typed, err := contentmeta.DecodeTableCommonGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding embedded goods: %w", err)
	}
	out := map[string]Good{}
	if err := forTaggedFields(reflect.ValueOf(typed.Goods), func(key string, field reflect.Value) error {
		itype, err := numberInt(field.FieldByName("Itype").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("goods %s itype: %w", key, err)
		}
		out[key] = Good{
			ItemID: field.FieldByName("ItemId").String(), Name: field.FieldByName("Name").String(),
			Icon: field.FieldByName("Icon").String(), IType: itype,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeFuben(raw []byte) (map[string]FubenRow, error) {
	typed, err := contentmeta.DecodeTableCommonFuben(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding embedded fuben: %w", err)
	}
	out := map[string]FubenRow{}
	if err := forTaggedFields(reflect.ValueOf(typed.Dungeons), func(key string, field reflect.Value) error {
		status, err := numberInt(field.FieldByName("Status").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("fuben %s status: %w", key, err)
		}
		out[key] = FubenRow{
			Status: status, Name: field.FieldByName("Name").String(), Title: field.FieldByName("Title").String(),
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeSpend(raw []byte) (SpendContent, error) {
	typed, err := contentmeta.DecodeTableCommonSpend(raw)
	if err != nil {
		return SpendContent{}, fmt.Errorf("decoding embedded spend: %w", err)
	}
	tiers := make([]int64, 0, len(typed.Tiers))
	for i, number := range typed.Tiers {
		value, err := numberInt(number)
		if err != nil {
			return SpendContent{}, fmt.Errorf("spend tier %d: %w", i, err)
		}
		tiers = append(tiers, value)
	}
	return SpendContent{Actions: typed.Actions, Tiers: tiers}, nil
}

func forTaggedFields(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("generated map value is %s, want struct", value.Kind())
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

func numberInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func numberFloat(number json.Number) (float64, error) {
	value, err := number.Float64()
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", number.String(), err)
	}
	return value, nil
}
