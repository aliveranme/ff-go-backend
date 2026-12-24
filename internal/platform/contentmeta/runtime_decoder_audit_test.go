package contentmeta

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEveryManifestAssetUsesGeneratedDecoder(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	typed, err := os.ReadFile("typed_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	decoderPattern := regexp.MustCompile(`(?m)^// \w+ is the typed row shape for (\S+)\.\n` + "type" + ` \w+ [\s\S]*?\nfunc (Decode\w+)\(`)
	matches := decoderPattern.FindAllSubmatch(typed, -1)
	decoders := make(map[string]string, len(matches))
	for _, match := range matches {
		decoders[string(match[1])] = string(match[2])
	}
	if len(decoders) != len(manifest.Files) {
		t.Fatalf("generated decoders = %d, manifest files = %d", len(decoders), len(manifest.Files))
	}
	sourceCache := map[string]string{}
	for _, file := range manifest.Files {
		decoder, ok := decoders[file.Path]
		if !ok {
			t.Fatalf("no generated decoder for %s", file.Path)
		}
		module := strings.SplitN(file.Path, "/", 2)[0]
		source, ok := sourceCache[module]
		if !ok {
			root := filepath.Join("..", "..", "modules", module)
			var builder strings.Builder
			err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
					return nil
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				builder.Write(raw)
				return nil
			})
			if err != nil {
				t.Fatalf("reading module %s sources: %v", module, err)
			}
			source = builder.String()
			sourceCache[module] = source
		}
		if !strings.Contains(source, decoder) {
			t.Fatalf("module %s loader does not reference %s for %s", module, decoder, file.Path)
		}
	}
}
