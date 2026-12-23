package release

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// VerifyGoAPK checks that an APK was built by tools/build-singleplayer.ps1:
// it must contain the Go server native library and protocol config, and must not
// contain the old Python jhserver payload.
func VerifyGoAPK(apk string) error {
	zr, err := zip.OpenReader(apk)
	if err != nil {
		return fmt.Errorf("release: opening APK: %w", err)
	}
	defer zr.Close()
	entries := make(map[string]struct{}, len(zr.File))
	for _, file := range zr.File {
		entries[file.Name] = struct{}{}
	}
	for _, required := range []string{
		"AndroidManifest.xml",
		"classes.dex",
		"assets/ff-protocol.json",
		"lib/arm64-v8a/libffserver.so",
	} {
		if _, ok := entries[required]; !ok {
			return fmt.Errorf("release: APK missing %s", required)
		}
	}
	for _, forbidden := range []string{
		"assets/jhserver.zip",
		"assets/fz_stamp_py.txt",
		"assets/fz_stamp_jh.txt",
		"lib/arm64-v8a/libpybin.so",
	} {
		if _, ok := entries[forbidden]; ok {
			return fmt.Errorf("release: APK still contains Python payload %s", forbidden)
		}
	}
	return nil
}

// APKEntries returns the sorted APK archive names for diagnostics.
func APKEntries(apk string) ([]string, error) {
	zr, err := zip.OpenReader(apk)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out := make([]string, 0, len(zr.File))
	for _, file := range zr.File {
		out = append(out, file.Name)
	}
	sort.Strings(out)
	return out, nil
}

// SignAPK aligns and signs an APK with the Android SDK tools. Passwords are
// passed through apksigner flags and never logged.
func SignAPK(ctx context.Context, input, output, keystore, alias, ksPass, keyPass string) error {
	if input == "" || output == "" || keystore == "" {
		return errors.New("release: input, output and keystore are required")
	}
	zipalign, err := exec.LookPath("zipalign")
	if err != nil {
		return errors.New("release: zipalign not found in PATH (install Android build-tools)")
	}
	apksigner, err := exec.LookPath("apksigner")
	if err != nil {
		return errors.New("release: apksigner not found in PATH (install Android build-tools)")
	}
	aligned, err := os.CreateTemp(filepath.Dir(output), "ff-aligned-*.apk")
	if err != nil {
		return err
	}
	alignedPath := aligned.Name()
	_ = aligned.Close()
	defer os.Remove(alignedPath)

	if err := runTool(ctx, zipalign, "-f", "-p", "4", input, alignedPath); err != nil {
		return err
	}
	args := []string{"sign", "--ks", keystore, "--out", output}
	if alias != "" {
		args = append(args, "--ks-key-alias", alias)
	}
	if ksPass != "" {
		args = append(args, "--ks-pass", "pass:"+ksPass)
	}
	if keyPass != "" {
		args = append(args, "--key-pass", "pass:"+keyPass)
	}
	args = append(args, alignedPath)
	if err := runTool(ctx, apksigner, args...); err != nil {
		return err
	}
	return VerifyAPK(ctx, output)
}

// VerifyAPK runs apksigner verify for the produced APK.
func VerifyAPK(ctx context.Context, apk string) error {
	apksigner, err := exec.LookPath("apksigner")
	if err != nil {
		return errors.New("release: apksigner not found in PATH")
	}
	return runTool(ctx, apksigner, "verify", "--print-certs", apk)
}

func runTool(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("release: %s failed: %w: %s", filepath.Base(name), err, strings.TrimSpace(string(out)))
	}
	return nil
}
