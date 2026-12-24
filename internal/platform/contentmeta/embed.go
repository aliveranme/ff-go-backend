package contentmeta

import (
	_ "embed"
	"fmt"
)

//go:embed manifest.json
var embedded []byte

// Load returns the content manifest embedded in the binary.
func Load() (Manifest, error) {
	manifest, err := Decode(embedded)
	if err != nil {
		return Manifest{}, fmt.Errorf("contentmeta: loading embedded manifest: %w", err)
	}
	return manifest, nil
}

// EmbeddedDigest returns the embedded content digest, or an empty string when
// the embedded manifest is invalid.
func EmbeddedDigest() string {
	manifest, err := Load()
	if err != nil {
		return ""
	}
	return manifest.Digest
}
