package biwu

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed assets/content.json
var contentFS embed.FS

// Sect 是门派表的一行 (官方 family.lua 的 familys)。
type Sect struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Skill string `json:"skill"`
}

// Title 是一条称号 (官方 roleTitle/newRoleTitleConf.lua)。
type Title struct {
	Text  string `json:"text"`
	Color string `json:"color"`
}

// RosterEntry 是一位可上擂台/上榜的江湖人。
// 官方名单来自 map/mapRoleBase/fb*.lua, 这里保留同一组客户端必需字段。
type RosterEntry struct {
	Name  string `json:"name"`
	Sex   string `json:"sex"`
	Looks int64  `json:"looks"`
	Lv    int64  `json:"lv"`
	Desc  string `json:"dsc"`
}

// RewardTier 是某一人气分组内的一段名次奖励。
type RewardTier struct {
	MaxRank int64            `json:"maxRank"`
	Money   int64            `json:"money"`
	Yuanbao int64            `json:"yuanbao"`
	Items   map[string]int64 `json:"items"`
}

// RewardGroup 是官方奖励预览里的宗师/高手/新秀分组。
type RewardGroup struct {
	MinRenqi int64        `json:"minRenqi"`
	Group    string       `json:"group"`
	Tiers    []RewardTier `json:"tiers"`
}

// Content 是本模块的只读配表。
type Content struct {
	DayTimes           int64         `json:"dayTimes"`
	CostUp             int64         `json:"costUp"`
	CostChallenge      int64         `json:"costChallenge"`
	WatchSeconds       int64         `json:"watchSeconds"`
	DailyWatchSeconds  int64         `json:"dailyWatchSeconds"`
	FightWindowSeconds int64         `json:"fightWindowSeconds"`
	BoardRows          int64         `json:"boardRows"`
	ChallengeLimit     int64         `json:"challengeLimit"`
	Notice             string        `json:"notice"`
	Sects              []Sect        `json:"sects"`
	Titles             []Title       `json:"titles"`
	Roster             []RosterEntry `json:"roster"`
	ReportTemplates    []string      `json:"reportTemplates"`
	Rewards            []RewardGroup `json:"rewards"`
}

func loadContent() (*Content, error) {
	raw, err := contentFS.ReadFile("assets/content.json")
	if err != nil {
		return nil, fmt.Errorf("biwu: reading content: %w", ErrConfig)
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var content Content
	if err := decoder.Decode(&content); err != nil {
		return nil, fmt.Errorf("biwu: decoding content: %w", ErrConfig)
	}
	if err := content.validate(); err != nil {
		return nil, err
	}
	return &content, nil
}

func (c *Content) validate() error {
	switch {
	case c == nil:
		return fmt.Errorf("biwu: empty content: %w", ErrConfig)
	case c.DayTimes <= 0:
		return fmt.Errorf("biwu: dayTimes must be positive: %w", ErrConfig)
	case c.CostUp < 0 || c.CostChallenge < 0:
		return fmt.Errorf("biwu: costs must not be negative: %w", ErrConfig)
	case c.WatchSeconds <= 0 || c.DailyWatchSeconds <= 0:
		return fmt.Errorf("biwu: watch windows must be positive: %w", ErrConfig)
	case c.BoardRows <= 0:
		return fmt.Errorf("biwu: boardRows must be positive: %w", ErrConfig)
	case c.ChallengeLimit <= 0:
		return fmt.Errorf("biwu: challengeLimit must be positive: %w", ErrConfig)
	case len(c.Roster) < int(c.BoardRows):
		return fmt.Errorf("biwu: roster has %d rows, need %d: %w", len(c.Roster), c.BoardRows, ErrConfig)
	case len(c.Sects) == 0:
		return fmt.Errorf("biwu: no sects: %w", ErrConfig)
	case len(c.Rewards) == 0:
		return fmt.Errorf("biwu: no reward groups: %w", ErrConfig)
	}
	for _, entry := range c.Roster {
		if strings.TrimSpace(entry.Name) == "" {
			return fmt.Errorf("biwu: roster entry without name: %w", ErrConfig)
		}
		if entry.Sex != "男" && entry.Sex != "女" {
			return fmt.Errorf("biwu: roster entry %q has invalid sex %q: %w", entry.Name, entry.Sex, ErrConfig)
		}
	}
	return nil
}

// sectByID 返回门派; 未知 id 回江湖散人。
func (c *Content) sectByID(id string) Sect {
	for _, sect := range c.Sects {
		if sect.ID == id {
			return sect
		}
	}
	for _, sect := range c.Sects {
		if sect.ID == "youxia" {
			return sect
		}
	}
	return Sect{ID: "youxia", Name: "江湖散人", Skill: "基本内功"}
}

// rewardRule 按上周人气与名次选出一条奖励; 低于新秀线时返回 false。
func (c *Content) rewardRule(renqi, rank int64) (RewardGroup, RewardTier, bool) {
	if rank < 1 {
		rank = 1
	}
	for _, group := range c.Rewards {
		if renqi < group.MinRenqi {
			continue
		}
		for _, tier := range group.Tiers {
			if rank <= tier.MaxRank {
				return group, tier, true
			}
		}
	}
	return RewardGroup{}, RewardTier{}, false
}

// itemName 是官方 danyao_config 的物品中文名与颜色。
func itemName(itemID string) (name, color string) {
	switch itemID {
	case "tianxiangyulu1":
		return "天香玉露", "HIG"
	case "jiu106":
		return "醉梦生", "RED"
	case "qiannengdan":
		return "潜能丹", "HIG"
	default:
		return itemID, "HIW"
	}
}
