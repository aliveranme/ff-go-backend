package protocol

import (
	"bytes"
	"testing"
)

func TestMarshalJSONKeepsHTMLCharactersRaw(t *testing.T) {
	body, err := MarshalJSON(map[string]any{"op": "<", "text": "a&b>c"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte(`"op":"<"`)) || !bytes.Contains(body, []byte(`"text":"a&b>c"`)) {
		t.Fatalf("MarshalJSON escaped HTML characters: %s", body)
	}
	if bytes.Contains(body, []byte(`\u003c`)) || bytes.Contains(body, []byte(`\u0026`)) || bytes.Contains(body, []byte(`\u003e`)) {
		t.Fatalf("MarshalJSON contains HTML escapes: %s", body)
	}
}

func TestBusinessJSONKeepsHTMLCharactersRaw(t *testing.T) {
	store, err := New(Config{
		Key:          bytes.Repeat([]byte{1}, 32),
		IV:           bytes.Repeat([]byte{2}, 16),
		SessionMagic: DefaultSessionMagic,
		ClientKey:    bytes.Repeat([]byte{3}, 32),
		SessionKey:   []byte("12345678901234567890123456789012"),
		PrivateUUID:  "0123456789abcdef0123456789abcdef",
	})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := store.BusinessJSON(map[string]any{"op": "<"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := store.DecryptBusiness(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(plain, []byte(`"op":"<"`)) {
		t.Fatalf("BusinessJSON payload escaped HTML: %s", plain)
	}
}
