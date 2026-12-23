// Command luacrypt decrypts or encrypts an official JHHU02 Lua asset.
// It is the project-local replacement for ad-hoc Python crypto used while
// bootstrapping the single-player build.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type keyFile struct {
	Key string `json:"key"`
	IV  string `json:"iv"`
}

func main() {
	mode := flag.String("mode", "decrypt", "decrypt | encrypt")
	in := flag.String("in", "", "input file")
	out := flag.String("out", "", "output file")
	config := flag.String("protocol-config", filepath.Join("config", "protocol.json"), "protocol config")
	old := flag.String("replace-old", "", "literal text replaced before encryption/decryption")
	newText := flag.String("replace-new", "", "replacement text")
	flag.Parse()
	if *in == "" || *out == "" {
		fail(fmt.Errorf("-in and -out are required"))
	}
	key, iv, err := loadKey(*config)
	if err != nil {
		fail(err)
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		fail(err)
	}
	switch *mode {
	case "decrypt":
		plain, err := protocol.DecryptContainer(raw, protocol.DefaultBootstrapMagic, key, iv)
		if err != nil {
			fail(err)
		}
		raw = plain
	case "encrypt":
		if *old != "" {
			if !strings.Contains(string(raw), *old) {
				fail(fmt.Errorf("replace-old not found in %s", *in))
			}
			raw = []byte(strings.Replace(string(raw), *old, *newText, 1))
		}
		raw, err = protocol.EncryptContainer(raw, protocol.DefaultBootstrapMagic, key, iv)
		if err != nil {
			fail(err)
		}
	default:
		fail(fmt.Errorf("unknown mode %q", *mode))
	}
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%s %s -> %s (%d bytes)\n", *mode, *in, *out, len(raw))
}

func loadKey(path string) ([]byte, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var cfg keyFile
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, nil, err
	}
	if len(cfg.Key) != 32 || len(cfg.IV) != 16 {
		return nil, nil, fmt.Errorf("protocol key/iv must be 32/16 bytes")
	}
	return []byte(cfg.Key), []byte(cfg.IV), nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "luacrypt:", err)
	os.Exit(1)
}
