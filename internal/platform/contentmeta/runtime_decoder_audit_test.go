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
	for _, file := range manifest.Files {
		if strings.Contains(file.Path, "/extensions/") {
			t.Fatalf("extension %s must not be in the official manifest", file.Path)
		}
	}
	schema, err := LoadSchema()
	if err != nil {
		t.Fatal(err)
	}
	if len(decoders) != len(schema.Tables) {
		t.Fatalf("generated decoders = %d, schema tables = %d", len(decoders), len(schema.Tables))
	}
	sourceCache := map[string]string{}
	for path := range schema.Tables {
		decoder, ok := decoders[path]
		if !ok {
			t.Fatalf("no generated decoder for %s", path)
		}
		module := strings.SplitN(path, "/", 2)[0]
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
			t.Fatalf("module %s loader does not reference %s for %s", module, decoder, path)
		}
	}
}
