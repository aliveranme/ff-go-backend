// Command ffrelease builds the local Android release chain.
//
// APK assembly is delegated to tools/build-singleplayer.ps1, which already
// patches the official baseline, embeds the verified client updatePackage,
// injects lib/arm64-v8a/libffserver.so, and signs the APK. This tool verifies
// those artifacts and publishes only verified client updatePackages.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/release"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "build-apk":
		err = buildAPK(os.Args[2:])
	case "client-update":
		err = clientUpdate(os.Args[2:])
	case "sign":
		err = sign(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	case "keygen":
		err = keygen(os.Args[2:])
	case "help", "-h", "--help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ffrelease:", err)
		os.Exit(1)
	}
}

// buildAPK runs the canonical single-player builder (apktool + Go ARM64 +
// libffserver.so + verified hot update + signing), then verifies the result.
func buildAPK(args []string) error {
	fs := flag.NewFlagSet("build-apk", flag.ContinueOnError)
	base := fs.String("base-apk", "third_party/official/base.apk", "official baseline APK")
	outDir := fs.String("out-dir", "dist", "output directory")
	versionCode := fs.Int64("version-code", 0, "Android versionCode; set above the installed APK for overwrite install")
	versionName := fs.String("version-name", "", "Android versionName")
	buildTools := fs.String("build-tools", "", "Android build-tools directory")
	androidJar := fs.String("android-jar", "", "android.jar")
	keystore := fs.String("keystore", "", "signing keystore")
	alias := fs.String("alias", "ff-singleplayer", "key alias")
	ksPass := fs.String("ks-pass", "", "keystore password")
	keyPass := fs.String("key-pass", "", "key password")
	skipBuild := fs.Bool("verify-only", false, "only verify the newest APK in -out-dir")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*skipBuild {
		script := filepath.Join("tools", "build-singleplayer.ps1")
		if _, err := os.Stat(script); err != nil {
			return fmt.Errorf("build-apk: %w", err)
		}
		shell := "powershell"
		if runtime.GOOS != "windows" {
			shell = "pwsh"
		}
		if *versionCode < 0 {
			return errors.New("build-apk: -version-code must be non-negative")
		}
		cmdArgs := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script,
			"-BaseApk", *base, "-OutDir", *outDir, "-KeyAlias", *alias}
		if *versionCode > 0 {
			cmdArgs = append(cmdArgs, "-VersionCode", fmt.Sprint(*versionCode))
		}
		if *versionName != "" {
			cmdArgs = append(cmdArgs, "-VersionName", *versionName)
		}
		if *buildTools != "" {
			cmdArgs = append(cmdArgs, "-BuildTools", *buildTools)
		}
		if *androidJar != "" {
			cmdArgs = append(cmdArgs, "-AndroidJar", *androidJar)
		}
		if *keystore != "" {
			cmdArgs = append(cmdArgs, "-Keystore", *keystore)
		}
		cmd := exec.Command(shell, cmdArgs...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = os.Environ()
		if *ksPass != "" {
			cmd.Env = append(cmd.Env, "FF_ANDROID_KEYSTORE_PASSWORD="+*ksPass)
		}
		if *keyPass != "" {
			cmd.Env = append(cmd.Env, "FF_ANDROID_KEY_PASSWORD="+*keyPass)
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build-apk: %s failed: %w", shell, err)
		}
	}
	apk, err := newestAPK(*outDir)
	if err != nil {
		return err
	}
	if err := release.VerifyGoAPK(apk); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := release.VerifyAPK(ctx, apk); err != nil {
		return err
	}
	return printJSON(map[string]any{"apk": apk, "verified": true, "version_code": *versionCode, "version_name": *versionName})
}

