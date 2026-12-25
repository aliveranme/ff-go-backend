package protocol

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestContainerVectors(t *testing.T) {
	key := make([]byte, 32)
	iv := make([]byte, 16)
	for i := range key {
		key[i] = byte(i)
	}
	for i := range iv {
		iv[i] = byte(i)
	}

	tests := []struct {
		name    string
		plain   string
		wantHex string
	}{
		{
			name:    "json payload",
			plain:   `{"errcode":0,"data":{"n":1},"中文":"测试"}`,
			wantHex: "465a4a4830335d16679fe0d3f92938d2240db8f5e526ea9ef979ee2d8b01897e80f42c240ce3681a3e6c2d12c59a050936b2acdfb8f4",
		},
		{
			name:    "aligned plaintext gets a full block",
			plain:   "xxxxxxxxxxxxxxxx",
			wantHex: "465a4a483033a4cd054c7e4ba6a4359c1b02e48d2a7bcd658bceb45460e15b549109d84a8012",
		},
		{
			name:    "single byte",
			plain:   "x",
			wantHex: "465a4a48303336731015743629747f71791d3c2a8213",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EncryptContainer([]byte(tt.plain), "FZJH03", key, iv)
			if err != nil {
				t.Fatalf("EncryptContainer() error = %v", err)
			}
			if string(got) != tt.wantHex {
				t.Fatalf("EncryptContainer() = %s, want %s", got, tt.wantHex)
			}

			back, err := DecryptContainer([]byte(tt.wantHex), "FZJH03", key, iv)
			if err != nil {
				t.Fatalf("DecryptContainer() error = %v", err)
			}
			if !bytes.Equal(back, []byte(tt.plain)) {
				t.Fatalf("DecryptContainer() = %q, want %q", back, tt.plain)
			}
		})
	}
}

func TestContainerRejectsBadInput(t *testing.T) {
	key := bytes.Repeat([]byte{'a'}, 32)
	iv := bytes.Repeat([]byte{'b'}, 16)

	if _, err := EncryptContainer([]byte("x"), "SHORT", key, iv); err == nil {
		t.Fatal("short magic accepted")
	}
	if _, err := EncryptContainer([]byte("x"), "FZJH03", key[:16], iv); err == nil {
		t.Fatal("short key accepted")
	}
	if _, err := DecryptContainer([]byte("zz"), "FZJH03", key, iv); err == nil {
		t.Fatal("bad hex accepted")
	}
}

func TestSignatureVector(t *testing.T) {
	body := []byte(`{"errcode":0,"data":{"n":1},"中文":"测试"}`)
	got := Signature("1700000000.1234", "0102030405060708090a0b0c", body, "poc-token")
	const want = "b163d3a9a7469d931c33f66dfde62ddd"
	if got != want {
		t.Fatalf("Signature() = %s, want %s", got, want)
	}
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		Key:            bytes.Repeat([]byte{'k'}, 32),
		IV:             bytes.Repeat([]byte{'i'}, 16),
		SessionKeyFile: filepath.Join(dir, "session_key.txt"),
		ClientKeyFile:  filepath.Join(dir, "client_key.txt"),
		TokenFile:      filepath.Join(dir, "token.txt"),
		UUIDFile:       filepath.Join(dir, "uuid.txt"),
	}

	first, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	second, err := New(cfg)
	if err != nil {
		t.Fatalf("New() second error = %v", err)
	}
	if first.SessionKey() != second.SessionKey() || first.Token() != second.Token() || first.PrivateUUID() != second.PrivateUUID() {
		t.Fatal("persisted secrets changed between starts")
	}

	rotated, err := first.RotateToken()
	if err != nil {
		t.Fatalf("RotateToken() error = %v", err)
	}
	if len(rotated) != 32 || rotated == second.Token() {
		t.Fatalf("RotateToken() = %q", rotated)
	}

	body, err := first.BusinessJSON(map[string]string{"ok": "1"})
	if err != nil {
		t.Fatalf("BusinessJSON() error = %v", err)
	}
	plain, err := second.DecryptBusiness(body)
	if err != nil {
		t.Fatalf("DecryptBusiness() error = %v", err)
	}
	if string(plain) != `{"ok":"1"}` {
		t.Fatalf("roundtrip = %s", plain)
	}
}

func TestBootstrapConfigShape(t *testing.T) {
	store, err := New(Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := store.BootstrapConfig()
	if err != nil {
		t.Fatal(err)
	}
	plain, err := DecryptContainer(body, "JHHU02", store.cfg.Key, store.cfg.IV)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(plain, []byte(`serverList`)) || !bytes.Contains(plain, []byte(`_common`)) {
		t.Fatalf("unexpected bootstrap payload: %s", plain)
	}
}

func TestBootstrapConfigTrailingSlashOnUpdateHost(t *testing.T) {
	store, err := New(Config{
		Key:         bytes.Repeat([]byte{'k'}, 32),
		IV:          bytes.Repeat([]byte{'i'}, 16),
		BackendHost: "http://127.0.0.1:7901",
		UpdateHost:  "http://127.0.0.1:7901",
		SocketHost:  "127.0.0.1:7901",
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := store.BootstrapConfig()
	if err != nil {
		t.Fatal(err)
	}
	plain, err := DecryptContainer(body, "JHHU02", store.cfg.Key, store.cfg.IV)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(plain, &envelope); err != nil {
		t.Fatal(err)
	}
	var inner struct {
		Common struct {
			ServerList []struct {
				Host string `json:"host"`
			} `json:"serverList"`
			UpdateList []struct {
				Host string `json:"host"`
			} `json:"updateList"`
		} `json:"_common"`
	}
	if err := json.Unmarshal([]byte(envelope.Data), &inner); err != nil {
		t.Fatal(err)
	}
	if len(inner.Common.ServerList) == 0 || inner.Common.ServerList[0].Host != "http://127.0.0.1:7901/" {
		t.Fatalf("serverList = %+v", inner.Common.ServerList)
	}
	if len(inner.Common.UpdateList) == 0 || inner.Common.UpdateList[0].Host != "http://127.0.0.1:7901/" {
		t.Fatalf("updateList = %+v", inner.Common.UpdateList)
	}
}
