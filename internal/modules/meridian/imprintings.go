package meridian

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// imprintKey is the client talent-imprinting document field.
	imprintKey = "m_meridianImprintings"
	// imprintMirrorKey holds {"snapshot": <normalized>, "rev": n} so a save
	// rollback cannot replace a newer imprinting snapshot with an older one.
	imprintMirrorKey = "_meridianImprintMirror"
	// imprintConvertFlag matches the client's own conversion marker.
	imprintConvertFlag = "_MERIDATACOVERTVER_"
)

// ImprintResult reports what a mirroring pass did.
type ImprintResult struct {
	// Status is one of "", "updated", "restored", "cleared".
	Status string
	// Detail explains the decision for logs/tests.
	Detail string
	// Score is the number of imprints after the pass.
	Score int
	// Revision is the snapshot revision after the pass.
	Revision int64
}

// NormalizeImprintings converts the client save shapes (legacy array pages,
// numeric-keyed maps, lists of ids) into the canonical
// {mCurrPage, mPageList, mImprintingMap, _rev} object. It reports false when the
// value carries no usable page list.
func NormalizeImprintings(raw any) (map[string]any, bool) {
	source, ok := raw.(map[string]any)
	if !ok || source == nil {
		return nil, false
	}
	pages, ok := normalizeImprintPages(source["mPageList"])
	if !ok || len(pages) == 0 {
		return nil, false
	}
	imprintMap := normalizeImprintMap(source["mImprintingMap"])
	for _, value := range pages {
		ids, _ := value.([]string)
		for _, id := range ids {
			if _, exists := imprintMap[id]; !exists {
				imprintMap[id] = map[string]any{}
			}
		}
	}

	out := make(map[string]any, len(source)+2)
	for key, value := range source {
		switch key {
		case "mPageList", "mImprintingMap", "mCurrPage", "_rev":
			continue
		default:
			out[key] = value
		}
	}
	out["mCurrPage"] = maxInt64(1, intAt(source, "mCurrPage"))
	out["mPageList"] = pages
	out["mImprintingMap"] = imprintMap
	out["_rev"] = ImprintingsRevision(source)
	return out, true
}

func normalizeImprintPages(raw any) (map[string]any, bool) {
	switch typed := raw.(type) {
	case []any:
		pages := make(map[string]any, len(typed))
		for index, entry := range typed {
			ids, ok := normalizeImprintIDs(entry)
			if !ok {
				continue
			}
			pages[strconv.Itoa(index+1)] = ids
		}
		return pages, len(pages) > 0
	case map[string]any:
		pages := make(map[string]any, len(typed))
		for key, entry := range typed {
			ids, ok := normalizeImprintIDs(entry)
			if !ok {
				continue
			}
			if number, numeric := numberToInt64(key); numeric {
				pages[strconv.FormatInt(number, 10)] = ids
				continue
			}
			pages[key] = ids
		}
		return pages, len(pages) > 0
	default:
		return nil, false
	}
}

// normalizeImprintIDs accepts a list of ids or a numeric-keyed object whose
// values are the ids.
func normalizeImprintIDs(raw any) ([]string, bool) {
	switch typed := raw.(type) {
	case []any:
		ids := make([]string, 0, len(typed))
		for _, entry := range typed {
			id, ok := imprintID(entry)
			if !ok {
				continue
			}
			ids = append(ids, id)
		}
		return ids, true
	case map[string]any:
		if len(typed) == 0 {
			return []string{}, true
		}
		numeric := true
		for key := range typed {
			if _, ok := numberToInt64(key); !ok {
				numeric = false
				break
			}
		}
		if numeric {
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Slice(keys, func(i, j int) bool {
				left, _ := numberToInt64(keys[i])
				right, _ := numberToInt64(keys[j])
				return left < right
			})
			ids := make([]string, 0, len(keys))
			for _, key := range keys {
				if id, ok := imprintID(typed[key]); ok {
					ids = append(ids, id)
				}
			}
			return ids, true
		}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		return keys, true
	default:
		return nil, false
	}
}

func imprintID(raw any) (string, bool) {
	switch typed := raw.(type) {
	case string:
		if typed == "" {
			return "", false
		}
		return typed, true
	case bool:
		return "", false
	default:
		if number, ok := numberToInt64(raw); ok && number != 0 {
			return strconv.FormatInt(number, 10), true
		}
		return "", false
	}
}

func normalizeImprintMap(raw any) map[string]any {
	out := map[string]any{}
	switch typed := raw.(type) {
	case map[string]any:
		for key, value := range typed {
			if key == "" {
				continue
			}
			entry, ok := value.(map[string]any)
			if !ok {
				entry = map[string]any{}
			}
			out[key] = entry
		}
	case []any:
		for _, value := range typed {
			id, ok := imprintID(value)
			if !ok {
				continue
			}
			out[id] = map[string]any{}
		}
	}
	return out
}

