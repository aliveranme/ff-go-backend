package economy

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
)

// Extension upgrade tiers are project additions kept outside the official
// content manifest (assets/*.json) so the baseline stays official-only.
//
//go:embed extensions/*.json
var extensionFS embed.FS

var extensionUpgradeAssets = map[string]string{
	"assets/bag_upgrade.json":       "extensions/bag_upgrade.json",
	"assets/warehouse_upgrade.json": "extensions/warehouse_upgrade.json",
}

func readUpgradeExtension(assetName string) (map[int64]upgradeRow, error) {
	extName, ok := extensionUpgradeAssets[assetName]
	if !ok {
		return nil, nil
	}
	raw, err := extensionFS.ReadFile(extName)
	if err != nil {
		return nil, fmt.Errorf("economy: reading extension %s: %w", extName, err)
	}
	var keyed map[string]upgradeRow
	if err := json.Unmarshal(raw, &keyed); err != nil {
		return nil, fmt.Errorf("economy: decoding extension %s: %w", extName, err)
	}
	out := make(map[int64]upgradeRow, len(keyed))
	for key, row := range keyed {
		level, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("economy: decoding extension %s level %q: %w", extName, key, err)
		}
		if row.ID != 0 && row.ID != level {
			return nil, fmt.Errorf("economy: extension %s level %q declares id %d", extName, key, row.ID)
		}
		row.ID = level
		out[level] = row
	}
	return out, nil
}
