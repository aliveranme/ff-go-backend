// Command nativepatch replaces a fixed-size C string inside an Android native
// library and NUL-pads the remainder. It is used to redirect the official
// bootstrap API host to the local Go gate without changing binary offsets.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	in := flag.String("in", "", "input ELF")
	out := flag.String("out", "", "output ELF")
	old := flag.String("old", "", "old C string")
	replacement := flag.String("new", "", "new C string (must not be longer)")
	flag.Parse()
	if *in == "" || *out == "" || *old == "" || *replacement == "" {
		fail(errors.New("-in, -out, -old and -new are required"))
	}
	if len(*replacement) > len(*old) {
		fail(fmt.Errorf("replacement length %d exceeds old length %d", len(*replacement), len(*old)))
	}
	if strings.ContainsRune(*old, 0) || strings.ContainsRune(*replacement, 0) {
		fail(errors.New("urls must not contain nul bytes"))
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		fail(err)
	}
	pattern := append([]byte(*old), 0)
	if count := bytes.Count(raw, pattern); count != 1 {
		fail(fmt.Errorf("expected one complete configuration url in %q, found %d", *in, count))
	}
	offset := bytes.Index(raw, pattern)
	slot := raw[offset : offset+len(pattern)]
	clear(slot)
	copy(slot, *replacement)
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("updated configuration url in %s\n", *out)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nativepatch:", err)
	os.Exit(1)
}
