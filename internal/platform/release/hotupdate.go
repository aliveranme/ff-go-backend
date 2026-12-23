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
	"time"
)

// AdoptClientUpdate publishes an already-verified official updatePackage.
//
// It never manufactures a client hot update: the input must be the MZIP package
// downloaded and MD5-checked by tools/officialupdate. The server then serves the
// exact bytes the official client understands.
func AdoptClientUpdate(packagePath, outDir string, version int64, versionName string, force bool) (*Manifest, error) {
	if version <= 0 {
		return nil, errors.New("release: version must be positive")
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