func clientUpdate(args []string) error {
	fs := flag.NewFlagSet("client-update", flag.ContinueOnError)
	pkg := fs.String("package", "", "verified official updatePackage (MZIP); defaults to officialupdate path")
	out := fs.String("out", "", "release directory")
	official := fs.String("officialupdate", "", "JSON result from tools/officialupdate")
	expectedMD5 := fs.String("expected-md5", "", "trusted MD5 from official update metadata")
	expectedSize := fs.Int64("expected-size", 0, "trusted size from official update metadata")
	version := fs.Int64("version", 0, "hot-update version (defaults to officialupdate version)")
	name := fs.String("name", "", "version name")
	force := fs.Bool("force", false, "force update")
	key := fs.String("key", "", "Ed25519 private key PEM (optional)")
	apkPath := fs.String("apk", "", "APK to publish as the full package (optional)")
	baseURL := fs.String("base-url", "", "public release base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("client-update: -out is required")
	}
	var expected release.ClientUpdateExpectation
	if *official != "" {
		parsed, err := release.LoadOfficialUpdate(*official)
		if err != nil {
			return err
		}
		expected = parsed
	}
	if *pkg == "" {
		*pkg = expected.Path
	}
	if *pkg == "" {
		return errors.New("client-update: -package or officialupdate path is required")
	}
	if *version == 0 {
		*version = expected.Version
	}
	if *version <= 0 {
		return errors.New("client-update: -version must be positive or provided by -officialupdate")
	}
	if expected.Version == 0 {
		expected.Version = *version
	} else if expected.Version != *version {
		return fmt.Errorf("client-update: -version %d does not match officialupdate %d", *version, expected.Version)
	}
	if *expectedMD5 != "" {
		if expected.MD5 != "" && !strings.EqualFold(expected.MD5, *expectedMD5) {
			return errors.New("client-update: -expected-md5 does not match officialupdate md5")
		}
		expected.MD5 = *expectedMD5
	}
	if *expectedSize > 0 {
		if expected.Size > 0 && expected.Size != *expectedSize {
			return errors.New("client-update: -expected-size does not match officialupdate size")
		}
		expected.Size = *expectedSize
	}
	if expected.MD5 == "" || expected.Size <= 0 {
		return errors.New("client-update: provide -officialupdate or both -expected-md5 and -expected-size")
	}
	manifest, err := release.AdoptClientUpdate(*pkg, *out, *version, *name, *force, expected)
	if err != nil {
		return err
	}
	if *apkPath != "" {
		if err := release.VerifyGoAPK(*apkPath); err != nil {
			return err
		}
		if err := os.MkdirAll(*out, 0o750); err != nil {
			return err
		}
		target := filepath.Join(*out, filepath.Base(*apkPath))
		if err := copyFile(*apkPath, target); err != nil {
			return err
		}
		md5sum, size, err := release.FileMD5(target)
		if err != nil {
			return err
		}
		artifact := &release.Artifact{File: filepath.Base(*apkPath), MD5: md5sum, Size: size}
		if *baseURL != "" {
			artifact.URL = trimSlash(*baseURL) + "/local/update/" + artifact.File
		}
		manifest.APK = artifact
	}
	if *key != "" {
		if err := release.SignManifest(manifest, *key); err != nil {
			return err
		}
	}
	if err := manifest.Save(*out); err != nil {
		return err
	}
	return printJSON(manifest)
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	in := fs.String("in", "", "input APK")
	out := fs.String("out", "", "output APK")
	keystore := fs.String("keystore", "", "keystore path")
	alias := fs.String("alias", "", "key alias")
	ksPass := fs.String("ks-pass", "", "keystore password")
	keyPass := fs.String("key-pass", "", "key password")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" || *out == "" || *keystore == "" {
		return errors.New("sign: -in, -out and -keystore are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := release.SignAPK(ctx, *in, *out, *keystore, *alias, *ksPass, *keyPass); err != nil {
		return err
	}
	return printJSON(map[string]any{"output": *out, "signed": true})
}

func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	apk := fs.String("apk", "", "APK to verify")
	manifest := fs.String("manifest", "", "release directory containing manifest.json")
	pubkey := fs.String("pubkey", "", "Ed25519 public key PEM")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *apk == "" && (*manifest == "" || *pubkey == "") {
		return errors.New("verify: provide -apk, or -manifest with -pubkey")
	}
	result := map[string]any{}
	if *apk != "" {
		if err := release.VerifyGoAPK(*apk); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := release.VerifyAPK(ctx, *apk); err != nil {
			return err
		}
		result["apk"] = "ok"
	}
	if *manifest != "" && *pubkey != "" {
		m, err := release.Load(*manifest)
		if err != nil {
			return err
		}
		if err := release.ValidateArtifacts(*manifest, m); err != nil {
			return err
		}
		if err := release.VerifyManifest(m, *pubkey); err != nil {
			return err
		}
		result["manifest"] = "ok"
	}
	return printJSON(result)
}

func keygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	priv := fs.String("private", "config/release_ed25519.pem", "private key output")
	pub := fs.String("public", "config/release_ed25519.pub.pem", "public key output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := release.GenerateKey(*priv, *pub); err != nil {
		return err
	}
	return printJSON(map[string]any{"private": *priv, "public": *pub})
}

func newestAPK(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	type candidate struct {
		path string
		mod  time.Time
	}
	found := make([]candidate, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".apk" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return "", err
		}
		found = append(found, candidate{path: filepath.Join(dir, entry.Name()), mod: info.ModTime()})
	}
	if len(found) == 0 {
		return "", fmt.Errorf("build-apk: no APK in %s", dir)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].mod.After(found[j].mod) })
	return found[0].path, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func trimSlash(value string) string {
	for len(value) > 0 && value[len(value)-1] == '/' {
		value = value[:len(value)-1]
	}
	return value
}

func printJSON(value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, string(raw))
	return err
}

func usage() {
	fmt.Fprint(os.Stderr, `ffrelease - Android release chain

  ffrelease build-apk -out-dir dist -version-code 2103 -version-name 2.1.03 -keystore release.jks
  ffrelease client-update -package third_party/official/hotupdate/<ver>-<md5>/updatePackage \
      -out data/release -version <ver> -key config/release_ed25519.pem
  ffrelease sign -in patched.apk -out signed.apk -keystore release.jks -alias fz
  ffrelease verify -apk dist/ff-go-backend-singleplayer-<ver>-arm64.apk
  ffrelease keygen -private config/release_ed25519.pem -public config/release_ed25519.pub.pem

build-apk delegates to tools/build-singleplayer.ps1; client-update only adopts
an official MZIP package already verified by tools/officialupdate.
`)
}
