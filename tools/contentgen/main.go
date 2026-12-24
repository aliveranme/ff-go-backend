// Command contentgen extracts the official client script tree (base APK +
// hot-update MZIP, decrypted with the JHHU02 bootstrap container key), parses
// the official Lua tables and regenerates the Go server's content snapshots
// under internal/modules/*/assets.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func main() {
	base := flag.String("base", "third_party/official/base.apk", "official base APK")
	update := flag.String("hotupdate", "", "official hot-update updatePackage (MZIP); required for generation")
	keysPath := flag.String("protocol", "config/protocol.json", "protocol config with JHHU02 magic/key/iv")
	hotupdateID := flag.String("hotupdate-id", "", "hotupdate cache id under third_party/official/hotupdate")
	extractDir := flag.String("extract-dir", "", "write decrypted official res/script files to this directory and exit")
	parseReport := flag.Bool("parse-report", false, "parse every decrypted Lua file and report failures")
	dumpDir := flag.String("dump-dir", "", "write parsed official script values as JSON to this directory and exit")
	out := flag.String("out", ".", "repository root for snapshot output (internal/modules/*/assets)")
	check := flag.Bool("check", false, "verify generated snapshots match existing files instead of writing")
	flag.Parse()

	if *hotupdateID == "" && *update == "" {
		if manifest, err := contentmeta.Load(); err == nil {
			*hotupdateID = manifest.Source.HotUpdateID
		}
	}
	if *hotupdateID != "" {
		*update = filepath.Join("third_party", "official", "hotupdate", *hotupdateID, "updatePackage")
	}
	if *base == "" && *update == "" {
		fail(fmt.Errorf("at least one of -base or -hotupdate is required"))
	}
	if *out == "" {
		*out = "."
	}

	keys, err := loadProtocolKeys(*keysPath)
	if err != nil {
		fail(err)
	}
	files, err := collectOfficialSources(*base, *update, keys)
	if err != nil {
		fail(err)
	}
	fmt.Printf("contentgen: collected %d official script files\n", len(files))

	if *extractDir != "" {
		if err := writeSources(*extractDir, files); err != nil {
			fail(err)
		}
		fmt.Printf("contentgen: wrote decrypted sources to %s\n", *extractDir)
		return
	}
	if *parseReport {
		ok, failed := 0, 0
		names := make([]string, 0, len(files))
		for name := range files {
			names = append(names, name)
		}
		loader := &luaLoader{files: files, cache: map[string]any{}, loading: map[string]bool{}}
		sort.Strings(names)
		for _, name := range names {
			if !strings.HasSuffix(strings.ToLower(name), ".lua") {
				continue
			}
			if _, err := loader.parse(name); err != nil {
				failed++
				fmt.Printf("PARSE FAIL %s: %v\n", name, err)
				continue
			}
			ok++
		}
		fmt.Printf("contentgen: parsed %d Lua files, %d failures\n", ok, failed)
		if failed > 0 {
			os.Exit(1)
		}
		return
	}
	if *dumpDir != "" {
		if err := dumpParsed(*dumpDir, files); err != nil {
			fail(err)
		}
		fmt.Printf("contentgen: wrote parsed sources to %s\n", *dumpDir)
		return
	}

	generated, err := generateSnapshots(files)
	if err != nil {
		fail(err)
	}
	if len(generated) == 0 {
		fail(fmt.Errorf("no snapshots generated"))
	}
	changed := 0
	for rel, raw := range generated {
		dst := filepath.Join(*out, "internal", "modules", filepath.FromSlash(rel))
		if *check {
			existing, err := os.ReadFile(dst)
			if err != nil {
				fail(fmt.Errorf("reading existing snapshot %s: %w", dst, err))
			}
			if !jsonEqual(existing, raw) {
				fail(fmt.Errorf("snapshot drift: %s", rel))
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			fail(err)
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			fail(err)
		}
		changed++
	}
	if *check {
		fmt.Printf("contentgen: OK %d generated snapshots match existing files\n", len(generated))
		return
	}
	fmt.Printf("contentgen: wrote %d snapshots\n", changed)
}

func jsonEqual(a, b []byte) bool {
	var left, right any
	if err := json.Unmarshal(a, &left); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &right); err != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "contentgen:", err)
	os.Exit(1)
}
