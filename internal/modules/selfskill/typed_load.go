package selfskill

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeCatalog(raw []byte) (Catalog, error) {
	typed, err := contentmeta.DecodeTableSelfskillCatalog(raw)
	if err != nil {
		return Catalog{}, fmt.Errorf("decoding catalog: %w", err)
	}
	colors := make([]Color, 0, len(typed.Colors))
	for _, row := range typed.Colors {
		id, err := numberInt(row.Id)
		if err != nil {
			return Catalog{}, fmt.Errorf("color id: %w", err)
		}
		lock, err := numberInt(row.Lock)
		if err != nil {
			return Catalog{}, fmt.Errorf("color %d lock: %w", id, err)
		}
		price, err := numberInt(row.Price)
		if err != nil {
			return Catalog{}, fmt.Errorf("color %d price: %w", id, err)
		}
		colors = append(colors, Color{ID: id, Name: row.Name, Lock: lock, Price: price})
	}
	affixs := make([]Affix, 0, len(typed.Affixs))
	for _, row := range typed.Affixs {
		id, err := numberInt(row.Id)
		if err != nil {
			return Catalog{}, fmt.Errorf("affix id: %w", err)
		}
		affixType, err := numberInt(row.Type)
		if err != nil {
			return Catalog{}, fmt.Errorf("affix %d type: %w", id, err)
		}
		lock, err := numberInt(row.Lock)
		if err != nil {
			return Catalog{}, fmt.Errorf("affix %d lock: %w", id, err)
		}
		price, err := numberInt(row.Price)
		if err != nil {
			return Catalog{}, fmt.Errorf("affix %d price: %w", id, err)
		}
		affixs = append(affixs, Affix{
			ID: id, Name: row.Name, Type: affixType, Lock: lock, Price: price,
		})
	}
	series := make([]Series, 0, len(typed.Series))
	for _, row := range typed.Series {
		id, err := numberInt(row.Id)
		if err != nil {
			return Catalog{}, fmt.Errorf("series id: %w", err)
		}
		wxType, err := numberInt(row.Wxtype)
		if err != nil {
			return Catalog{}, fmt.Errorf("series %d wxtype: %w", id, err)
		}
		lock, err := numberInt(row.Lock)
		if err != nil {
			return Catalog{}, fmt.Errorf("series %d lock: %w", id, err)
		}
		price, err := numberInt(row.Price)
		if err != nil {
			return Catalog{}, fmt.Errorf("series %d price: %w", id, err)
		}
		series = append(series, Series{
			ID: id, Name: row.Name, WxType: wxType, Lock: lock, Price: price,
		})
	}
	texts := make(map[string][]int64, len(typed.Texts))
	for key, numbers := range typed.Texts {
		ids := make([]int64, 0, len(numbers))
		for _, number := range numbers {
			id, err := numberInt(number)
			if err != nil {
				return Catalog{}, fmt.Errorf("texts %s: %w", key, err)
			}
			ids = append(ids, id)
		}
		texts[key] = ids
	}
	skills := make([]SkillTemplate, 0, len(typed.Skills))
	for _, row := range typed.Skills {
		id, err := numberInt(row.Id)
		if err != nil {
			return Catalog{}, fmt.Errorf("skill id: %w", err)
		}
		thirdType, err := numberInt(row.ThirdType)
		if err != nil {
			return Catalog{}, fmt.Errorf("skill %d thirdType: %w", id, err)
		}
		methods, err := numberInt(row.Methods)
		if err != nil {
			return Catalog{}, fmt.Errorf("skill %d methods: %w", id, err)
		}
		skills = append(skills, SkillTemplate{ID: id, ThirdType: thirdType, Methods: methods})
	}
	zhaos := make([]ZhaoTemplate, 0, len(typed.Zhaos))
	for _, row := range typed.Zhaos {
		id, err := numberInt(row.Id)
		if err != nil {
			return Catalog{}, fmt.Errorf("zhao id: %w", err)
		}
		zhaoType, err := numberInt(row.Type)
		if err != nil {
			return Catalog{}, fmt.Errorf("zhao %d type: %w", id, err)
		}
		grade, err := numberInt(row.Grade)
		if err != nil {
			return Catalog{}, fmt.Errorf("zhao %d grade: %w", id, err)
		}
		outputType, err := numberInt(row.OutputType)
		if err != nil {
			return Catalog{}, fmt.Errorf("zhao %d outputType: %w", id, err)
		}
		action, err := numberInt(row.Action)
		if err != nil {
			return Catalog{}, fmt.Errorf("zhao %d action: %w", id, err)
		}
		useType, err := numberInt(row.UseType)
		if err != nil {
			return Catalog{}, fmt.Errorf("zhao %d useType: %w", id, err)
		}
		zhaos = append(zhaos, ZhaoTemplate{
			ID: id, Type: zhaoType, Grade: grade, OutputType: outputType,
			Action: action, UseType: useType,
		})
	}
	rules := make([]AffixRule, 0, len(typed.Rules))
	for _, row := range typed.Rules {
		id, err := numberInt(row.Id)
		if err != nil {
			return Catalog{}, fmt.Errorf("rule id: %w", err)
		}
		effect1, err := numberInt(row.Effect1)
		if err != nil {
			return Catalog{}, fmt.Errorf("rule %d effect1: %w", id, err)
		}
		effect2, err := numberInt(row.Effect2)
		if err != nil {
			return Catalog{}, fmt.Errorf("rule %d effect2: %w", id, err)
		}
		effect3, err := numberInt(row.Effect3)
		if err != nil {
			return Catalog{}, fmt.Errorf("rule %d effect3: %w", id, err)
		}
		needLv, err := numberInt(row.NeedLv)
		if err != nil {
			return Catalog{}, fmt.Errorf("rule %d needLv: %w", id, err)
		}
		random, err := numberInt(row.Random)
		if err != nil {
			return Catalog{}, fmt.Errorf("rule %d random: %w", id, err)
		}
		rules = append(rules, AffixRule{
			ID: id, AffixID: row.AffixId, Effect1: effect1, Effect2: effect2,
			Effect3: effect3, NeedLv: needLv, Random: random,
		})
	}
	names := Names{
		Words1: typed.Names.Words1, Words2: typed.Names.Words2, Words3: typed.Names.Words3,
	}
	completeAll, err := numberInt(typed.Params.CompleteAllNum)
	if err != nil {
		return Catalog{}, fmt.Errorf("params completeAllNum: %w", err)
	}
	completeGeneral, err := numberInt(typed.Params.CompleteGeneralNum)
	if err != nil {
		return Catalog{}, fmt.Errorf("params completeGeneralNum: %w", err)
	}
	zhaoMax := map[string]int64{}
	if err := forSelfFields(reflect.ValueOf(typed.Params.ZhaoMax), func(key string, field reflect.Value) error {
		value, err := numberInt(field.Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("zhaoMax %s: %w", key, err)
		}
		zhaoMax[key] = value
		return nil
	}); err != nil {
		return Catalog{}, err
	}
	qualityWeights := make([][2]int64, 0, len(typed.Params.QualityWeights))
	for _, pair := range typed.Params.QualityWeights {
		if len(pair) != 2 {
			return Catalog{}, fmt.Errorf("qualityWeights pair length %d", len(pair))
		}
		quality, err := numberInt(pair[0])
		if err != nil {
			return Catalog{}, fmt.Errorf("qualityWeights: %w", err)
		}
		weight, err := numberInt(pair[1])
		if err != nil {
			return Catalog{}, fmt.Errorf("qualityWeights: %w", err)
		}
		qualityWeights = append(qualityWeights, [2]int64{quality, weight})
	}
	props := make([]PropRate, 0, len(typed.Props))
	for _, row := range typed.Props {
		rate, err := numberFloat(row.SuccessRateAdd)
		if err != nil {
			return Catalog{}, fmt.Errorf("prop %s successRateAdd: %w", row.PropId, err)
		}
		props = append(props, PropRate{PropID: row.PropId, SuccessRateAdd: rate})
	}
	return Catalog{
		Colors: colors, Affixs: affixs, Series: series, Texts: texts,
		Skills: skills, Zhaos: zhaos, Rules: rules, Names: names,
		Params: Params{
			CompleteAllNum: completeAll, CompleteGeneralNum: completeGeneral,
			ZhaoMax: zhaoMax, QualityWeights: qualityWeights,
		},
		Props: props,
	}, nil
}

func forSelfFields(value reflect.Value, fn func(key string, field reflect.Value) error) error {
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
