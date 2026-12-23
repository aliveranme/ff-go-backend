package saves

import (
	"encoding/json"
	"testing"
)

func TestMergeServerFieldsProtectsModuleState(t *testing.T) {
	stored := []byte(`{"name":"stored","_hangup":"server-hangup","_shop":"server-shop","_activity":"server-activity"}`)
	uploaded := []byte(`{"name":"client","_hangup":"forged","_shop":"forged","_activity":"forged","_lucky":"forged","extra":1}`)

	doc, err := decodeRoleDocument(uploaded)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.mergeServerFields(stored); err != nil {
		t.Fatal(err)
	}
	encoded, err := doc.encode()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["name"] != "client" {
		t.Fatalf("client field was lost: %v", fields)
	}
	if fields["_hangup"] != "server-hangup" || fields["_shop"] != "server-shop" || fields["_activity"] != "server-activity" {
		t.Fatalf("server fields were not preserved: %v", fields)
	}
	if _, ok := fields["_lucky"]; ok {
		t.Fatalf("client injected a server-only field: %v", fields)
	}
	if fields["extra"] != float64(1) {
		t.Fatalf("extra field = %v", fields["extra"])
	}
}
