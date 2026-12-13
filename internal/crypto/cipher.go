package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	keyFileName             = ".master.key"
	DefaultDockerSecretPath = "/run/secrets/wrtpulse_master_key"
)

// KeyMetadata describes where the active AES-256 master key was loaded from without exposing the key itself.
type KeyMetadata struct {
	Source          string `json:"source"`            // docker_secret, env, data_keyfile, memory
	KeyPath         string `json:"key_path"`          // file path if loaded from disk/secret
	Fingerprint     string `json:"fingerprint"`       // first 12 hex chars of SHA-256(key)
	Algorithm       string `json:"algorithm"`         // AES-256-GCM
	SeparatedFromDB bool   `json:"separated_from_db"` // true when not stored in dataDir alongside SQLite
}

// Cipher encrypts and decrypts secrets at rest using AES-256-GCM.
type Cipher struct {
	aead        cipher.AEAD
	rawKey      []byte
	source      string
	keyPath     string
	fingerprint string
}

// NewFromKey constructs a Cipher from a raw 32-byte AES-256 key.
func NewFromKey(key []byte) (*Cipher, error) {
	return newFromKeyWithMeta(key, "memory", "")
}

func newFromKeyWithMeta(key []byte, source, keyPath string) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("aes-256 key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	rawCopy := make([]byte, 32)
	copy(rawCopy, key)
	sum := sha256.Sum256(rawCopy)
	return &Cipher{
		aead:        aead,
		rawKey:      rawCopy,
		source:      source,
		keyPath:     keyPath,
		fingerprint: hex.EncodeToString(sum[:])[:12],
	}, nil
}

// Metadata returns non-sensitive information about the active encryption key.
func (c *Cipher) Metadata() KeyMetadata {
	return KeyMetadata{
		Source:          c.source,
		KeyPath:         c.keyPath,
		Fingerprint:     c.fingerprint,
		Algorithm:       "AES-256-GCM",
		SeparatedFromDB: c.source != "data_keyfile",
	}
}

// EncryptWithRawKey encrypts plaintext using an arbitrary 32-byte AES-256-GCM key.
func EncryptWithRawKey(key, plaintext []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("aes-256 key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return aead.Seal(nonce, nonce, plaintext, nil), nil
}

// DecryptWithRawKey decrypts output produced by EncryptWithRawKey.
func DecryptWithRawKey(key, sealed []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("aes-256 key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := aead.NonceSize()
	if len(sealed) < nonceSize {
		return nil, errors.New("ciphertext shorter than nonce")
	}
	nonce, payload := sealed[:nonceSize], sealed[nonceSize:]
	plain, err := aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt payload: %w", err)
	}
	return plain, nil
}

// ExportRawKey returns a copy of the active 32-byte AES-256 key.
func (c *Cipher) ExportRawKey() []byte {
	out := make([]byte, len(c.rawKey))
	copy(out, c.rawKey)
	return out
}

// ExportKeyBase64 returns the canonical 32-byte base64-encoded master key for admin backup.
func (c *Cipher) ExportKeyBase64() string {
	return base64.StdEncoding.EncodeToString(c.rawKey)
}

// LoadOrCreateMasterKey loads a 32-byte key from envKey (if non-empty) or from
// <dataDir>/.master.key, creating a new 0600 keyfile on first boot if absent.
func LoadOrCreateMasterKey(dataDir, envKey string) (*Cipher, error) {
	return LoadMasterKey(dataDir, envKey, "")
}

// LoadMasterKey loads the 32-byte AES-256 master key using the following priority:
//  1. secretKeyFile (WRTPULSE_SECRET_KEY_FILE) — required to exist and be non-empty if set
//  2. Default Docker secret path (/run/secrets/wrtpulse_master_key) if present on disk
//  3. envKey (WRTPULSE_SECRET_KEY) if non-empty
//  4. Fallback keyfile at <dataDir>/.master.key (auto-generated with 0600 permissions if absent)
func LoadMasterKey(dataDir, envKey, secretKeyFile string) (*Cipher, error) {
	if trimmedPath := strings.TrimSpace(secretKeyFile); trimmedPath != "" {
		raw, err := os.ReadFile(trimmedPath)
		if err != nil {
			return nil, fmt.Errorf("read WRTPULSE_SECRET_KEY_FILE %q: %w", trimmedPath, err)
		}
		trimmedVal := strings.TrimSpace(string(raw))
		if trimmedVal == "" {
			return nil, fmt.Errorf("WRTPULSE_SECRET_KEY_FILE %q is empty", trimmedPath)
		}
		return newFromKeyWithMeta(deriveKey(trimmedVal), "docker_secret", trimmedPath)
	}

	if raw, err := os.ReadFile(DefaultDockerSecretPath); err == nil {
		if trimmedVal := strings.TrimSpace(string(raw)); trimmedVal != "" {
			return newFromKeyWithMeta(deriveKey(trimmedVal), "docker_secret", DefaultDockerSecretPath)
		}
	}

	if strings.TrimSpace(envKey) != "" {
		key := deriveKey(envKey)
		return newFromKeyWithMeta(key, "env", "")
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("ensure data dir %q: %w", dataDir, err)
	}
	keyPath := filepath.Join(dataDir, keyFileName)

	raw, err := os.ReadFile(keyPath)
	if err == nil {
		trimmedVal := strings.TrimSpace(string(raw))
		key, decErr := base64.StdEncoding.DecodeString(trimmedVal)
		if decErr != nil {
			return nil, fmt.Errorf("decode master keyfile %q: %w", keyPath, decErr)
		}
		return newFromKeyWithMeta(key, "data_keyfile", keyPath)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read master keyfile %q: %w", keyPath, err)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate master key: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	if err := os.WriteFile(keyPath, []byte(encoded), 0o600); err != nil {
		return nil, fmt.Errorf("write master keyfile %q: %w", keyPath, err)
	}
	return newFromKeyWithMeta(key, "data_keyfile", keyPath)
}

// DeriveKey accepts either a base64-encoded 32-byte key or hashes an arbitrary passphrase into 32 bytes.
func DeriveKey(raw string) []byte {
	return deriveKey(raw)
}

// deriveKey accepts either a base64-encoded 32-byte key or hashes an arbitrary passphrase.
func deriveKey(raw string) []byte {
	trimmed := strings.TrimSpace(raw)
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte(trimmed))
	return sum[:]
}

// Encrypt encrypts plaintext into a versioned base64 string. Empty plaintext returns "".
func (c *Cipher) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt. Empty input returns "".
func (c *Cipher) Decrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, "v1:") {
		return "", errors.New("unsupported ciphertext version")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, "v1:"))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("ciphertext shorter than nonce")
	}
	nonce, payload := raw[:nonceSize], raw[nonceSize:]
	plain, err := c.aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt payload: %w", err)
	}
	return string(plain), nil
}
