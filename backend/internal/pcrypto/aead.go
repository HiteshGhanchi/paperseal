// Package pcrypto implements PaperSeal's cryptography: AES-256-GCM sealing,
// Shamir secret sharing over GF(2^8), X25519 sealed boxes and commitments.
package pcrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
)

var blobMagic = []byte("PSL1")

// KeySize is the AES-256 key size.
const KeySize = 32

// NewKey returns a fresh random 256-bit key.
func NewKey() ([]byte, error) {
	k := make([]byte, KeySize)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	return k, nil
}

// AAD builds the associated data that binds a ciphertext to its exam/object.
func AAD(examID, object string) []byte { return []byte("paperseal/v1|" + examID + "|" + object) }

// Seal encrypts plaintext: "PSL1" || nonce(12) || AES-256-GCM(ct||tag).
func Seal(key, plaintext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	out := append(append([]byte{}, blobMagic...), nonce...)
	return gcm.Seal(out, nonce, plaintext, aad), nil
}

// Open decrypts and authenticates a blob produced by Seal.
func Open(key, blob, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(blob) < len(blobMagic)+ns+gcm.Overhead() || string(blob[:4]) != string(blobMagic) {
		return nil, errors.New("pcrypto: malformed blob")
	}
	nonce := blob[4 : 4+ns]
	pt, err := gcm.Open(nil, nonce, blob[4+ns:], aad)
	if err != nil {
		return nil, errors.New("pcrypto: authentication failed")
	}
	return pt, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("pcrypto: key must be 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// SHA256Hex returns the lowercase hex SHA-256 of b.
func SHA256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// KeyCommitment commits to the paper key without revealing it.
func KeyCommitment(key []byte) string {
	return SHA256Hex(append([]byte("paperseal/key/v1"), key...))
}

// Zero overwrites b.
func Zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// RandomBytes returns n random bytes.
func RandomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := io.ReadFull(rand.Reader, b)
	return b, err
}
