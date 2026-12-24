package zhenpinge

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("zhenpinge")

// 官方资源路径: res/activity/jianghuzhenpinge*.json (PHP 后端 2025 快照)。
//
// config.json 是把下面五张表按原字段合并后的快照:
//
//	jianghuzhenpinge.json      活动基础配置 (breakeven/currency/breakReward)
//	jianghuzhenpingeCJ.json    抽奖按钮 (80/400 江湖令)
//	jianghuzhenpingeJC.json    奖池 (6 行, prob 为 0..1 权重)
//	jianghuzhenpingeDH.json    兑换商品 (46 行, 两期各 23 行)
//	jianghuzhenpingeDHPZ.json  活动窗口与 product_list
//
// goods.json 只保留本活动用到的 41 个商品键, 映射到官方 shoplist.json 的
// itemId/itype; 发奖必须按 itemId 落账, 不能把商品键当物品 id。
const (
	actName          = "江湖珍品阁"
	buyGoodID        = "400017"
	defaultEndTime   = int64(4102416000) // 2100-01-01; 官方窗口已过期, 见 doc.go
	detailTime       = "长期开放"
	detailDescFirst  = "用江湖令抽奖，珍品券兑换珍稀奖励。"
	detailDescSecond = "每 %d 次抽奖必得珍品券。"
)

// prizeDef 是 jianghuzhenpingeJC 的一行。
type prizeDef struct {
	GoodsID  string  `json:"goodsId"`
	Name     string  `json:"name"`
	Num      int64   `json:"num"`
	ShowType int64   `json:"showType"`
	Prob     float64 `json:"prob"`
}

// buttonDef 是 jianghuzhenpingeCJ 的一行; 字段名保留官方 snake_case。
type buttonDef struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Good           string `json:"good"`
	GoodName       string `json:"good_name"`
	RemoveCurrency int64  `json:"removeCurrency"`
	ImagePath      string `json:"imagePath"`
	Times          int64  `json:"times"`
}

