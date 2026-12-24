package biwu

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeContent(raw []byte) (Content, error) {
	typed, err := contentmeta.DecodeTableBiwuContent(raw)
	if err != nil {
		return Content{}, fmt.Errorf("decoding content: %w", err)
	}
	dayTimes, err := numberInt64(typed.DayTimes)
	if err != nil {
		return Content{}, fmt.Errorf("dayTimes: %w", err)
	}
	costUp, err := numberInt64(typed.CostUp)
	if err != nil {
		return Content{}, fmt.Errorf("costUp: %w", err)
	}
	costChallenge, err := numberInt64(typed.CostChallenge)
	if err != nil {
		return Content{}, fmt.Errorf("costChallenge: %w", err)
	}
	watchSeconds, err := numberInt64(typed.WatchSeconds)
	if err != nil {
		return Content{}, fmt.Errorf("watchSeconds: %w", err)
	}
	dailyWatchSeconds, err := numberInt64(typed.DailyWatchSeconds)
	if err != nil {
		return Content{}, fmt.Errorf("dailyWatchSeconds: %w", err)
	}
	fightWindowSeconds, err := numberInt64(typed.FightWindowSeconds)
	if err != nil {
		return Content{}, fmt.Errorf("fightWindowSeconds: %w", err)
	}
	boardRows, err := numberInt64(typed.BoardRows)
	if err != nil {
		return Content{}, fmt.Errorf("boardRows: %w", err)
	}
	challengeLimit, err := numberInt64(typed.ChallengeLimit)
	if err != nil {
		return Content{}, fmt.Errorf("challengeLimit: %w", err)
	}
	sects := make([]Sect, 0, len(typed.Sects))
	for _, row := range typed.Sects {
		sects = append(sects, Sect{ID: row.Id, Name: row.Name, Skill: row.Skill})
	}
	titles := make([]Title, 0, len(typed.Titles))
	for _, row := range typed.Titles {
		titles = append(titles, Title{Text: row.Text, Color: row.Color})
	}
	roster := make([]RosterEntry, 0, len(typed.Roster))
	for _, row := range typed.Roster {
		looks, err := numberInt64(row.Looks)
		if err != nil {
			return Content{}, fmt.Errorf("roster %s looks: %w", row.Name, err)
		}
		lv, err := numberInt64(row.Lv)
		if err != nil {
			return Content{}, fmt.Errorf("roster %s lv: %w", row.Name, err)
		}
		roster = append(roster, RosterEntry{
			Name: row.Name, Sex: row.Sex, Looks: looks, Lv: lv, Desc: row.Dsc,
		})
	}
	rewards := make([]RewardGroup, 0, len(typed.Rewards))
	for _, groupRow := range typed.Rewards {
		minRenqi, err := numberInt64(groupRow.MinRenqi)
		if err != nil {
			return Content{}, fmt.Errorf("reward group %s minRenqi: %w", groupRow.Group, err)
		}
		tiers := make([]RewardTier, 0, len(groupRow.Tiers))
		for _, tierRow := range groupRow.Tiers {
			maxRank, err := numberInt64(tierRow.MaxRank)
			if err != nil {
				return Content{}, fmt.Errorf("reward group %s maxRank: %w", groupRow.Group, err)
			}
			money, err := numberInt64(tierRow.Money)
			if err != nil {
				return Content{}, fmt.Errorf("reward group %s money: %w", groupRow.Group, err)
			}
			items := make(map[string]int64)
			for key, field := range map[string]json.Number{
				"jiu106": tierRow.Items.Jiu106, "tianxiangyulu1": tierRow.Items.Tianxiangyulu1,
			} {
				if field == "" {
					continue
				}
				value, err := numberInt64(field)
				if err != nil {
					return Content{}, fmt.Errorf("reward group %s item %s: %w", groupRow.Group, key, err)
				}
				items[key] = value
			}
			tiers = append(tiers, RewardTier{MaxRank: maxRank, Money: money, Items: items})
		}
		rewards = append(rewards, RewardGroup{MinRenqi: minRenqi, Group: groupRow.Group, Tiers: tiers})
	}
	return Content{
		DayTimes: dayTimes, CostUp: costUp, CostChallenge: costChallenge,
		WatchSeconds: watchSeconds, DailyWatchSeconds: dailyWatchSeconds,
		FightWindowSeconds: fightWindowSeconds, BoardRows: boardRows,
		ChallengeLimit: challengeLimit, Notice: typed.Notice, Sects: sects,
		Titles: titles, Roster: roster, Rewards: rewards,
	}, nil
}

func numberInt64(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
