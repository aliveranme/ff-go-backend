// Command mzip extracts the official MZIP hot-update container. Entries are
// zlib-compressed and already encrypted for the client; build tooling overlays
// their raw bytes into the APK's assets directory.
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const magic = "MZIP"

func main() {
	in := flag.String("in", "", "input updatePackage")
	out := flag.String("out", "", "output directory")
	prefix := flag.String("prefix", "", "path prefix, e.g. assets")
	only := flag.String("only", "all", "all | res | src")
	flag.Parse()
	if *in == "" || *out == "" {
		fail(errors.New("-in and -out are required"))
	}
	n, bytes, err := extract(*in, *out, *prefix, *only)
	if err != nil {
		fail(err)
	}
	fmt.Printf("extracted %d entries (%d bytes) to %s\n", n, bytes, *out)
}

func extract(in, out, prefix, only string) (int, int64, error) {
	f, err := os.Open(in)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	head := make([]byte, 8)
	if _, err := io.ReadFull(f, head); err != nil {
		return 0, 0, err
	}
	if string(head[:4]) != magic {
		return 0, 0, fmt.Errorf("not an MZIP container: %q", head[:4])
	}
	count := binary.LittleEndian.Uint32(head[4:])
	var written int
	var total int64
	for i := range count {
		hdr := make([]byte, 10)
		if _, err := io.ReadFull(f, hdr); err != nil {
			return written, total, fmt.Errorf("entry %d header: %w", i, err)
		}
		csize := binary.LittleEndian.Uint32(hdr[0:4])
		nameLen := binary.LittleEndian.Uint16(hdr[8:10])
		nameBuf := make([]byte, nameLen)
		if _, err := io.ReadFull(f, nameBuf); err != nil {
			return written, total, fmt.Errorf("entry %d name: %w", i, err)
		}
		name := strings.TrimRight(string(nameBuf), "\x00")
		blob := make([]byte, csize)
		if _, err := io.ReadFull(f, blob); err != nil {
			return written, total, fmt.Errorf("entry %d data: %w", i, err)
		}
		if !include(name, only) {
			continue
		}
		clean, err := safeName(name)
		if err != nil {
			return written, total, err
		}
		zr, err := zlib.NewReader(bytes.NewReader(blob))
		if err != nil {
			return written, total, fmt.Errorf("entry %d zlib: %w", i, err)
		}
		dst := filepath.Join(out, filepath.FromSlash(prefix), filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			zr.Close()
			return written, total, err
		}
		w, err := os.Create(dst)
		if err != nil {
			zr.Close()
			return written, total, err
		}
		n, copyErr := io.Copy(w, zr)
		closeErr := w.Close()
		zr.Close()
		if copyErr != nil {
			return written, total, copyErr
		}
		if closeErr != nil {
			return written, total, closeErr
		}
		written++
		total += n
	}
	return written, total, nil
}

func include(name, only string) bool {
	switch only {
	case "res":
		return strings.HasPrefix(name, "res/")
	case "src":
		return strings.HasPrefix(name, "src/")
	default:
		return name == "app.lst" || strings.HasPrefix(name, "res/") || strings.HasPrefix(name, "src/")
	}
}

func safeName(name string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
	if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("unsafe MZIP entry %q", name)
	}
	return clean, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "mzip:", err)
	os.Exit(1)
}
