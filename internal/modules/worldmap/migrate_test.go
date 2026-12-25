package worldmap

import (
	"net/http"
	"testing"
)

func TestLegacyBoundHomeRestoresFromOnLand(t *testing.T) {
	doc := boundRoleDoc()
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	// Simulate an old save where the server wrote on_land but the stale
	// client upload wiped Homeland.fq.dpId/location/isbind/status.
	delete(fq, "dpId")
	delete(fq, "mid")
	delete(fq, "location")
	delete(fq, "isbind")
	delete(fq, "status")
	uh := doc["_homeland"].(map[string]any)
	uh["on_land"] = map[string]any{
		"dpId": "yangzhou057", "location": "扬州东大街长平六巷1号",
		"mid": testMid, "moved_at": int64(1700000000),
	}
	env := newTestEnv(t, doc)
	data := mustData(t, env.call(t, http.MethodPost, pathCommonFuben, map[string]any{"fbId": "fb10"}))
	rows, _ := data["usermap"].([]any)
	if len(rows) != 1 {
		t.Fatalf("bound home missing from common fuben after old-save repair: %v", data)
	}
	role := env.role(t)
	if got := stringValue(role.Doc["Homeland"].(map[string]any)["fq"].(map[string]any)["dpId"]); got != "yangzhou057" {
		t.Fatalf("migrated fq.dpId = %q, want yangzhou057", got)
	}
	if got := intAt(role.Doc["Homeland"].(map[string]any)["fq"].(map[string]any), "status"); got != 1 {
		t.Fatalf("migrated fq.status = %d, want 1", got)
	}
}
