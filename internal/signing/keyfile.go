package signing

// The v2 key file (SIGNING.md, "The key file"): a signing key's seed, encrypted under one or more slots.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/hkdf"
	"golang.org/x/text/unicode/norm"

	"github.com/verdantran/meshcore-tui/internal/privfile"
)

type Keyfile struct {
	V       int    `json:"v"`
	Pub     string `json:"pub"`
	Created int64  `json:"created"`
	Slots   []Slot `json:"slots"`
}

type Slot struct {
	Type    string `json:"type"` // passkey, passphrase or recovery
	CredID  string `json:"cred_id,omitempty"`
	RPID    string `json:"rp_id,omitempty"`
	PRFSalt string `json:"prf_salt,omitempty"`
	KDF     *KDF   `json:"kdf,omitempty"`
	KDFSalt string `json:"kdf_salt,omitempty"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	CT      string `json:"ct"`
}

type KDF struct {
	Alg string `json:"alg"`
	M   uint32 `json:"m"` // KiB
	T   uint32 `json:"t"`
	P   uint8  `json:"p"`
}

// The limits SIGNING.md sets, so a hostile key file can't crash the unlock (t = 0 panics in argon2) or ask
// for gigabytes.
const (
	kdfMinM, kdfMaxM = 8 * 1024, 256 * 1024
	kdfMaxT          = 10
	kdfMaxP          = 4
)

func (k *KDF) inRange() bool {
	return k.M >= kdfMinM && k.M <= kdfMaxM && k.T >= 1 && k.T <= kdfMaxT && k.P >= 1 && k.P <= kdfMaxP
}

// ErrWrongSecret is a passphrase or recovery code that doesn't open the key file.
var ErrWrongSecret = errors.New("wrong passphrase or recovery code")

func LoadKeyfile(path string) (Keyfile, error) {
	data, err := privfile.Read(path)
	if err != nil {
		return Keyfile{}, err
	}
	if len(data) > 1<<16 {
		return Keyfile{}, errors.New("signing key file: file is too large")
	}
	return ReadKeyfile(bytes.NewReader(data))
}

func ReadKeyfile(r io.Reader) (Keyfile, error) {
	var k Keyfile
	if err := json.NewDecoder(r).Decode(&k); err != nil {
		return k, fmt.Errorf("signing key file: %w", err)
	}
	if k.V != 2 {
		return k, fmt.Errorf("signing key file: version %d, want 2", k.V)
	}
	if pub, err := hex.DecodeString(k.Pub); err != nil || len(pub) != 32 {
		return k, errors.New("signing key file: pub isn't a 32-byte hex key")
	}
	if len(k.Slots) == 0 {
		return k, errors.New("signing key file: no slots")
	}
	return k, nil
}

func (k Keyfile) PublicKey() [32]byte {
	var p [32]byte
	b, _ := hex.DecodeString(k.Pub)
	copy(p[:], b)
	return p
}

func (k Keyfile) Has(typ string) bool {
	for _, s := range k.Slots {
		if s.Type == typ {
			return true
		}
	}
	return false
}

// UnlockPassphrase opens the passphrase slot. Wipe the key once used.
func (k Keyfile) UnlockPassphrase(passphrase string) (ed25519.PrivateKey, error) {
	for _, s := range k.Slots {
		if s.Type != "passphrase" || s.KDF == nil || s.KDF.Alg != "argon2id" {
			continue
		}
		salt, err := unb64(s.KDFSalt)
		if err != nil {
			return nil, err
		}
		if !s.KDF.inRange() {
			return nil, errors.New("signing key file: passphrase settings out of range")
		}
		ikm := argon2.IDKey([]byte(norm.NFKC.String(passphrase)), salt, s.KDF.T, s.KDF.M, s.KDF.P, 32)
		defer Wipe(ikm)
		return k.open(s, ikm)
	}
	return nil, errors.New("this key file has no passphrase: add one in the app that made it")
}

func (k Keyfile) UnlockRecovery(code string) (ed25519.PrivateKey, error) {
	ikm, err := RecoveryBytes(code)
	if err != nil {
		return nil, err
	}
	defer Wipe(ikm)
	for _, s := range k.Slots {
		if s.Type == "recovery" {
			return k.open(s, ikm)
		}
	}
	return nil, errors.New("this key file has no recovery slot")
}

// UnlockPRF opens a passkey slot with its authenticator's 32-byte WebAuthn PRF (or CTAP2 hmac-secret) output.
func (k Keyfile) UnlockPRF(s Slot, prf []byte) (ed25519.PrivateKey, error) {
	if s.Type != "passkey" || len(prf) != 32 {
		return nil, errors.New("not a passkey slot, or not a 32-byte secret")
	}
	return k.open(s, prf)
}

// HMACSecretSalt is the CTAP2 hmac-secret salt that gives a passkey slot's WebAuthn PRF output without a browser.
func HMACSecretSalt(s Slot) ([32]byte, error) {
	salt, err := unb64(s.PRFSalt)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(append([]byte("WebAuthn PRF\x00"), salt...)), nil
}

func (k Keyfile) open(s Slot, ikm []byte) (ed25519.PrivateKey, error) {
	salt, err1 := unb64(s.Salt)
	nonce, err2 := unb64(s.Nonce)
	ct, err3 := unb64(s.CT)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, fmt.Errorf("signing key file: %w", err)
	}
	kek := make([]byte, 32)
	defer Wipe(kek)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("mc-companion-slot-v2/"+s.Type)), kek); err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(kek)
	gcm, _ := cipher.NewGCM(block)
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("signing key file: bad nonce")
	}
	pub := k.PublicKey()
	seed, err := gcm.Open(nil, nonce, ct, append([]byte("mc-keyfile-v2"), pub[:]...))
	defer Wipe(seed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, ErrWrongSecret
	}
	priv := ed25519.NewKeyFromSeed(seed)
	if !bytes32Equal(priv.Public().(ed25519.PublicKey), pub) {
		Wipe(priv)
		return nil, errors.New("signing key file: the key inside doesn't match its public key")
	}
	return priv, nil
}

func Wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// RecoveryBytes reads a recovery code: 32 bytes in base32 (ABCDEFGHJKLMNPQRSTUVWXYZ23456789).
func RecoveryBytes(code string) ([]byte, error) {
	const alpha = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var bits strings.Builder
	for _, c := range strings.ToUpper(code) {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			continue
		}
		i := strings.IndexRune(alpha, c)
		if i < 0 {
			return nil, errors.New("that isn't a recovery code")
		}
		fmt.Fprintf(&bits, "%05b", i)
	}
	s := bits.String()
	if len(s) < 256 {
		return nil, errors.New("that recovery code is too short")
	}
	out := make([]byte, 32)
	for i := range out {
		var v byte
		for _, c := range s[i*8 : i*8+8] {
			v = v<<1 | byte(c-'0')
		}
		out[i] = v
	}
	return out, nil
}

func unb64(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

func bytes32Equal(a []byte, b [32]byte) bool { return len(a) == 32 && string(a) == string(b[:]) }