// exchangeDef 是 jianghuzhenpingeDH 的一行。
type exchangeDef struct {
	ID        int64  `json:"id"`
	GoodsID   string `json:"goodsId"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Number    int64  `json:"number"`
	Need      int64  `json:"need"`
	Limit     int64  `json:"limit"`
	IntroText string `json:"introText"`
	ThankText string `json:"thankText"`
}

// windowDef 是 jianghuzhenpingeDHPZ 的一行。ProductList 是本期上架的兑换 id。
type windowDef struct {
	ID          int64   `json:"id"`
	ActivityID  string  `json:"act_id"`
	Start       []int64 `json:"act_start"`
	End         []int64 `json:"act_end"`
	ProductList []int64 `json:"productList"`
}

// baseConfig 是 jianghuzhenpinge.json 的唯一一行。
type baseConfig struct {
	ID               int64    `json:"id"`
	BreakevenNum     int64    `json:"breakevenNum"`
	Currency         []string `json:"currency"`
	ExchangeCurrency []string `json:"exchange_currency"`
	BuyGood          []string `json:"buy_good"`
	BreakReward      string   `json:"breakReward"`
}

// goodsDef 是本活动商品键到官方 itemId 的映射。
type goodsDef struct {
	ID     string `json:"id"`
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	IType  int64  `json:"itype"`
	Icon   string `json:"icon"`
}

type configFile struct {
	Config    baseConfig    `json:"config"`
	Buttons   []buttonDef   `json:"buttons"`
	Prizes    []prizeDef    `json:"prizes"`
	Exchanges []exchangeDef `json:"exchanges"`
	Windows   []windowDef   `json:"windows"`
}

// Content 是珍品阁的只读配表快照。
type Content struct {
	Base     baseConfig
	Buttons  []buttonDef
	Prizes   []prizeDef
	Windows  []windowDef
	Goods    map[string]goodsDef
	byTime   map[int64]buttonDef
	byAct    map[string]windowDef
	byExch   map[int64]exchangeDef
	byActIDs map[string]map[int64]struct{}
}

func loadContent() (*Content, error) {
	rawConfig, err := assetsFS.ReadFile("assets/config.json")
	if err != nil {
		return nil, fmt.Errorf("zhenpinge: reading embedded config: %w", err)
	}
	var file configFile
	if err := json.Unmarshal(rawConfig, &file); err != nil {
		return nil, fmt.Errorf("zhenpinge: decoding embedded config: %w", err)
	}

	rawGoods, err := assetsFS.ReadFile("assets/goods.json")
	if err != nil {
		return nil, fmt.Errorf("zhenpinge: reading embedded goods: %w", err)
	}
	goods := map[string]goodsDef{}
	if err := json.Unmarshal(rawGoods, &goods); err != nil {
		return nil, fmt.Errorf("zhenpinge: decoding embedded goods: %w", err)
	}

	content := &Content{
		Base:     file.Config,
		Buttons:  file.Buttons,
		Prizes:   file.Prizes,
		Windows:  file.Windows,
		Goods:    goods,
		byTime:   make(map[int64]buttonDef, len(file.Buttons)),
		byAct:    make(map[string]windowDef, len(file.Windows)),
		byExch:   make(map[int64]exchangeDef, len(file.Exchanges)),
		byActIDs: make(map[string]map[int64]struct{}, len(file.Windows)),
	}
	if err := content.validate(file); err != nil {
		return nil, err
	}
	return content, nil
}

func (c *Content) validate(file configFile) error {
	if len(c.Base.Currency) < 2 || len(c.Base.ExchangeCurrency) < 2 || len(c.Base.BuyGood) < 2 {
		return errors.New("zhenpinge: embedded config is missing currency names")
	}
	if c.Base.BreakevenNum <= 0 || strings.TrimSpace(c.Base.BreakReward) == "" {
		return errors.New("zhenpinge: embedded config has an invalid pity rule")
	}
	if len(c.Buttons) == 0 || len(c.Prizes) == 0 || len(c.Windows) == 0 {
		return errors.New("zhenpinge: embedded config has no buttons/prizes/windows")
	}

	for _, button := range c.Buttons {
		if button.Times <= 0 || button.RemoveCurrency < 0 {
			return fmt.Errorf("zhenpinge: invalid button %d", button.ID)
		}
		if _, exists := c.byTime[button.Times]; exists {
			return fmt.Errorf("zhenpinge: duplicate button times %d", button.Times)
		}
		c.byTime[button.Times] = button
	}

	breakFound := false
	for _, prize := range c.Prizes {
		if prize.GoodsID == "" || prize.Num <= 0 || prize.Prob < 0 {
			return fmt.Errorf("zhenpinge: invalid prize %q", prize.GoodsID)
		}
		if _, ok := c.Goods[prize.GoodsID]; !ok {
			return fmt.Errorf("zhenpinge: prize %q has no goods mapping", prize.GoodsID)
		}
		if prize.GoodsID == c.Base.BreakReward {
			breakFound = true
		}
	}
	if !breakFound {
		return fmt.Errorf("zhenpinge: breakReward %q is not in the prize pool", c.Base.BreakReward)
	}

	for _, row := range file.Exchanges {
		if row.ID <= 0 || row.GoodsID == "" || row.Number <= 0 || row.Need < 0 || row.Limit < 0 {
			return fmt.Errorf("zhenpinge: invalid exchange row %d", row.ID)
		}
		if _, ok := c.Goods[row.GoodsID]; !ok {
			return fmt.Errorf("zhenpinge: exchange %d has no goods mapping", row.ID)
		}
		if _, exists := c.byExch[row.ID]; exists {
			return fmt.Errorf("zhenpinge: duplicate exchange id %d", row.ID)
		}
		c.byExch[row.ID] = row
	}

	for _, window := range file.Windows {
		if window.ActivityID == "" || len(window.ProductList) == 0 {
			return fmt.Errorf("zhenpinge: invalid activity window %d", window.ID)
		}
		if _, exists := c.byAct[window.ActivityID]; exists {
			return fmt.Errorf("zhenpinge: duplicate activity id %q", window.ActivityID)
		}
		ids := make(map[int64]struct{}, len(window.ProductList))
		for _, id := range window.ProductList {
			if _, ok := c.byExch[id]; !ok {
				return fmt.Errorf("zhenpinge: window %q lists unknown exchange %d", window.ActivityID, id)
			}
			ids[id] = struct{}{}
		}
		c.byAct[window.ActivityID] = window
		c.byActIDs[window.ActivityID] = ids
	}
	return nil
}

// activity 按 activityId 精确查窗口; 绝不回退到第一期。
func (c *Content) activity(activityID string) (windowDef, bool) {
	window, ok := c.byAct[strings.TrimSpace(activityID)]
	return window, ok
}

// button 按客户端传来的 times 查抽奖按钮 (官方用 times 作键)。
func (c *Content) button(times int64) (buttonDef, bool) {
	button, ok := c.byTime[times]
	return button, ok
}

// exchange 查兑换行, 并确认它属于该活动窗口的 productList。
func (c *Content) exchange(activityID string, id int64) (exchangeDef, bool) {
	ids, ok := c.byActIDs[activityID]
	if !ok {
		return exchangeDef{}, false
	}
	if _, listed := ids[id]; !listed {
		return exchangeDef{}, false
	}
	row, ok := c.byExch[id]
	return row, ok
}

// exchanges 返回某期上架的兑换行, 按官方 id 升序。
func (c *Content) exchanges(activityID string) []exchangeDef {
	ids, ok := c.byActIDs[activityID]
	if !ok {
		return nil
	}
	out := make([]exchangeDef, 0, len(ids))
	for id := range ids {
		out = append(out, c.byExch[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// goods 查商品键映射。
func (c *Content) goods(goodsID string) (goodsDef, bool) {
	good, ok := c.Goods[strings.TrimSpace(goodsID)]
	return good, ok
}

// breakPrize 返回保底奖品。
func (c *Content) breakPrize() (prizeDef, bool) {
	for _, prize := range c.Prizes {
		if prize.GoodsID == c.Base.BreakReward {
			return prize, true
		}
	}
	return prizeDef{}, false
}

// exchangeKey 是状态里记录兑换次数的键。
func exchangeKey(id int64) string { return strconv.FormatInt(id, 10) }
