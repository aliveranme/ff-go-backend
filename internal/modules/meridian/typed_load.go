package meridian

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

// decodeMeridianTyped consumes the generated strong Go decoder and converts
// its json.Number/pair values into the domain structs with the same validation
// the generic json.Unmarshal path enforced.
func decodeMeridianTyped(raw []byte) (meridianFile, error) {
	typed, err := contentmeta.DecodeTableMeridianMeridian(raw)
	if err != nil {
		return meridianFile{}, fmt.Errorf("decoding embedded meridian table: %w", err)
	}
	out := meridianFile{
		Charts:    make([]Chart, 0, len(typed.Charts)),
		Acupoints: make([]Acupoint, 0, len(typed.Acupoints)),
		Links:     make([]Link, 0, len(typed.Links)),
	}
	for _, item := range typed.Charts {
		class, err := typedInt(item.Class)
		if err != nil {
			return meridianFile{}, fmt.Errorf("chart %s class: %w", item.Id, err)
		}
		timeValue, err := typedInt64(item.Time)
		if err != nil {
			return meridianFile{}, fmt.Errorf("chart %s time: %w", item.Id, err)
		}
		resource, err := typedCostsTuples(item.Resource)
		if err != nil {
			return meridianFile{}, fmt.Errorf("chart %s resource: %w", item.Id, err)
		}
		grooves := make([]Groove, 0, len(item.Grooves))
		for _, groove := range item.Grooves {
			grooves = append(grooves, Groove{ID: groove.Id, Pre: groove.Pre})
		}
		out.Charts = append(out.Charts, Chart{
			ID: item.Id, Name: item.Name, Class: class, Time: timeValue,
			Resource: resource, Grooves: grooves,
		})
	}
	for _, item := range typed.Acupoints {
		class, err := typedInt(item.Class)
		if err != nil {
			return meridianFile{}, fmt.Errorf("acupoint %s class: %w", item.Id, err)
		}
		typedAcu, err := typedInt(item.Type)
		if err != nil {
			return meridianFile{}, fmt.Errorf("acupoint %s type: %w", item.Id, err)
		}
		timeValue, err := typedInt64(item.Time)
		if err != nil {
			return meridianFile{}, fmt.Errorf("acupoint %s time: %w", item.Id, err)
		}
		resource, err := typedCostsAny(item.Resource)
		if err != nil {
			return meridianFile{}, fmt.Errorf("acupoint %s resource: %w", item.Id, err)
		}
		out.Acupoints = append(out.Acupoints, Acupoint{
			ID: item.Id, Name: item.Name, Type: typedAcu, Class: class,
			Time: timeValue, Resource: resource,
		})
	}
	for _, item := range typed.Links {
		class, err := typedInt(item.Class)
		if err != nil {
			return meridianFile{}, fmt.Errorf("link %s class: %w", item.Id, err)
		}
		typedLink, err := typedInt(item.Type)
		if err != nil {
			return meridianFile{}, fmt.Errorf("link %s type: %w", item.Id, err)
		}
		resource, err := typedCostsTuples(item.Resource)
		if err != nil {
			return meridianFile{}, fmt.Errorf("link %s resource: %w", item.Id, err)
		}
		out.Links = append(out.Links, Link{
			ID: item.Id, Name: item.Name, Type: typedLink, Class: class, Resource: resource,
		})
	}
	return out, nil
}

