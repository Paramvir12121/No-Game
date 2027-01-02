package syncer

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"time"

	"nogame/internal/store"
)

// kvIdentity holds this install's certificate and key (PEM), made once.
const kvIdentity = "sync.identity"

// Identity is this install's TLS certificate: what the other device pins
// when they pair, and presents every time after.
type Identity struct {
	Cert        tls.Certificate
	Fingerprint string // SHA-256 of the certificate, in hex
}

// savedIdentity is how it is kept. On Windows the key is sealed for the
// user's account (Sealed, in hex, and Key empty), so that a copy of the
// database doesn't carry it.
type savedIdentity struct {
	Cert   string `json:"cert"`
	Key    string `json:"key"`
	Sealed string `json:"sealed,omitempty"`
}

// Each app's word that it can read the key sealed. Voxel Study uses the
// same row: it is only sealed once both have said so, or the one that
// can't read it would be cut off from the phone.
const (
	kvSealedNoGame = "sync.sealed.nogame"
	kvSealedVoxel  = "sync.sealed.voxel"
)

// seal hides what only this user may read, and unseal gives it back; nil
// where the system has nothing for it (seal_windows.go).
var seal, unseal func([]byte) ([]byte, error)

// ErrSealedElsewhere: the key was sealed on another computer, or for
// another user (a database copied from there), and can't be opened here.
var ErrSealedElsewhere = errors.New("this computer's key for the phone can't be opened, as if it were another computer's: pair the phone again")

// LoadIdentity reads this install's identity, making it the first time.
// The certificate is self-signed (nobody else vouches for it: pairing
// pins it) and lasts 100 years.
func LoadIdentity(st *store.Store) (Identity, error) {
	v, ok, err := st.GetKV(kvIdentity)
	if err != nil {
		return Identity{}, err
	}
	if ok {
		var s savedIdentity
		if err := json.Unmarshal([]byte(v), &s); err != nil {
			return Identity{}, fmt.Errorf("reading this device's identity: %w", err)
		}
		may := maySeal(st)
		if s.Sealed == "" {
			if may {
				keepIdentity(st, s) // (failed: the next time, then; it can be read as it is)
			}
			return parseIdentity(s)
		}
		if s.Key, err = openKey(s.Sealed); err != nil {
			return Identity{}, err
		}
		return parseIdentity(s)
	}
	return RenewIdentity(st)
}

// RenewIdentity makes this install's identity, in place of one that can't
// be opened (ErrSealedElsewhere): a phone paired with that has to be
// paired again.
func RenewIdentity(st *store.Store) (Identity, error) {
	self, err := st.Self()
	if err != nil {
		return Identity{}, err
	}
	s, err := newIdentity(self.ID)
	if err != nil {
		return Identity{}, err
	}
	if err := keepIdentity(st, s); err != nil {
		return Identity{}, err
	}
	return parseIdentity(s)
}

// maySeal reports whether the key may be sealed here, having said that
// No-Game can read it so.
func maySeal(st *store.Store) bool {
	if seal == nil {
		return false
	}
	if _, ok, err := st.GetKV(kvSealedNoGame); err == nil && !ok {
		st.SetKV(kvSealedNoGame, "1") // (not said: it is said next time)
	}
	_, ok, err := st.GetKV(kvSealedVoxel)
	return ok && err == nil
}

// keepIdentity keeps it, its key sealed where it may be. One that can't be
// sealed is kept as it is: the phone matters more.
func keepIdentity(st *store.Store, s savedIdentity) error {
	if maySeal(st) {
		if b, err := seal([]byte(s.Key)); err == nil {
			s.Key, s.Sealed = "", hex.EncodeToString(b)
		}
	}
	b, _ := json.Marshal(s)
	return st.SetSecret(kvIdentity, string(b))
}

func openKey(sealed string) (string, error) {
	b, err := hex.DecodeString(sealed)
	if err != nil || unseal == nil {
		return "", ErrSealedElsewhere
	}
	key, err := unseal(b)
	if err != nil {
		return "", fmt.Errorf("%w (%v)", ErrSealedElsewhere, err)
	}
	return string(key), nil
}

func newIdentity(deviceID string) (savedIdentity, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return savedIdentity{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return savedIdentity{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "No-Game " + deviceID},
		NotBefore:    now.Add(-24 * time.Hour),
		NotAfter:     now.AddDate(100, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return savedIdentity{}, err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return savedIdentity{}, err
	}
	return savedIdentity{
		Cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		Key:  string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})),
	}, nil
}

func parseIdentity(s savedIdentity) (Identity, error) {
	c, err := tls.X509KeyPair([]byte(s.Cert), []byte(s.Key))
	if err != nil {
		return Identity{}, fmt.Errorf("this device's identity: %w", err)
	}
	if len(c.Certificate) == 0 {
		return Identity{}, errors.New("this device's identity has no certificate")
	}
	return Identity{Cert: c, Fingerprint: Fingerprint(c.Certificate[0])}, nil
}

// Fingerprint is a certificate's SHA-256, in hex.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
