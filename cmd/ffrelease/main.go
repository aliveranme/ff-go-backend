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
		cmdArgs := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script,
			"-BaseApk", *base, "-OutDir", *outDir, "-KeyAlias", *alias}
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
	return printJSON(map[string]any{"apk": apk, "verified": true})
}

func clientUpdate(args []string) error {
	fs := flag.NewFlagSet("client-update", flag.ContinueOnError)
	pkg := fs.String("package", "", "verified official updatePackage (MZIP)")
	out := fs.String("out", "", "release directory")
	version := fs.Int64("version", 0, "hot-update version from tools/officialupdate")
	name := fs.String("name", "", "version name")
	force := fs.Bool("force", false, "force update")
	key := fs.String("key", "", "Ed25519 private key PEM (optional)")
	apkPath := fs.String("apk", "", "APK to publish as the full package (optional)")
	baseURL := fs.String("base-url", "", "public release base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *pkg == "" || *out == "" || *version <= 0 {
		return errors.New("client-update: -package, -out and a positive -version are required")
	}
	manifest, err := release.AdoptClientUpdate(*pkg, *out, *version, *name, *force)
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

  ffrelease build-apk -out-dir dist -keystore release.jks
  ffrelease client-update -package third_party/official/hotupdate/<ver>-<md5>/updatePackage \
      -out data/release -version <ver> -key config/release_ed25519.pem
  ffrelease sign -in patched.apk -out signed.apk -keystore release.jks -alias fz
  ffrelease verify -apk dist/ff-go-backend-singleplayer-<ver>-arm64.apk
  ffrelease keygen -private config/release_ed25519.pem -public config/release_ed25519.pub.pem

build-apk delegates to tools/build-singleplayer.ps1; client-update only adopts
an official MZIP package already verified by tools/officialupdate.
`)
}
