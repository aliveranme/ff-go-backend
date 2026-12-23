package release

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ClientUpdateExpectation is the trusted metadata emitted by tools/officialupdate.
// AdoptClientUpdate refuses to mark a package Verified without a matching
// Version, MD5 and Size from that source.
type ClientUpdateExpectation struct {
	Version int64  `json:"version"`
	MD5     string `json:"md5"`
	Size    int64  `json:"size"`
	Path    string `json:"path,omitempty"`
	Cached  bool   `json:"cached"`
}

// LoadOfficialUpdate reads the JSON result emitted by tools/officialupdate.
func LoadOfficialUpdate(path string) (ClientUpdateExpectation, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ClientUpdateExpectation{}, fmt.Errorf("release: reading officialupdate result: %w", err)
	}
	var expected ClientUpdateExpectation
	if err := json.Unmarshal(raw, &expected); err != nil {
		return ClientUpdateExpectation{}, fmt.Errorf("release: decoding officialupdate result: %w", err)
	}
	if expected.Version <= 0 {
		return ClientUpdateExpectation{}, errors.New("release: officialupdate result has no version")
	}
	if !isMD5Hex(expected.MD5) {
		return ClientUpdateExpectation{}, errors.New("release: officialupdate result has no valid md5")
	}
	if expected.Size <= 0 {
		return ClientUpdateExpectation{}, errors.New("release: officialupdate result has no size")
	}
	return expected, nil
}

// AdoptClientUpdate publishes an updatePackage that matches the trusted
// metadata from tools/officialupdate.
//
// It never manufactures a client hot update: the input must be the MZIP package
// downloaded and MD5/size-checked by tools/officialupdate. The server then
// serves the exact bytes the official client understands.
func AdoptClientUpdate(packagePath, outDir string, version int64, versionName string, force bool, expected ClientUpdateExpectation) (*Manifest, error) {
	if version <= 0 || expected.Version != version {
		return nil, errors.New("release: version must be positive and match officialupdate")
	}
	if !isMD5Hex(expected.MD5) {
		return nil, errors.New("release: trusted expected MD5 is required")
	}
	if expected.Size <= 0 {
		return nil, errors.New("release: trusted expected size is required")
	}
	if versionName == "" {
		versionName = fmt.Sprintf("%d", version)
	}
	src, err := os.Open(packagePath)
	if err != nil {
		return nil, fmt.Errorf("release: opening updatePackage: %w", err)
	}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(src, magic); err != nil {
		_ = src.Close()
		return nil, fmt.Errorf("release: reading updatePackage header: %w", err)
	}
	_ = src.Close()
	if string(magic) != "MZIP" {
		return nil, errors.New("release: updatePackage is not an MZIP container")
	}
	md5sum, size, err := FileMD5(packagePath)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(md5sum, expected.MD5) {
		return nil, fmt.Errorf("release: updatePackage md5 mismatch: got %s want %s", md5sum, expected.MD5)
	}
	if size != expected.Size {
		return nil, fmt.Errorf("release: updatePackage size mismatch: got %d want %d", size, expected.Size)
	}
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		return nil, err
	}
	target := filepath.Join(outDir, "updatePackage")
	if err := copyFile(packagePath, target); err != nil {
		return nil, err
	}
	return &Manifest{
		Version:     version,
		VersionName: versionName,
		Force:       force,
		GeneratedAt: time.Now().UTC(),
		HotUpdate: &Artifact{
			File:     "updatePackage",
			MD5:      md5sum,
			Size:     size,
			Format:   "mzip",
			Verified: true,
		},
	}, nil
}

// SignManifest signs the manifest JSON (without Signature) with an Ed25519 key.
func SignManifest(manifest *Manifest, privateKeyPath string) error {
	key, err := LoadPrivateKey(privateKeyPath)
	if err != nil {
		return err
	}
	payload, err := manifestPayload(manifest)
	if err != nil {
		return err
	}
	manifest.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, payload))
	return nil
}

// VerifyManifest verifies manifest.Signature with an Ed25519 public key.
func VerifyManifest(manifest *Manifest, publicKeyPath string) error {
	if manifest.Signature == "" {
		return errors.New("release: manifest has no signature")
	}
	raw, err := os.ReadFile(publicKeyPath)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return errors.New("release: public key is not PEM")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	key, ok := pub.(ed25519.PublicKey)
	if !ok {
		return errors.New("release: public key is not Ed25519")
	}
	signature, err := base64.StdEncoding.DecodeString(manifest.Signature)
	if err != nil {
		return err
	}
	payload, err := manifestPayload(manifest)
	if err != nil {
		return err
	}
	if !ed25519.Verify(key, payload, signature) {
		return errors.New("release: manifest signature mismatch")
	}
	return nil
}

// GenerateKey writes an Ed25519 private key and public key as PEM.
func GenerateKey(privatePath, publicPath string) error {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(privatePath), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(privatePath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}), 0o600); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(publicPath), 0o750); err != nil {
		return err
	}
	return os.WriteFile(publicPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), 0o644)
}

// LoadPrivateKey reads an Ed25519 PKCS#8 private key.
func LoadPrivateKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("release: private key is not PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("release: private key is not Ed25519")
	}
	return priv, nil
}

func manifestPayload(manifest *Manifest) ([]byte, error) {
	copy := *manifest
	copy.Signature = ""
	return json.Marshal(copy)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmp, dst)
}
