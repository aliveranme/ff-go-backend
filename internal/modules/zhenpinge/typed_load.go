package zhenpinge

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeConfig(raw []byte) (configFile, error) {
	typed, err := contentmeta.DecodeTableZhenpingeConfig(raw)
	if err != nil {
		return configFile{}, fmt.Errorf("decoding embedded config: %w", err)
	}
	config := typed.Config
	baseID, err := intNumber(config.Id)
	if err != nil {
		return configFile{}, fmt.Errorf("config id: %w", err)
	}
	breakeven, err := intNumber(config.BreakevenNum)
	if err != nil {
		return configFile{}, fmt.Errorf("config breakevenNum: %w", err)
	}
	base := baseConfig{
		ID: baseID, BreakevenNum: breakeven, Currency: config.Currency,
		ExchangeCurrency: config.ExchangeCurrency, BuyGood: config.BuyGood,
		BreakReward: config.BreakReward,
	}
	buttons := make([]buttonDef, 0, len(typed.Buttons))
	for _, row := range typed.Buttons {
		id, err := intNumber(row.Id)
		if err != nil {
			return configFile{}, fmt.Errorf("button id: %w", err)
		}
		remove, err := intNumber(row.RemoveCurrency)
		if err != nil {
			return configFile{}, fmt.Errorf("button %d removeCurrency: %w", id, err)
		}
		times, err := intNumber(row.Times)
		if err != nil {
			return configFile{}, fmt.Errorf("button %d times: %w", id, err)
		}
		buttons = append(buttons, buttonDef{
			ID: id, Name: row.Name, Good: row.Good, GoodName: row.GoodName,
			RemoveCurrency: remove, ImagePath: row.ImagePath, Times: times,
		})
	}
	prizes := make([]prizeDef, 0, len(typed.Prizes))
	for _, row := range typed.Prizes {
		num, err := intNumber(row.Num)
		if err != nil {
			return configFile{}, fmt.Errorf("prize %s num: %w", row.GoodsId, err)
		}
		showType, err := intNumber(row.ShowType)
		if err != nil {
			return configFile{}, fmt.Errorf("prize %s showType: %w", row.GoodsId, err)
		}
		prob, err := floatNumber(row.Prob)
		if err != nil {
			return configFile{}, fmt.Errorf("prize %s prob: %w", row.GoodsId, err)
		}
		prizes = append(prizes, prizeDef{
			GoodsID: row.GoodsId, Name: row.Name, Num: num, ShowType: showType, Prob: prob,
		})
	}
	exchanges := make([]exchangeDef, 0, len(typed.Exchanges))
	for _, row := range typed.Exchanges {
		id, err := intNumber(row.Id)
		if err != nil {
			return configFile{}, fmt.Errorf("exchange id: %w", err)
		}
		number, err := intNumber(row.Number)
		if err != nil {
			return configFile{}, fmt.Errorf("exchange %d number: %w", id, err)
		}
		need, err := intNumber(row.Need)
		if err != nil {
			return configFile{}, fmt.Errorf("exchange %d need: %w", id, err)
		}
		limit, err := intNumber(row.Limit)
		if err != nil {
			return configFile{}, fmt.Errorf("exchange %d limit: %w", id, err)
		}
		exchanges = append(exchanges, exchangeDef{
			ID: id, GoodsID: row.GoodsId, Name: row.Name, Title: row.Title,
			Number: number, Need: need, Limit: limit, IntroText: row.IntroText, ThankText: row.ThankText,
		})
	}
	windows := make([]windowDef, 0, len(typed.Windows))
	for _, row := range typed.Windows {
		id, err := intNumber(row.Id)
		if err != nil {
			return configFile{}, fmt.Errorf("window id: %w", err)
		}
		start, err := intNumbers(row.ActStart)
		if err != nil {
			return configFile{}, fmt.Errorf("window %d act_start: %w", id, err)
		}
		end, err := intNumbers(row.ActEnd)
		if err != nil {
			return configFile{}, fmt.Errorf("window %d act_end: %w", id, err)
		}
		products, err := intNumbers(row.ProductList)
		if err != nil {
			return configFile{}, fmt.Errorf("window %d productList: %w", id, err)
		}
		windows = append(windows, windowDef{
			ID: id, ActivityID: row.ActId, Start: start, End: end, ProductList: products,
		})
	}
	return configFile{Config: base, Buttons: buttons, Prizes: prizes, Exchanges: exchanges, Windows: windows}, nil
}

func decodeGoods(raw []byte) (map[string]goodsDef, error) {
	typed, err := contentmeta.DecodeTableZhenpingeGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding embedded goods: %w", err)
	}
	out := make(map[string]goodsDef, len(typed))
	for key, row := range typed {
		itype, err := intNumber(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("goods %s itype: %w", key, err)
		}
		out[key] = goodsDef{
			ID: row.Id, ItemID: row.ItemId, Name: row.Name, IType: itype, Icon: row.Icon,
		}
	}
	return out, nil
}

func intNumbers(numbers []json.Number) ([]int64, error) {
	out := make([]int64, 0, len(numbers))
	for i, number := range numbers {
		value, err := intNumber(number)
		if err != nil {
			return nil, fmt.Errorf("element %d: %w", i, err)
		}
		out = append(out, value)
	}
	return out, nil
}

func intNumber(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func floatNumber(number json.Number) (float64, error) {
	value, err := number.Float64()
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", number.String(), err)
	}
	return value, nil
}
