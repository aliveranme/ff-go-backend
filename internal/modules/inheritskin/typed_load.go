package inheritskin

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeContent(raw []byte) (Content, error) {
	typed, err := contentmeta.DecodeTableInheritskinContent(raw)
	if err != nil {
		return Content{}, fmt.Errorf("decoding embedded content: %w", err)
	}
	themes := make([]Theme, 0, len(typed.Themes))
	for _, row := range typed.Themes {
		id, err := numberInt64(row.Id)
		if err != nil {
			return Content{}, fmt.Errorf("theme id: %w", err)
		}
		price, err := numberInt64(row.Price)
		if err != nil {
			return Content{}, fmt.Errorf("theme %s price: %w", row.UiId, err)
		}
		themeType, err := numberInt64(row.Type)
		if err != nil {
			return Content{}, fmt.Errorf("theme %s type: %w", row.UiId, err)
		}
		rarity, err := numberInt64(row.Rarity)
		if err != nil {
			return Content{}, fmt.Errorf("theme %s rarity: %w", row.UiId, err)
		}
		themes = append(themes, Theme{
			ID: id, UIID: row.UiId, Name: row.UiName, Price: price, Type: themeType,
			Rarity: rarity, ButtonBG: row.Buttonbg, Button: row.Button,
		})
	}
	props := make([]Prop, 0, len(typed.Props))
	for _, row := range typed.Props {
		toInt := func(number json.Number, field string) (int64, error) {
			value, err := optionalNumber(number)
			if err != nil {
				return 0, fmt.Errorf("prop %s %s: %w", row.PropId, field, err)
			}
			return value, nil
		}
		functionType, err := toInt(row.FunctionType, "functionType")
		if err != nil {
			return Content{}, err
		}
		needLevel, err := toInt(row.NeedLevel, "needLevel")
		if err != nil {
			return Content{}, err
		}
		needZhaoQuality, err := toInt(row.NeedZhaoQuality, "needZhaoQuality")
		if err != nil {
			return Content{}, err
		}
		costCutDown, err := toInt(row.CostCutDown, "costCutDown")
		if err != nil {
			return Content{}, err
		}
		toQ2, err := toInt(row.CreateToQ2Weights, "createToQ2Weights")
		if err != nil {
			return Content{}, err
		}
		toQ3, err := toInt(row.CreateToQ3Weights, "createToQ3Weights")
		if err != nil {
			return Content{}, err
		}
		props = append(props, Prop{
			PropID: row.PropId, Name: row.Name, FunctionType: functionType,
			NeedLevel: needLevel, NeedZhaoQuality: needZhaoQuality,
			InconformityText: row.InconformityText, CostCutDown: costCutDown,
			ToQ2: toQ2, ToQ3: toQ3,
		})
	}
	maxCount, err := numberInt64(typed.Inheritance.MaxCount)
	if err != nil {
		return Content{}, fmt.Errorf("inheritance maxCount: %w", err)
	}
	childIntimacy, err := numberInt64(typed.Inheritance.ChildIntimacy)
	if err != nil {
		return Content{}, fmt.Errorf("inheritance childIntimacy: %w", err)
	}
	maxNameRunes, err := numberInt64(typed.Inheritance.MaxNameRunes)
	if err != nil {
		return Content{}, fmt.Errorf("inheritance maxNameRunes: %w", err)
	}
	levelThresholds, err := numbersToInt64(typed.Inheritance.LevelThresholds)
	if err != nil {
		return Content{}, fmt.Errorf("inheritance levelThresholds: %w", err)
	}
	intervalDays, err := numbersToInt64(typed.Inheritance.IntervalDays)
	if err != nil {
		return Content{}, fmt.Errorf("inheritance intervalDays: %w", err)
	}
	inheritance := InheritanceRules{
		MaxCount: int(maxCount), LevelThresholds: levelThresholds,
		IntervalDays: intervalDays, ChildAttrs: typed.Inheritance.ChildAttrs,
		ChildIntimacy: childIntimacy, MaxNameRunes: int(maxNameRunes),
	}
	washPrice, err := numberInt64(typed.Wash.Price)
	if err != nil {
		return Content{}, fmt.Errorf("wash price: %w", err)
	}
	washCount, err := numberInt64(typed.Wash.Count)
	if err != nil {
		return Content{}, fmt.Errorf("wash count: %w", err)
	}
	washCooldown, err := numberInt64(typed.Wash.CooldownSeconds)
	if err != nil {
		return Content{}, fmt.Errorf("wash cooldownSeconds: %w", err)
	}
	wash := WashRules{
		Currency: typed.Wash.Currency, Price: washPrice, Count: washCount,
		CooldownSeconds: washCooldown,
	}
	recordCost, err := numberInt64(typed.Skills.RecordCost)
	if err != nil {
		return Content{}, fmt.Errorf("skills recordCost: %w", err)
	}
	learnCost, err := numberInt64(typed.Skills.LearnCost)
	if err != nil {
		return Content{}, fmt.Errorf("skills learnCost: %w", err)
	}
	skills := SkillsRules{
		RecordCurrency: typed.Skills.RecordCurrency, RecordCost: recordCost,
		LearnCurrency: typed.Skills.LearnCurrency, LearnCost: learnCost,
	}
	milestones, err := numbersToInt64(typed.Task.Milestones)
	if err != nil {
		return Content{}, fmt.Errorf("task milestones: %w", err)
	}
	rewardPropCount, err := numberInt64(typed.Task.RewardPropCount)
	if err != nil {
		return Content{}, fmt.Errorf("task rewardPropCount: %w", err)
	}
	task := TaskRules{
		ID: typed.Task.Id, Milestones: milestones, RewardProp: typed.Task.RewardProp,
		RewardPropCount: rewardPropCount,
	}
	return Content{
		Themes: themes, Props: props, Inheritance: inheritance,
		Wash: wash, Skills: skills, Task: task,
	}, nil
}

func numbersToInt64(numbers []json.Number) ([]int64, error) {
	out := make([]int64, 0, len(numbers))
	for i, number := range numbers {
		value, err := numberInt64(number)
		if err != nil {
			return nil, fmt.Errorf("element %d: %w", i, err)
		}
		out = append(out, value)
	}
	return out, nil
}

func optionalNumber(number json.Number) (int64, error) {
	if number == "" {
		return 0, nil
	}
	return numberInt64(number)
}

func numberInt64(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
