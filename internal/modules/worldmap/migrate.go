package worldmap

import (
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// repairLegacyHome reconciles old saves that lost the deed/plot fields in
// Homeland.fq, kept only _homeland.on_land, or still carry a missing fq.mid.
// The on_land row is authoritative (docs/54); when only fq.dpId exists we
// synthesize on_land so leaving and re-entering the home keeps the same plot.
func repairLegacyHome(role *roledata.Role, homeland *homelandView) {
	if role == nil {
		return
	}
	rawDoc, _ := role.Doc[homelandDocKey].(map[string]any)
	hasFQ := false
	if rawDoc != nil {
		if _, ok := rawDoc["fq"].(map[string]any); ok {
			hasFQ = true
		}
	}
	hasState := homeland != nil && (homeland.onLand != nil || len(homeland.homes) > 0 || len(homeland.owned) > 0)
	if !hasFQ && !hasState {
		return
	}
	fq := roleFQ(role, true)

	mid := strings.TrimSpace(fqString(fq, "mid"))
	if mid == "" && homeland != nil && homeland.onLand != nil {
		mid = strings.TrimSpace(homeland.onLand.Mid)
	}
	if mid == "" && homeland != nil && len(homeland.homes) == 1 {
		for key := range homeland.homes {
			mid = key
		}
	}
	if mid != "" && strings.TrimSpace(fqString(fq, "mid")) != mid {
		fq["mid"] = mid
	}

	if homeland != nil && homeland.onLand != nil && strings.TrimSpace(homeland.onLand.DPID) != "" {
		dpID := strings.TrimSpace(homeland.onLand.DPID)
		location := homeland.onLand.Location
		if strings.TrimSpace(fqString(fq, "dpId")) != dpID {
			fq["dpId"] = dpID
		}
		if location != "" && fqString(fq, "location") != location {
			fq["location"] = location
		}
		fq["isbind"] = "Y"
		fq["status"] = int64(1)
		if homeland.onLand.Mid == "" && mid != "" {
			homeland.onLand.Mid = mid
		}
		return
	}

	dpID := strings.TrimSpace(fqString(fq, "dpId"))
	if dpID != "" {
		location := fqString(fq, "location")
		fq["isbind"] = "Y"
		fq["status"] = int64(1)
		if homeland == nil {
			return
		}
		if homeland.doc == nil {
			homeland.doc = map[string]any{}
		}
		on := &onLandView{DPID: dpID, Location: location, Mid: mid, MovedAt: fqInt(fq, "moved_at")}
		homeland.onLand = on
		inner := map[string]any{"dpId": dpID, "location": location, "mid": mid}
		if on.MovedAt > 0 {
			inner["moved_at"] = on.MovedAt
		}
		homeland.doc["on_land"] = inner
		role.Doc[homelandKey] = homeland.doc
		return
	}

	if strings.TrimSpace(fqString(fq, "fqId")) != "" || strings.TrimSpace(fqString(fq, "mid")) != "" {
		fq["status"] = int64(1)
	} else if _, ok := fq["status"]; !ok {
		fq["status"] = int64(0)
	}
	if strings.EqualFold(fqString(fq, "isbind"), "Y") && dpID == "" {
		fq["isbind"] = "N"
	}
}
