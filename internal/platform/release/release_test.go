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
	manifest, err := AdoptClientUpdate(pkg, out, 2103, "2.1.03", true, expectationFor(t, pkg, 2103))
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
	if _, err := AdoptClientUpdate(pkg, filepath.Join(dir, "out"), 1, "1", false, expectationFor(t, pkg, 1)); err == nil {
		t.Fatal("plain ZIP was accepted as a client update")
	}
}

func TestAdoptRejectsForgedPackage(t *testing.T) {
	dir := t.TempDir()
	official := filepath.Join(dir, "official")
	if err := os.WriteFile(official, []byte("MZIP-official-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	forged := filepath.Join(dir, "forged")
	if err := os.WriteFile(forged, []byte("MZIP-forged-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	expected := expectationFor(t, official, 2103)
	if _, err := AdoptClientUpdate(forged, filepath.Join(dir, "out"), 2103, "2.1.03", true, expected); err == nil {
		t.Fatal("forged MZIP package with mismatched official md5 was accepted")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "out"))
	if err == nil && len(entries) != 0 {
		t.Fatalf("rejected package left files behind: %v", entries)
	}
}

func TestAdoptRejectsMissingExpectation(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "updatePackage")
	if err := os.WriteFile(pkg, []byte("MZIPpayload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AdoptClientUpdate(pkg, filepath.Join(dir, "out"), 2103, "2.1.03", false, ClientUpdateExpectation{}); err == nil {
		t.Fatal("missing trusted expectation was accepted")
	}
}

func TestLoadOfficialUpdate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "officialupdate.json")
	raw := `{"version":2103,"md5":"0123456789abcdef0123456789abcdef","path":"cache/updatePackage","size":4096,"cached":true}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	expected, err := LoadOfficialUpdate(path)
	if err != nil {
		t.Fatalf("LoadOfficialUpdate: %v", err)
	}
	if expected.Version != 2103 || expected.Size != 4096 || expected.Path == "" {
		t.Fatalf("expected = %+v", expected)
	}
	if err := os.WriteFile(path, []byte(`{"version":2103,"md5":"not-a-md5","size":4096}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOfficialUpdate(path); err == nil {
		t.Fatal("invalid officialupdate md5 was accepted")
	}
}

func TestValidateArtifactsRequiresChecksum(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.apk"), []byte("apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{
		Version: 1,
		APK:     &Artifact{File: "app.apk", Size: 3},
	}
	if err := ValidateArtifacts(dir, &manifest); err == nil {
		t.Fatal("artifact without md5 was accepted")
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

func TestLoadRejectsMissingChecksum(t *testing.T) {
	dir := t.TempDir()
	manifest := Manifest{
		Version: 1,
		HotUpdate: &Artifact{
			File: "updatePackage", Format: "mzip", Verified: true, Size: 4,
		},
	}
	if err := manifest.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("hot update without trusted md5 was published")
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

func expectationFor(t *testing.T, path string, version int64) ClientUpdateExpectation {
	t.Helper()
	md5sum, size, err := FileMD5(path)
	if err != nil {
		t.Fatal(err)
	}
	return ClientUpdateExpectation{Version: version, MD5: md5sum, Size: size}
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
