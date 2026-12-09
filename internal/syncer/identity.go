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

type savedIdentity struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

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
		return parseIdentity(s)
	}
	self, err := st.Self()
	if err != nil {
		return Identity{}, err
	}
	s, err := newIdentity(self.ID)
	if err != nil {
		return Identity{}, err
	}
	b, _ := json.Marshal(s)
	if err := st.SetKV(kvIdentity, string(b)); err != nil {
		return Identity{}, err
	}
	return parseIdentity(s)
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
