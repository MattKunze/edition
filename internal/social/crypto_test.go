package social

import (
	"bytes"
	"context"
	"encoding/hex"
	"sync"
	"testing"

	"github.com/obra/edition/internal/db"
)

type testCredentials struct {
	AppPassword string `json:"app_password"`
	AccessJWT   string `json:"access_jwt"`
	RefreshJWT  string `json:"refresh_jwt"`
	DID         string `json:"did"`
}

func TestEncryptDecryptJSONRoundTripAndErrors(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	in := testCredentials{
		AppPassword: "xxxx-yyyy-zzzz-wwww",
		AccessJWT:   "header.payload.sig",
		RefreshJWT:  "refresh.payload.sig",
		DID:         "did:plc:testuser123",
	}

	ct1, err := EncryptJSON(key, in)
	if err != nil {
		t.Fatalf("EncryptJSON first call: %v", err)
	}
	ct2, err := EncryptJSON(key, in)
	if err != nil {
		t.Fatalf("EncryptJSON second call: %v", err)
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatal("EncryptJSON produced deterministic ciphertext across calls; expected random nonce")
	}
	if bytes.Contains(ct1, []byte(in.AppPassword)) || bytes.Contains(ct1, []byte(in.AccessJWT)) {
		t.Fatal("ciphertext contains plaintext secret bytes")
	}

	var out testCredentials
	if err := DecryptJSON(key, ct1, &out); err != nil {
		t.Fatalf("DecryptJSON: %v", err)
	}
	if out != in {
		t.Fatalf("round-trip = %+v, want %+v", out, in)
	}

	// Tampered ciphertext must be rejected.
	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0xff
	if err := DecryptJSON(key, tampered, &out); err == nil {
		t.Fatal("DecryptJSON accepted tampered ciphertext")
	}

	// Truncated ciphertext must be rejected.
	for _, size := range []int{0, 5, 11, 12} {
		if err := DecryptJSON(key, ct1[:size], &out); err == nil {
			t.Fatalf("DecryptJSON accepted truncated ciphertext of len %d", size)
		}
	}

	// Wrong key must be rejected.
	wrongKey := bytes.Repeat([]byte{0x99}, 32)
	if err := DecryptJSON(wrongKey, ct1, &out); err == nil {
		t.Fatal("DecryptJSON accepted wrong key")
	}

	// Invalid key lengths must be rejected on both encrypt and decrypt.
	for _, badKey := range [][]byte{nil, {}, make([]byte, 16), make([]byte, 31), make([]byte, 33)} {
		if _, err := EncryptJSON(badKey, in); err == nil {
			t.Fatalf("EncryptJSON accepted %d-byte key", len(badKey))
		}
		if err := DecryptJSON(badKey, ct1, &out); err == nil {
			t.Fatalf("DecryptJSON accepted %d-byte key", len(badKey))
		}
	}
}

func TestEnsureCredentialsKeyPersistsAndConverges(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)

	const callers = 8
	keys := make([][]byte, callers)
	errs := make([]error, callers)

	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			keys[idx], errs[idx] = EnsureCredentialsKey(ctx, d)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d EnsureCredentialsKey: %v", i, err)
		}
		if len(keys[i]) != 32 {
			t.Fatalf("caller %d key length = %d, want 32", i, len(keys[i]))
		}
		if !bytes.Equal(keys[i], keys[0]) {
			t.Fatalf("caller %d key = %x, want %x", i, keys[i], keys[0])
		}
	}

	// Subsequent call returns the exact persisted key.
	again, err := EnsureCredentialsKey(ctx, d)
	if err != nil {
		t.Fatalf("second EnsureCredentialsKey: %v", err)
	}
	if !bytes.Equal(again, keys[0]) {
		t.Fatalf("persisted key = %x, want %x", again, keys[0])
	}

	// Stored value in app_settings is valid 64-char hex encoding of the key.
	var storedHex string
	if err := d.QueryRow(ctx,
		`SELECT value FROM app_settings WHERE key = 'social_credentials_key'`).Scan(&storedHex); err != nil {
		t.Fatalf("query stored credentials key: %v", err)
	}
	decoded, err := hex.DecodeString(storedHex)
	if err != nil || !bytes.Equal(decoded, keys[0]) {
		t.Fatalf("stored hex %q decoded = %x (err %v), want %x", storedHex, decoded, err, keys[0])
	}
}
