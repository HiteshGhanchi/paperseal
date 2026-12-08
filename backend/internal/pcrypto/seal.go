package pcrypto

import (
	"crypto/rand"
	"errors"
	"io"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/nacl/box"
	"golang.org/x/crypto/nacl/secretbox"
)

// Argon2Params controls password key derivation; tests lower them.
type Argon2Params struct {
	Time    uint32
	Memory  uint32 // KiB
	Threads uint8
}

// KDFParams are the production Argon2id parameters.
var KDFParams = Argon2Params{Time: 3, Memory: 64 * 1024, Threads: 4}

// BoxKeyPair is an X25519 key pair.
type BoxKeyPair struct {
	Public, Private *[32]byte
}

// NewBoxKeyPair generates an X25519 key pair.
func NewBoxKeyPair() (*BoxKeyPair, error) {
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &BoxKeyPair{Public: pub, Private: priv}, nil
}

func deriveKey(password string, salt []byte) *[32]byte {
	k := argon2.IDKey([]byte(password), salt, KDFParams.Time, KDFParams.Memory, KDFParams.Threads, 32)
	var out [32]byte
	copy(out[:], k)
	Zero(k)
	return &out
}

// WrapPrivateKey encrypts a private key under Argon2id(password, salt).
// Output: nonce(24) || secretbox.
func WrapPrivateKey(priv *[32]byte, password string) (wrapped, salt []byte, err error) {
	salt, err = RandomBytes(16)
	if err != nil {
		return nil, nil, err
	}
	var nonce [24]byte
	if _, err := io.ReadFull(rand.Reader, nonce[:]); err != nil {
		return nil, nil, err
	}
	k := deriveKey(password, salt)
	defer Zero(k[:])
	return secretbox.Seal(nonce[:], priv[:], &nonce, k), salt, nil
}

// UnwrapPrivateKey reverses WrapPrivateKey.
func UnwrapPrivateKey(wrapped, salt []byte, password string) (*[32]byte, error) {
	if len(wrapped) < 24+secretbox.Overhead {
		return nil, errors.New("pcrypto: wrapped key too short")
	}
	var nonce [24]byte
	copy(nonce[:], wrapped[:24])
	k := deriveKey(password, salt)
	defer Zero(k[:])
	pt, ok := secretbox.Open(nil, wrapped[24:], &nonce, k)
	if !ok || len(pt) != 32 {
		return nil, errors.New("pcrypto: wrong password")
	}
	var out [32]byte
	copy(out[:], pt)
	Zero(pt)
	return &out, nil
}

// SealTo encrypts payload to an X25519 public key (anonymous sender).
func SealTo(pub *[32]byte, payload []byte) ([]byte, error) {
	return box.SealAnonymous(nil, payload, pub, rand.Reader)
}

// OpenSealed decrypts a SealTo ciphertext.
func OpenSealed(kp *BoxKeyPair, sealed []byte) ([]byte, error) {
	pt, ok := box.OpenAnonymous(nil, sealed, kp.Public, kp.Private)
	if !ok {
		return nil, errors.New("pcrypto: cannot open sealed box")
	}
	return pt, nil
}
