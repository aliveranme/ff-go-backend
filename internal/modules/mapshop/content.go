package mapshop

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// wish_rewards.json is the official WishConfig::$reward_conf table converted to
// JSON (keys are "lower,upper" wish-value ranges). The endpoint contract is
// frozen in the official PHP file; keeping the snapshot here means the runtime
// never reads main-reverse.
//
//go:embed assets/wish_rewards.json
var contentFS embed.FS

const wishRewardAsset = "assets/wish_rewards.json"

// wishReward is one reward bucket of WishConfig: attributes, items and
// currencies, exactly as the official client reads them.
type wishReward struct {
	Shuxing  map[string]int64 `json:"shuxing"`
	Daoju    map[string]int64 `json:"daoju"`
	Currency map[string]int64 `json:"currency"`
}

type wishRange struct {
	Lower  int64
	Upper  int64
	Reward wishReward
}

// Content is the embedded, read-only official content snapshot.
type Content struct {
	wish map[string][]wishRange
}

func loadContent() (*Content, error) {
	raw, err := contentFS.ReadFile(wishRewardAsset)
	if err != nil {
		return nil, fmt.Errorf("mapshop: reading %s: %w", wishRewardAsset, err)
	}
	var table map[string]map[string]wishReward
	if err := json.Unmarshal(raw, &table); err != nil {
		return nil, fmt.Errorf("mapshop: parsing %s: %w", wishRewardAsset, err)
	}
	content := &Content{wish: make(map[string][]wishRange, len(table))}
	for wishType, ranges := range table {
		rows := make([]wishRange, 0, len(ranges))
		for key, reward := range ranges {
			lower, upper, ok := parseRange(key)
			if !ok {
				return nil, fmt.Errorf("mapshop: wish reward range %q for %q", key, wishType)
			}
			rows = append(rows, wishRange{Lower: lower, Upper: upper, Reward: reward})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].Lower < rows[j].Lower })
		content.wish[wishType] = rows
	}
	return content, nil
}

func parseRange(key string) (int64, int64, bool) {
	parts := strings.Split(key, ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	lower, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil {
		return 0, 0, false
	}
	upper, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return lower, upper, true
}

// WishReward reproduces Wish::getWishReward: sum wish_val per wish_type, then
// merge every matching range. The result always has the three official keys
// (nil when empty), because the client indexes data.daoju / data.currency.
func (c *Content) WishReward(sums map[string]int64) wishReward {
	out := wishReward{}
	for wishType, total := range sums {
		rows, ok := c.wish[wishType]
		if !ok {
			continue
		}
		for _, row := range rows {
			if total < row.Lower || total > row.Upper {
				continue
			}
			mergeReward(&out, row.Reward)
		}
	}
	return out
}

func mergeReward(dst *wishReward, src wishReward) {
	dst.Shuxing = mergeCounts(dst.Shuxing, src.Shuxing)
	dst.Daoju = mergeCounts(dst.Daoju, src.Daoju)
	dst.Currency = mergeCounts(dst.Currency, src.Currency)
}

func mergeCounts(dst, src map[string]int64) map[string]int64 {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = map[string]int64{}
	}
	for key, value := range src {
		dst[key] += value
	}
	return dst
}
