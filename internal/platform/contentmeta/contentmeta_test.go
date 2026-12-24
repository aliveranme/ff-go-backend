package contentmeta

import (
	"os"
	"strings"
	"testing"
)

func TestEmbeddedManifestIsValid(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(manifest.Files) != 104 {
		t.Fatalf("embedded content files = %d, want 104", len(manifest.Files))
	}
	if manifest.Version == "" || len(manifest.Digest) != 64 {
		t.Fatalf("embedded manifest version/digest invalid: %q/%q", manifest.Version, manifest.Digest)
	}
	if manifest.Source.BaseAPKSHA256 == "" || manifest.Source.HotUpdateID == "" {
		t.Fatalf("embedded manifest source is incomplete: %+v", manifest.Source)
	}
	if !strings.HasPrefix(manifest.Files[0].Path, "activity/assets/") {
		t.Fatalf("unexpected first content path: %q", manifest.Files[0].Path)
	}
}

func TestEmbeddedManifestMatchesSnapshots(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if err := manifest.Verify(os.DirFS("../../modules")); err != nil {
		t.Fatalf("embedded manifest does not match content snapshots: %v", err)
	}
}
