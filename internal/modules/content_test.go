package modules

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func TestContentFSMatchesEmbeddedManifest(t *testing.T) {
	manifest, err := contentmeta.Load()
	if err != nil {
		t.Fatalf("loading manifest: %v", err)
	}
	if err := manifest.Verify(ContentFS()); err != nil {
		t.Fatalf("embedded content does not match manifest: %v", err)
	}
	schema, err := contentmeta.LoadSchema()
	if err != nil {
		t.Fatalf("loading schema: %v", err)
	}
	if err := schema.Verify(ContentFS()); err != nil {
		t.Fatalf("embedded content does not match schema: %v", err)
	}
	if err := contentmeta.VerifyTyped(manifest, ContentFS()); err != nil {
		t.Fatalf("typed content decode failed: %v", err)
	}
}

func TestModuleFSKeepsAssetPaths(t *testing.T) {
	raw, err := ModuleFS("activity").ReadFile("assets/goods.json")
	if err != nil {
		t.Fatalf("reading activity goods: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("activity goods snapshot is empty")
	}
}
