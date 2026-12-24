package dreamworld

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeGoods(raw []byte) ([]goods, error) {
	typed, err := contentmeta.DecodeTableDreamworldGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("dreamworld: decoding goods.json: %w", err)
	}
	out := make([]goods, 0, len(typed))
	for _, row := range typed {
		toInt := func(number json.Number) (int64, error) { return dreamInt(number) }
		onlyID, err := toInt(row.OnlyId)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good onlyId: %w", err)
		}
		price, err := toInt(row.Price)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d price: %w", onlyID, err)
		}
		number, err := toInt(row.Number)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d number: %w", onlyID, err)
		}
		goodType, err := toInt(row.Type)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d type: %w", onlyID, err)
		}
		limit1, err := toInt(row.Limit1)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d limit1: %w", onlyID, err)
		}
		limit2, err := toInt(row.Limit2)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d limit2: %w", onlyID, err)
		}
		group, err := toInt(row.Group)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d group: %w", onlyID, err)
		}
		con, err := dreamOptionalInt(row.Con)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: good %d con: %w", onlyID, err)
		}
		out = append(out, goods{
			OnlyID: onlyID, ID: row.Id, Name: row.Name, Price: price, Number: number,
			Type: goodType, Limit1: limit1, Limit2: limit2, Group: group,
			Menpai: row.Menpai, Con: con,
		})
	}
	return out, nil
}

func decodeRewards(raw []byte) (map[string]rewardRow, error) {
	typed, err := contentmeta.DecodeTableDreamworldRewards(raw)
	if err != nil {
		return nil, fmt.Errorf("dreamworld: decoding rewards.json: %w", err)
	}
	out := make(map[string]rewardRow, len(typed))
	for key, row := range typed {
		out[key] = rewardRow{
			Type: row.Type, Name: row.Name, Number: row.Number, Calc: row.Calc, Formula: row.Formula,
		}
	}
	return out, nil
}

func decodeTalents(raw []byte) (map[string]talentRow, error) {
	typed, err := contentmeta.DecodeTableDreamworldTalents(raw)
	if err != nil {
		return nil, fmt.Errorf("dreamworld: decoding talents.json: %w", err)
	}
	out := make(map[string]talentRow, len(typed))
	for key, row := range typed {
		money, err := dreamInt(row.Money)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: talent %s money: %w", key, err)
		}
		exp, err := dreamInt(row.Exp)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: talent %s exp: %w", key, err)
		}
		group, err := dreamInt(row.Group)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: talent %s group: %w", key, err)
		}
		level, err := dreamInt(row.Level)
		if err != nil {
			return nil, fmt.Errorf("dreamworld: talent %s level: %w", key, err)
		}
		out[key] = talentRow{
			Name: row.Name, Money: money, Exp: exp, Group: group, Level: level, Text: row.Text,
		}
	}
	return out, nil
}

func decodeFloorExp(raw []byte) ([]floorExp, []floorExp, error) {
	typed, err := contentmeta.DecodeTableDreamworldFloorExp(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("dreamworld: decoding floor_exp.json: %w", err)
	}
	dream := make([]floorExp, 0, len(typed.Dream))
	for _, row := range typed.Dream {
		floor, err := dreamInt(row.Floor)
		if err != nil {
			return nil, nil, fmt.Errorf("dreamworld: floor: %w", err)
		}
		exp, err := dreamInt(row.Exp)
		if err != nil {
			return nil, nil, fmt.Errorf("dreamworld: floor %d exp: %w", floor, err)
		}
		dream = append(dream, floorExp{Floor: floor, Exp: exp})
	}
	fond := make([]floorExp, 0, len(typed.Fond))
	for _, row := range typed.Fond {
		floor, err := dreamInt(row.Floor)
		if err != nil {
			return nil, nil, fmt.Errorf("dreamworld: fond floor: %w", err)
		}
		exp, err := dreamInt(row.Exp)
		if err != nil {
			return nil, nil, fmt.Errorf("dreamworld: fond floor %d exp: %w", floor, err)
		}
		chessType, err := dreamInt(row.Type)
		if err != nil {
			return nil, nil, fmt.Errorf("dreamworld: fond floor %d type: %w", floor, err)
		}
		fond = append(fond, floorExp{Floor: floor, Exp: exp, ChessType: chessType})
	}
	return dream, fond, nil
}

func dreamOptionalInt(number json.Number) (int64, error) {
	if number == "" {
		return 0, nil
	}
	return dreamInt(number)
}

func dreamInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
