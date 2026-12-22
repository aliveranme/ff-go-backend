package selfskill

import "math/rand/v2"

// Random 是可注入的随机源, 测试用固定序列替换。
type Random interface {
	Float64() float64
	IntN(n int) int
	Int64N(n int64) int64
}

type stdRandom struct{}

func (stdRandom) Float64() float64     { return rand.Float64() }
func (stdRandom) IntN(n int) int       { return rand.IntN(n) }
func (stdRandom) Int64N(n int64) int64 { return rand.Int64N(n) }

// newZhao 按「武学三型 + 玩家等级 + 品质」生成一条客户端能直接使用的招式。
//
// 官方 setSelfCreativeInfo 的生成链是 创作力阶段 -> 创作质量 -> 招式品质 ->
// 特性槽位 -> 招式等级/模板/描述, 权重在 config_selfwx_* 后台选项里; 本实现的
// 品质分布取自 liLianTaskZhaos["招式规则"] 的真实档位 (1:14 / 2:3 / 3:12,
// 神通 4 另计 1), 模板/描述/词缀取值全部来自客户端表 (doc.go 记录差异)。
func (c *Catalog) newZhao(random Random, methods, lv, quality, index int64) (map[string]any, error) {
	pool := c.ZhaosForType(methods)
	if len(pool) == 0 {
		return nil, failf(2, "自创武学失败2")
	}
	creLv := int64(1)
	if lv > 1 {
		creLv = 1 + random.Int64N(lv)
	}
	candidates := make([]ZhaoTemplate, 0, len(pool))
	for _, template := range pool {
		if template.Grade > 0 && template.Grade > creLv {
			continue
		}
		if template.OutputType == 1 {
			candidates = append(candidates, template)
		}
	}
	if len(candidates) < 4 {
		candidates = candidates[:0]
		for _, template := range pool {
			if template.OutputType == 1 || template.OutputType == 0 {
				candidates = append(candidates, template)
			}
		}
	}
	if len(candidates) == 0 {
		candidates = pool
	}
	template := candidates[random.IntN(len(candidates))]

	dscID := template.Action
	if dscID <= 0 || !c.HasText(dscID) {
		dscID = c.DefaultDsc(methods)
	}
	atk, def := c.rollAffixes(random, quality)
	return map[string]any{
		"index": index,
		// 官方 setSelfCreativeInfo 生成时固定名称「无名招式」, 随机名由客户端
		// ZhaoCreator:createRandomName 在改名界面按需生成。
		"name":       "无名招式",
		"colorId":    int64(1),
		"dscId":      dscID,
		"lv":         creLv,
		"quality":    quality,
		"useType":    template.UseType,
		"templateId": template.ID,
		"atkAffixs":  atk,
		"defAffixs":  def,
	}, nil
}

// rollQuality 掷出新招品质; GM 的 qualityMode=top 固定为神通 4。
func (c *Catalog) rollQuality(random Random, mode string) int64 {
	if mode == qualityTop {
		return 4
	}
	total := int64(0)
	for _, weight := range c.Params.QualityWeights {
		if weight[1] > 0 {
			total += weight[1]
		}
	}
	if total <= 0 {
		return 1
	}
	roll := random.Int64N(total)
	for _, weight := range c.Params.QualityWeights {
		if weight[1] <= 0 {
			continue
		}
		if roll < weight[1] {
			return weight[0]
		}
		roll -= weight[1]
	}
	return 1
}

// rollAffixes 按品质生成招式特性: 品质 1 无特性, 2 取 1~2 条 (1xxxx 档),
// 3 取 3/4/6 条 (3xxxx 档), 4 固定 6 条 (4xxxx 档, 三个正面家族各 2 条)。
// 前 3 条进 atkAffixs, 后 3 条进 defAffixs (客户端 1..3 伤害 / 4..6 生存)。
func (c *Catalog) rollAffixes(random Random, quality int64) ([]any, []any) {
	count := 0
	switch quality {
	case 2:
		if random.IntN(3) == 0 {
			count = 2
		} else {
			count = 1
		}
	case 3:
		switch n := random.IntN(12); {
		case n < 9:
			count = 6
		case n < 11:
			count = 3
		default:
			count = 4
		}
	case 4:
		count = 6
	}
	atk := make([]any, 0, 3)
	def := make([]any, 0, 3)
	if count == 0 {
		return atk, def
	}
	pool := c.affixTier[quality]
	if len(pool) == 0 {
		pool = c.affixAll
	}
	if len(pool) == 0 {
		return atk, def
	}
	families := c.affixFamilies(pool)
	for i := range count {
		var rule AffixRule
		if quality == 4 && len(families) > 0 {
			// 神通固定 6 槽: 三个正面家族均分 (doc 123 的典型 2/2/2)。
			rule = families[i%len(families)][random.IntN(len(families[i%len(families)]))]
		} else {
			rule = pool[random.IntN(len(pool))]
		}
		entry := map[string]any{
			"id":       rule.ID,
			"needLv":   rule.NeedLv,
			"effectId": rule.AffixID,
			"value1":   rule.Effect1,
			"value2":   rule.Effect2,
			"value3":   rule.Effect3,
		}
		if i < 3 {
			atk = append(atk, entry)
		} else {
			def = append(def, entry)
		}
	}
	return atk, def
}

// affixFamilies 按 affixId 分组, 顺序固定 (力道/命中/重伤)。
func (c *Catalog) affixFamilies(pool []AffixRule) [][]AffixRule {
	order := []string{}
	grouped := map[string][]AffixRule{}
	for _, rule := range pool {
		if _, ok := grouped[rule.AffixID]; !ok {
			order = append(order, rule.AffixID)
		}
		grouped[rule.AffixID] = append(grouped[rule.AffixID], rule)
	}
	out := make([][]AffixRule, 0, len(order))
	for _, key := range order {
		out = append(out, grouped[key])
	}
	return out
}
