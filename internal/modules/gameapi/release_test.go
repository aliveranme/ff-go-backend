package gameapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
	"aliveranme.io/ff-go-backend/internal/platform/release"
)

func TestReleaseManifestSignatureGate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "update.zip"), []byte("MZIP"), 0o644); err != nil {
		t.Fatal(err)
	}
	updateMD5, updateSize, err := release.FileMD5(filepath.Join(dir, "update.zip"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := release.Manifest{
		Version:     2103,
		VersionName: "2.1.03",
		HotUpdate:   &release.Artifact{File: "update.zip", MD5: updateMD5, Size: updateSize, Format: "mzip", Verified: true},
	}
	privateKey := filepath.Join(dir, "release-private.pem")
	publicKey := filepath.Join(dir, "release-public.pem")
	if err := release.GenerateKey(privateKey, publicKey); err != nil {
		t.Fatal(err)
	}
	if err := release.SignManifest(&manifest, privateKey); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Save(dir); err != nil {
		t.Fatal(err)
	}

	version := func(key string) float64 {
		t.Helper()
		proto, err := protocol.New(protocol.Config{Key: testKey, IV: testIV})
		if err != nil {
			t.Fatal(err)
		}
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		mux := http.NewServeMux()
		New(proto, log, WithRelease(dir, "http://127.0.0.1:7901"), WithReleasePublicKey(key)).Register(mux)
		server := httptest.NewServer(mux)
		defer server.Close()
		resp, err := server.Client().Post(server.URL+"/api/service_android/get_version_info", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		plain, err := protocol.DecryptContainer(body, "JHHU02", testKey, testIV)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(plain, &out); err != nil {
			t.Fatal(err)
		}
		code, _ := out.Data["versionCode"].(float64)
		return code
	}

	if got := version(publicKey); got != 2103 {
		t.Fatalf("signed manifest versionCode = %v, want 2103", got)
	}
	_, otherPublic := filepath.Join(dir, "other-private.pem"), filepath.Join(dir, "other-public.pem")
	if err := release.GenerateKey(filepath.Join(dir, "other-private.pem"), otherPublic); err != nil {
		t.Fatal(err)
	}
	if got := version(otherPublic); got != 1 {
		t.Fatalf("invalid signature versionCode = %v, want fallback 1", got)
	}
}

func TestLocalReleaseGate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "update.zip"), []byte("MZIP"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.apk"), []byte("apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	apkMD5, apkSize, err := release.FileMD5(filepath.Join(dir, "app.apk"))
	if err != nil {
		t.Fatal(err)
	}
	updateMD5, updateSize, err := release.FileMD5(filepath.Join(dir, "update.zip"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := release.Manifest{
		Version:     2103,
		VersionName: "2.1.03",
		Force:       true,
		APK:         &release.Artifact{File: "app.apk", MD5: apkMD5, Size: apkSize},
		HotUpdate:   &release.Artifact{File: "update.zip", MD5: updateMD5, Size: updateSize, Format: "mzip", Verified: true},
	}
	if err := manifest.Save(dir); err != nil {
		t.Fatal(err)
	}
	proto, err := protocol.New(protocol.Config{Key: testKey, IV: testIV})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	New(proto, log, WithRelease(dir, "http://127.0.0.1:7901")).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	resp0, err := server.Client().Post(server.URL+"/api/service_android/get_version_info", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp0.Body)
	_ = resp0.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	plain, err := protocol.DecryptContainer(body, "JHHU02", testKey, testIV)
	if err != nil {
		t.Fatal(err)
	}
	var version struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(plain, &version); err != nil {
		t.Fatal(err)
	}
	if version.Data["versionCode"] != float64(2103) {
		t.Fatalf("versionCode = %v", version.Data["versionCode"])
	}
	if version.Data["isOpen"] != "yes" {
		t.Fatalf("isOpen = %v", version.Data["isOpen"])
	}
	if version.Data["url"] != "http://127.0.0.1:7901/local/update/app.apk" {
		t.Fatalf("url = %v", version.Data["url"])
	}

	req, err := http.NewRequest(http.MethodGet, server.URL+"/v1/checkUpdate", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("hotver", "1")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	updateBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	updatePlain, err := protocol.DecryptContainer(updateBody, "JHHU02", testKey, testIV)
	if err != nil {
		t.Fatal(err)
	}
	var update struct {
		Errcode int            `json:"errcode"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(updatePlain, &update); err != nil {
		t.Fatal(err)
	}
	if update.Errcode != 0 || update.Data["new_ver"] != float64(2103) {
		t.Fatalf("checkUpdate = %s", updatePlain)
	}
	if update.Data["cdn"] != "http://127.0.0.1:7901/local/update/update.zip" {
		t.Fatalf("cdn = %v", update.Data["cdn"])
	}

	manifestBody := getBody(t, server.Client(), server.URL+"/local/update/manifest.json")
	if len(manifestBody) == 0 {
		t.Fatal("manifest is empty")
	}
	if got := getBody(t, server.Client(), server.URL+"/local/update/update.zip"); string(got) != "MZIP" {
		t.Fatalf("hot update file = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "update.zip"), []byte("EVIL"), 0o644); err != nil {
		t.Fatal(err)
	}
	tampered, err := server.Client().Get(server.URL + "/local/update/update.zip")
	if err != nil {
		t.Fatal(err)
	}
	tamperedBody, err := io.ReadAll(tampered.Body)
	_ = tampered.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if tampered.StatusCode == http.StatusOK || string(tamperedBody) == "EVIL" {
		t.Fatalf("tampered artifact was served: status=%d body=%q", tampered.StatusCode, tamperedBody)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret, err := server.Client().Get(server.URL + "/local/update/secret.txt")
	if err != nil {
		t.Fatal(err)
	}
	_ = secret.Body.Close()
	if secret.StatusCode != http.StatusNotFound {
		t.Fatalf("unlisted release file status = %d, want 404", secret.StatusCode)
	}
}
