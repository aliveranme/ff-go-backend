package meridian

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestNormalizeImprintings(t *testing.T) {
	legacy := map[string]any{
		"mPageList":      []any{[]any{"imp-a", "imp-b"}, []any{"imp-c"}},
		"mImprintingMap": []any{},
		"mCurrPage":      0,
		"_rev":           4,
	}
	normalized, ok := NormalizeImprintings(legacy)
	if !ok {
		t.Fatal("NormalizeImprintings() rejected a valid legacy snapshot")
	}
	// Three distinct imprints: three page entries plus the three map keys the
	// normalizer seeds from them.
	if got := ImprintingsScore(normalized); got != 6 {
		t.Fatalf("score = %d, want 6", got)
	}
	if got := ImprintingsRevision(normalized); got != 4 {
		t.Fatalf("revision = %d, want 4", got)
	}
	pages, ok := normalized["mPageList"].(map[string]any)
	if !ok {
		t.Fatalf("mPageList is %T, want object", normalized["mPageList"])
	}
	if got, want := pages["1"].([]string), []string{"imp-a", "imp-b"}; len(got) != len(want) {
		t.Fatalf("page 1 = %v, want %v", got, want)
	}
	imprintMap, ok := normalized["mImprintingMap"].(map[string]any)
	if !ok || len(imprintMap) != 3 {
		t.Fatalf("mImprintingMap = %v, want three entries", normalized["mImprintingMap"])
	}
	if got := intAt(normalized, "mCurrPage"); got != 1 {
		t.Fatalf("mCurrPage = %d, want 1", got)
	}

	if _, ok := NormalizeImprintings(map[string]any{"mPageList": []any{}}); ok {
		t.Fatal("empty page list should not normalize")
	}
	if _, ok := NormalizeImprintings("garbage"); ok {
		t.Fatal("string snapshot should not normalize")
	}
}

func TestSyncImprintingsNormalizesAndResets(t *testing.T) {
	doc := defaultRoleDoc()
	doc[imprintKey] = map[string]any{
		"mPageList":      []any{[]any{"imp-a", "imp-b"}, []any{"imp-c"}},
		"mImprintingMap": []any{},
		"_rev":           1,
	}
	env := newTestEnv(t, doc)

	result, err := env.service.SyncImprintings(t.Context(), testAccount, testUserID, true)
	if err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	if result.Status != "updated" || result.Score != 6 {
		t.Fatalf("result = %+v, want updated with score 6", result)
	}
	stored := env.role(t).Doc[imprintKey].(map[string]any)
	if _, ok := stored["mPageList"].(map[string]any); !ok {
		t.Fatalf("stored pages = %T, want normalized object", stored["mPageList"])
	}

	// A newer snapshot is adopted and mirrored.
	newer := map[string]any{
		"mPageList":      map[string]any{"1": []any{"imp-a", "imp-b", "imp-d"}, "2": []any{"imp-c"}},
		"mImprintingMap": map[string]any{},
		"_rev":           3,
	}
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[imprintKey] = newer
		return nil
	}); err != nil {
		t.Fatalf("seeding newer snapshot: %v", err)
	}
	result, err = env.service.SyncImprintings(t.Context(), testAccount, testUserID, false)
	if err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	if result.Status != "updated" || result.Score != 8 || result.Revision != 3 {
		t.Fatalf("newer result = %+v, want updated score 8 rev 3", result)
	}

	// A rollback to an older revision is repaired from the mirror.
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[imprintKey] = map[string]any{
			"mPageList": map[string]any{"1": []any{"imp-a"}},
			"_rev":      1,
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding rollback: %v", err)
	}
	result, err = env.service.SyncImprintings(t.Context(), testAccount, testUserID, false)
	if err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	if result.Status != "restored" || result.Score != 8 || result.Revision != 3 {
		t.Fatalf("rollback result = %+v, want restored score 8 rev 3", result)
	}

	// A structurally broken document cannot clear the mirror.
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[imprintKey] = "not-a-table"
		return nil
	}); err != nil {
		t.Fatalf("seeding invalid snapshot: %v", err)
	}
	result, err = env.service.SyncImprintings(t.Context(), testAccount, testUserID, false)
	if err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	if result.Status != "restored" {
		t.Fatalf("invalid result = %+v, want restored", result)
	}

	// An authoritative reset wins even when it is a deliberate clear.
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[imprintKey] = map[string]any{
			"mPageList":      map[string]any{"1": []any{}, "2": []any{}},
			"mImprintingMap": map[string]any{},
			"_rev":           5,
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding clear: %v", err)
	}
	result, err = env.service.SyncImprintings(t.Context(), testAccount, testUserID, true)
	if err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	if result.Status != "cleared" || result.Score != 0 || result.Revision != 5 {
		t.Fatalf("reset result = %+v, want cleared score 0 rev 5", result)
	}
}

func TestSyncImprintingsDeliberateClear(t *testing.T) {
	doc := defaultRoleDoc()
	doc[imprintKey] = map[string]any{
		"mPageList":      map[string]any{"1": []any{"imp-a"}},
		"mImprintingMap": map[string]any{"imp-a": map[string]any{}},
		"_rev":           2,
	}
	env := newTestEnv(t, doc)
	if _, err := env.service.SyncImprintings(t.Context(), testAccount, testUserID, true); err != nil {
		t.Fatalf("SyncImprintings(authoritative) error = %v", err)
	}

	// Same revision, no imprints: the client cleared the pages on purpose.
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[imprintKey] = map[string]any{
			"mPageList":      map[string]any{"1": []any{}},
			"mImprintingMap": map[string]any{},
			"_rev":           2,
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding clear: %v", err)
	}
	result, err := env.service.SyncImprintings(t.Context(), testAccount, testUserID, false)
	if err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	if result.Status != "restored" || result.Score != 2 {
		t.Fatalf("result = %+v, want restored score 2 (same revision keeps the mirror)", result)
	}
}