func decodeInsightTyped(raw []byte) (insightFile, error) {
	typed, err := contentmeta.DecodeTableMeridianInsight(raw)
	if err != nil {
		return insightFile{}, fmt.Errorf("decoding embedded insight table: %w", err)
	}
	out := insightFile{
		Levels:     make([]Level, 0, len(typed.Levels)),
		Canye:      make(map[string]Canye, len(typed.Canye)),
		Const:      make(map[string]int64, 2),
		Skills:     typed.Skills,
		SkillNames: typed.SkillNames,
		ZhaoIDs:    typed.Zhao,
	}
	for id, row := range typed.Canye {
		energy, err := typedInt64(row.E)
		if err != nil {
			return insightFile{}, fmt.Errorf("canye %s e: %w", id, err)
		}
		proficiency, err := typedInt64(row.P)
		if err != nil {
			return insightFile{}, fmt.Errorf("canye %s p: %w", id, err)
		}
		costTime, err := typedInt64(row.T)
		if err != nil {
			return insightFile{}, fmt.Errorf("canye %s t: %w", id, err)
		}
		out.Canye[id] = Canye{Energy: energy, Proficiency: proficiency, CostTimeBase: costTime}
	}
	powerProf, err := typedInt64(typed.Const.PowerToProficiencyBase)
	if err != nil {
		return insightFile{}, fmt.Errorf("const powerToProficiencyBase: %w", err)
	}
	powerCost, err := typedInt64(typed.Const.PowerCostTimeBase)
	if err != nil {
		return insightFile{}, fmt.Errorf("const powerCostTimeBase: %w", err)
	}
	out.Const["powerToProficiencyBase"] = powerProf
	out.Const["powerCostTimeBase"] = powerCost
	for _, item := range typed.Levels {
		level, err := typedInt(item.Level)
		if err != nil {
			return insightFile{}, fmt.Errorf("level: %w", err)
		}
		needTotal, err := typedInt(item.NeedTotal)
		if err != nil {
			return insightFile{}, fmt.Errorf("level %d needTotal: %w", level, err)
		}
		canyeProf, err := typedInt64(item.CanyeProf)
		if err != nil {
			return insightFile{}, fmt.Errorf("level %d canyeProf: %w", level, err)
		}
		powerProfRow, err := typedInt64(item.PowerProf)
		if err != nil {
			return insightFile{}, fmt.Errorf("level %d powerProf: %w", level, err)
		}
		canyePower, err := typedInt64(item.CanyePower)
		if err != nil {
			return insightFile{}, fmt.Errorf("level %d canyePower: %w", level, err)
		}
		weeklyLimit, err := typedInt64(item.WeeklyLimit)
		if err != nil {
			return insightFile{}, fmt.Errorf("level %d weeklyLimit: %w", level, err)
		}
		needSkills := make([][4]int, 0, len(item.NeedSkills))
		for _, group := range item.NeedSkills {
			if len(group) != 4 {
				return insightFile{}, fmt.Errorf("level %d needSkills needs 4 values, got %d", level, len(group))
			}
			var values [4]int
			for i, number := range group {
				parsed, err := typedInt(number)
				if err != nil {
					return insightFile{}, fmt.Errorf("level %d needSkills[%d]: %w", level, i, err)
				}
				values[i] = parsed
			}
			needSkills = append(needSkills, values)
		}
		cost := make([]Cost, 0, len(item.Cost))
		for _, pair := range item.Cost {
			converted, err := typedCostTuple(pair)
			if err != nil {
				return insightFile{}, fmt.Errorf("level %d cost: %w", level, err)
			}
			cost = append(cost, converted)
		}
		out.Levels = append(out.Levels, Level{
			Level: level, NeedTotal: needTotal, NeedSkills: needSkills, Cost: cost,
			CanyeProf: canyeProf, PowerProf: powerProfRow, CanyePower: canyePower, WeeklyCap: weeklyLimit,
		})
	}
	return out, nil
}

func typedInt64(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func typedInt(number json.Number) (int, error) {
	value, err := typedInt64(number)
	if err != nil {
		return 0, err
	}
	return int(value), nil
}

func typedCost(pair []any) (Cost, error) {
	if len(pair) < 2 {
		return Cost{}, fmt.Errorf("cost pair needs two elements: %v", pair)
	}
	id, ok := pair[0].(string)
	if !ok || id == "" {
		return Cost{}, fmt.Errorf("cost pair id is not a string: %v", pair)
	}
	amount, ok := numberToInt64(pair[1])
	if !ok {
		return Cost{}, fmt.Errorf("cost pair amount is not a number: %v", pair)
	}
	return Cost{ID: id, Amount: amount}, nil
}

func typedCostsAny(items []any) ([]Cost, error) {
	pairs := make([][]any, 0, len(items))
	for _, item := range items {
		pair, ok := item.([]any)
		if !ok {
			return nil, fmt.Errorf("cost pair is not a list: %v", item)
		}
		pairs = append(pairs, pair)
	}
	return typedCosts(pairs)
}

func typedCostTuple(pair contentmeta.Tuple2[string, json.Number]) (Cost, error) {
	if pair.First == "" {
		return Cost{}, fmt.Errorf("cost pair id is empty: %v", pair)
	}
	amount, err := pair.Second.Int64()
	if err != nil {
		return Cost{}, fmt.Errorf("cost pair amount is not a number: %v", pair)
	}
	return Cost{ID: pair.First, Amount: amount}, nil
}

func typedCostsTuples(pairs []contentmeta.Tuple2[string, json.Number]) ([]Cost, error) {
	out := make([]Cost, 0, len(pairs))
	for _, pair := range pairs {
		cost, err := typedCostTuple(pair)
		if err != nil {
			return nil, err
		}
		out = append(out, cost)
	}
	return out, nil
}

func typedCosts(pairs [][]any) ([]Cost, error) {
	out := make([]Cost, 0, len(pairs))
	for _, pair := range pairs {
		cost, err := typedCost(pair)
		if err != nil {
			return nil, err
		}
		out = append(out, cost)
	}
	return out, nil
}
