package social

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/obra/edition/internal/db"
)

const (
	credentialsKeySetting = "social_credentials_key"
	credentialsKeyBytes   = 32
)

// EnsureCredentialsKey loads the persistent 32-byte AES-256 key from
// app_settings, generating and storing it once when absent.
func EnsureCredentialsKey(ctx context.Context, d *db.DB) ([]byte, error) {
	if d == nil {
		return nil, errors.New("ensure social credentials key: nil database")
	}
	const query = `SELECT value FROM app_settings WHERE key = ?`
	var hexKey string
	err := d.QueryRow(ctx, query, credentialsKeySetting).Scan(&hexKey)
	if errors.Is(err, db.ErrNoRows) {
		raw := make([]byte, credentialsKeyBytes)
		if _, err := io.ReadFull(rand.Reader, raw); err != nil {
			return nil, fmt.Errorf("generate social credentials key: %w", err)
		}
		if _, err := d.Exec(ctx, `INSERT OR IGNORE INTO app_settings (key, value) VALUES (?, ?)`,
			credentialsKeySetting, hex.EncodeToString(raw)); err != nil {
			return nil, fmt.Errorf("store social credentials key: %w", err)
		}
		err = d.QueryRow(ctx, query, credentialsKeySetting).Scan(&hexKey)
	}
	if err != nil {
		return nil, fmt.Errorf("read social credentials key: %w", err)
	}
	key, err := hex.DecodeString(hexKey)
	if err != nil {
		return nil, fmt.Errorf("decode social credentials key: %w", err)
	}
	if len(key) != credentialsKeyBytes {
		return nil, fmt.Errorf("social credentials key length = %d, want %d", len(key), credentialsKeyBytes)
	}
	return key, nil
}

// EncryptJSON marshals value to JSON and seals it with AES-256-GCM using a
// fresh 12-byte random nonce prepended to the ciphertext.
func EncryptJSON(key []byte, value any) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	plaintext, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal credentials json: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate credentials nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// DecryptJSON authenticates and decrypts an AES-256-GCM payload produced by
// EncryptJSON and unmarshals the JSON plaintext into out.
func DecryptJSON(key []byte, ciphertext []byte, out any) error {
	gcm, err := newGCM(key)
	if err != nil {
		return err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return fmt.Errorf("decrypt credentials: ciphertext length %d shorter than nonce %d", len(ciphertext), gcm.NonceSize())
	}
	plaintext, err := gcm.Open(nil, ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():], nil)
	if err != nil {
		return fmt.Errorf("decrypt credentials: %w", err)
	}
	return json.Unmarshal(plaintext, out)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != credentialsKeyBytes {
		return nil, fmt.Errorf("invalid AES-256 key length %d, want %d", len(key), credentialsKeyBytes)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}
	return cipher.NewGCM(block)
}
