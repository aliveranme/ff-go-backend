package release

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestAdoptClientUpdateAndManifestSignature(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "updatePackage")
	if err := os.WriteFile(pkg, append([]byte("MZIP"), []byte("payload")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "release")
	manifest, err := AdoptClientUpdate(pkg, out, 2103, "2.1.03", true)
	if err != nil {
		t.Fatalf("AdoptClientUpdate: %v", err)
	}
	if manifest.HotUpdate == nil || manifest.HotUpdate.Format != "mzip" || !manifest.HotUpdate.Verified {
		t.Fatalf("manifest = %+v", manifest)
	}
	if err := ValidateArtifacts(out, manifest); err != nil {
		t.Fatalf("ValidateArtifacts: %v", err)
	}
	priv := filepath.Join(dir, "key.pem")
	pub := filepath.Join(dir, "key.pub.pem")
	if err := GenerateKey(priv, pub); err != nil {
		t.Fatal(err)
	}
	if err := SignManifest(manifest, priv); err != nil {
		t.Fatalf("SignManifest: %v", err)
	}
	if err := VerifyManifest(manifest, pub); err != nil {
		t.Fatalf("VerifyManifest: %v", err)
	}
	manifest.Version++
	if err := VerifyManifest(manifest, pub); err == nil {
		t.Fatal("tampered manifest signature accepted")
	}
}

func TestAdoptRejectsNonMZIP(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "updatePackage")
	if err := os.WriteFile(pkg, []byte("PK\x03\x04not-mzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AdoptClientUpdate(pkg, filepath.Join(dir, "out"), 1, "1", false); err == nil {
		t.Fatal("plain ZIP was accepted as a client update")
	}
}

func TestVerifyGoAPK(t *testing.T) {
	dir := t.TempDir()
	apk := filepath.Join(dir, "app.apk")
	f, err := os.Create(apk)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range []string{
		"AndroidManifest.xml", "classes.dex", "assets/ff-protocol.json",
		"lib/arm64-v8a/libffserver.so",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := VerifyGoAPK(apk); err != nil {
		t.Fatalf("VerifyGoAPK: %v", err)
	}
}

func TestVerifyGoAPKRejectsPythonPayload(t *testing.T) {
	dir := t.TempDir()
	apk := filepath.Join(dir, "bad.apk")
	f, err := os.Create(apk)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range []string{
		"AndroidManifest.xml", "classes.dex", "assets/ff-protocol.json",
		"lib/arm64-v8a/libffserver.so", "assets/jhserver.zip",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := VerifyGoAPK(apk); err == nil {
		t.Fatal("Python payload was accepted")
	}
}

func TestLoadRejectsUnverifiedHotUpdate(t *testing.T) {
	dir := t.TempDir()
	manifest := Manifest{
		Version: 1,
		HotUpdate: &Artifact{
			File: "update.zip", Size: 4,
		},
	}
	if err := manifest.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("unverified/plain ZIP hot update was published")
	}
}

func TestSafeName(t *testing.T) {
	for _, bad := range []string{"../x", "/etc/passwd", "a/../../x", ""} {
		if _, err := SafeName(bad); err == nil {
			t.Fatalf("SafeName(%q) accepted", bad)
		}
	}
	if got, err := SafeName("res/a.lua"); err != nil || got != "res/a.lua" {
		t.Fatalf("SafeName = %q, %v", got, err)
	}
}