// ImprintingsScore counts placed imprints (page entries plus map keys).
func ImprintingsScore(raw any) int {
	im, ok := raw.(map[string]any)
	if !ok || im == nil {
		return 0
	}
	score := 0
	if pages, ok := im["mPageList"].(map[string]any); ok {
		for _, value := range pages {
			switch ids := value.(type) {
			case []string:
				score += len(ids)
			case []any:
				score += len(ids)
			}
		}
	}
	if imprintMap, ok := im["mImprintingMap"].(map[string]any); ok {
		score += len(imprintMap)
	}
	return score
}

// ImprintingsRevision reads the snapshot revision (0 when absent).
func ImprintingsRevision(raw any) int64 {
	im, ok := raw.(map[string]any)
	if !ok || im == nil {
		return 0
	}
	revision := intAt(im, "_rev")
	if revision < 0 {
		return 0
	}
	return revision
}

// SyncImprintings reconciles the role's m_meridianImprintings with the stored
// mirror. authoritative resets the mirror from the incoming document (import);
// otherwise a save claiming an older revision is repaired from the mirror and
// legacy shapes are normalized in place.
func (s *Service) SyncImprintings(ctx context.Context, accountID string, userID int64, authoritative bool) (ImprintResult, error) {
	var result ImprintResult
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		result = reconcileImprintings(role, authoritative)
		return nil
	})
	if err != nil {
		return ImprintResult{}, s.wrapRoleError("imprinting sync", err)
	}
	return result, nil
}

func reconcileImprintings(role *roledata.Role, authoritative bool) ImprintResult {
	raw := role.Doc[imprintKey]
	incoming, incomingValid := NormalizeImprintings(raw)
	incomingRevision := ImprintingsRevision(incoming)
	if !incomingValid {
		incomingRevision = ImprintingsRevision(raw)
	}
	mirror, mirrorRevision := readImprintMirror(role)

	if authoritative {
		storeImprintMirror(role, incoming, incomingRevision)
		if incomingValid {
			role.Doc[imprintKey] = incoming
		}
		status := "cleared"
		if incomingValid && ImprintingsScore(incoming) > 0 {
			status = "updated"
		}
		return ImprintResult{Status: status, Detail: "authoritative snapshot",
			Score: ImprintingsScore(incoming), Revision: incomingRevision}
	}

	currentRevision := maxInt64(mirrorRevision, ImprintingsRevision(mirror))
	haveCurrent := ImprintingsScore(mirror) > 0
	haveIncoming := incomingValid && ImprintingsScore(incoming) > 0

	restore := func(detail string) ImprintResult {
		if mirror != nil {
			role.Doc[imprintKey] = mirror
		} else if currentRevision > 0 {
			role.Doc[imprintKey] = map[string]any{
				imprintConvertFlag: 1,
				"mCurrPage":        1,
				"mPageList":        map[string]any{"1": []string{}},
				"mImprintingMap":   map[string]any{},
				"_rev":             currentRevision,
			}
		} else {
			return ImprintResult{Detail: detail}
		}
		return ImprintResult{Status: "restored", Detail: detail,
			Score: ImprintingsScore(mirror), Revision: currentRevision}
	}

	// Older or incomplete snapshots never replace a newer mirror, including a
	// deliberate clear (same revision, no imprints).
	if incomingRevision < currentRevision ||
		(!haveIncoming && haveCurrent && incomingRevision == currentRevision) {
		return restore("older or incomplete snapshot")
	}
	// A structurally broken document cannot clear an existing mirror.
	if !incomingValid {
		if haveCurrent {
			return restore("invalid snapshot")
		}
		return ImprintResult{Detail: "invalid snapshot"}
	}

	changed := false
	if !reflect.DeepEqual(incoming, raw) {
		role.Doc[imprintKey] = incoming
		changed = true
	}
	if incomingRevision > currentRevision {
		storeImprintMirror(role, incoming, incomingRevision)
		if !haveIncoming {
			return ImprintResult{Status: "cleared", Score: 0, Revision: incomingRevision,
				Detail: fmt.Sprintf("rev %d -> %d", currentRevision, incomingRevision)}
		}
		changed = true
	}
	if changed || haveIncoming {
		status := ""
		if changed {
			status = "updated"
		}
		return ImprintResult{Status: status, Score: ImprintingsScore(incoming), Revision: incomingRevision}
	}
	return ImprintResult{Detail: "unchanged"}
}

func readImprintMirror(role *roledata.Role) (map[string]any, int64) {
	raw, ok := role.Doc[imprintMirrorKey].(map[string]any)
	if !ok {
		return nil, 0
	}
	snapshot, valid := NormalizeImprintings(raw["snapshot"])
	if !valid {
		return nil, maxInt64(0, intAt(raw, "rev"))
	}
	revision := maxInt64(intAt(raw, "rev"), ImprintingsRevision(snapshot))
	return snapshot, revision
}

func storeImprintMirror(role *roledata.Role, snapshot map[string]any, revision int64) {
	entry := map[string]any{"rev": revision}
	if snapshot != nil {
		entry["snapshot"] = snapshot
	}
	role.Doc[imprintMirrorKey] = entry
}
