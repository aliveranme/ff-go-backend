package inheritskin

import (
	"context"
	"errors"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// currencyNames 是官方提示文案里的货币中文名。
var currencyNames = map[string]string{
	"yinpiao":  "银票",
	"yuanbao":  "元宝",
	"amartial": "武学要领",
	"bmartial": "武学心得",
}

// 先贤书案的两种花费类型 (官方 SkillsRecord::TYPE_RECORD / TYPE_LEARN)。
const (
	skillsRecord int64 = 1
	skillsLearn  int64 = 2
)

// CostInfo 是 get_record_skills 应答里的花费对象。
type CostInfo struct {
	CurrencyType string
	CurrencyCost int64
}

// Payload 转成官方 {currency_type,currency_cost}。
func (c CostInfo) Payload() map[string]any {
	return map[string]any{"currency_type": c.CurrencyType, "currency_cost": c.CurrencyCost}
}

// RecordSkillsInfo 是 get_record_skills 的 data。
type RecordSkillsInfo struct {
	RecordSkills []string
	DreamSkills  []string
	Record       CostInfo
	Learn        CostInfo
}

// Payload 转成官方应答对象。
func (r RecordSkillsInfo) Payload() map[string]any {
	return map[string]any{
		"record_skills": r.RecordSkills,
		"dream_skills":  r.DreamSkills,
		"record":        r.Record.Payload(),
		"learn":         r.Learn.Payload(),
	}
}

// RecordSkillInfo 实现 get_record_skills (官方 SkillsRecordController::getRecordSkills)。
func (s *Service) RecordSkillInfo(ctx context.Context, accountID string, userID int64) (RecordSkillsInfo, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return RecordSkillsInfo{}, err
	}
	st := loadState(role)
	recorded := append([]string{}, st.Recorded...)
	if recorded == nil {
		recorded = []string{}
	}
	return RecordSkillsInfo{
		RecordSkills: recorded,
		// 官方 dream_skills 来自后台 Option dream_reward_wuxue, 本后端没有这份配置。
		DreamSkills: []string{},
		Record:      CostInfo{CurrencyType: s.content.Skills.RecordCurrency, CurrencyCost: s.content.Skills.RecordCost},
		Learn:       CostInfo{CurrencyType: s.content.Skills.LearnCurrency, CurrencyCost: s.content.Skills.LearnCost},
	}, nil
}

// RecordSkill 实现 record_skill (官方 SkillsRecord::recordSkill):
// 把一门武学抄进先贤书案, 以便下一世再学。
func (s *Service) RecordSkill(ctx context.Context, accountID string, userID int64, skillID string, skillType int64) (RecordSkillsInfo, error) {
	skillID = strings.TrimSpace(skillID)
	if skillID == "" || skillType < 1 || skillType > 3 {
		return RecordSkillsInfo{}, fail("参数错误")
	}
	var info RecordSkillsInfo
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if containsString(st.Recorded, skillID) {
			return fail("该武学已记录过，无需重复记录")
		}
		if skillType == 2 && !s.isDreamSkill(skillID) {
			return fail("非梦境获取的门派武学无法记录")
		}
		// 官方 checkHasSkillBook 恒为 false (该实现未随源码提供), 但 skill_type 3
		// 表示「直接指定书籍」, 官方明确拒绝。
		if skillType == 3 {
			return fail("你没有该武学的技能书，记录失败")
		}
		cost := s.content.Skills.RecordCost
		if _, err := role.SpendCurrency(s.content.Skills.RecordCurrency, cost); err != nil {
			if errors.Is(err, roledata.ErrInsufficientCurrency) {
				return fail("你的" + s.currencyName(s.content.Skills.RecordCurrency) + "不足，记录失败")
			}
			return err
		}
		st.Recorded = append(st.Recorded, skillID)
		if err := saveState(role, st); err != nil {
			return err
		}
		info = s.costInfo(st)
		return nil
	})
	if err != nil {
		return RecordSkillsInfo{}, err
	}
	return info, nil
}

// LearnSkill 实现 learn_skill: 花武学心得把已记录的武学重新学会。
func (s *Service) LearnSkill(ctx context.Context, accountID string, userID int64, skillID string) (RecordSkillsInfo, error) {
	skillID = strings.TrimSpace(skillID)
	if skillID == "" {
		return RecordSkillsInfo{}, fail("参数错误")
	}
	var info RecordSkillsInfo
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if !containsString(st.Recorded, skillID) {
			return fail("该武学没有记录过，无法学习")
		}
		cost := s.content.Skills.LearnCost
		if _, err := role.SpendCurrency(s.content.Skills.LearnCurrency, cost); err != nil {
			if errors.Is(err, roledata.ErrInsufficientCurrency) {
				return fail("你的" + s.currencyName(s.content.Skills.LearnCurrency) + "不足，学习失败")
			}
			return err
		}
		st.LearnCount[skillID]++
		if err := saveState(role, st); err != nil {
			return err
		}
		info = s.costInfo(st)
		return nil
	})
	if err != nil {
		return RecordSkillsInfo{}, err
	}
	return info, nil
}

// isDreamSkill 报告一门武学是否在官方梦境武学表里。
//
// 官方表在后端 Option dream_reward_wuxue, 本后端没有; 因此恒为 false,
// record_skill(skill_type=2) 会被如实拒绝 (doc.go 记差异)。
func (s *Service) isDreamSkill(string) bool { return false }

// costInfo 返回当前记录/学习花费 (本后端的价目是固定的, 官方按次数分档)。
func (s *Service) costInfo(st roleState) RecordSkillsInfo {
	recorded := append([]string{}, st.Recorded...)
	if recorded == nil {
		recorded = []string{}
	}
	return RecordSkillsInfo{
		RecordSkills: recorded,
		DreamSkills:  []string{},
		Record:       CostInfo{CurrencyType: s.content.Skills.RecordCurrency, CurrencyCost: s.content.Skills.RecordCost},
		Learn:        CostInfo{CurrencyType: s.content.Skills.LearnCurrency, CurrencyCost: s.content.Skills.LearnCost},
	}
}

// currencyName 返回提示文案里的货币名。
func (s *Service) currencyName(currency string) string {
	if name, ok := currencyNames[currency]; ok {
		return name
	}
	return currency
}
