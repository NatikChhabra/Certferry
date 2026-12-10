// Package deploy puts a certificate on a target, checks the live service
// serves it, and puts the old one back when it does not.
package deploy

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" // #nosec G505 -- Windows thumbprints are SHA-1 by definition //nolint:gosec
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// Material is a leaf certificate, its chain and its private key. It lives in
// memory only; nothing here writes it to disk or logs it.
type Material struct {
	Chain []*x509.Certificate // leaf first
	Key   crypto.Signer
}

// Leaf returns the end-entity certificate.
func (m *Material) Leaf() *x509.Certificate { return m.Chain[0] }

// Thumbprint is the Windows-style SHA-1 of the leaf, upper case hex.
func (m *Material) Thumbprint() string { return Thumbprint(m.Leaf()) }

// Thumbprint returns the upper case SHA-1 hex of a certificate.
func Thumbprint(c *x509.Certificate) string {
	s := sha1.Sum(c.Raw) // #nosec G401 -- thumbprint, not a security use //nolint:gosec
	return strings.ToUpper(hex.EncodeToString(s[:]))
}

// Fingerprint returns the SHA-256 hex of a certificate, for logs.
func Fingerprint(c *x509.Certificate) string {
	s := sha256.Sum256(c.Raw)
	return hex.EncodeToString(s[:])
}

// LoadPEM reads a certificate chain file and a key file as written by
// certbot, acme.sh, lego and most other ACME clients.
func LoadPEM(certPath, keyPath string) (*Material, error) {
	cb, err := os.ReadFile(certPath) // #nosec G304 -- the operator names their own cert file
	if err != nil {
		return nil, err
	}
	kb, err := os.ReadFile(keyPath) // #nosec G304 -- the operator names their own key file
	if err != nil {
		return nil, err
	}
	return ParsePEM(cb, kb)
}

// ParsePEM builds Material from PEM bytes and checks the key matches.
func ParsePEM(certPEM, keyPEM []byte) (*Material, error) {
	var chain []*x509.Certificate
	for rest := certPEM; ; {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("certificate: %w", err)
		}
		chain = append(chain, c)
	}
	if len(chain) == 0 {
		return nil, errors.New("no certificate in the cert file")
	}
	key, err := parseKey(keyPEM)
	if err != nil {
		return nil, err
	}
	if !samePublic(chain[0].PublicKey, key.Public()) {
		return nil, errors.New("the key does not belong to the first certificate in the cert file")
	}
	return &Material{Chain: chain, Key: key}, nil
}

func parseKey(keyPEM []byte) (crypto.Signer, error) {
	for rest := keyPEM; ; {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			return nil, errors.New("no private key in the key file")
		}
		var k any
		var err error
		switch b.Type {
		case "PRIVATE KEY":
			k, err = x509.ParsePKCS8PrivateKey(b.Bytes)
		case "RSA PRIVATE KEY":
			k, err = x509.ParsePKCS1PrivateKey(b.Bytes)
		case "EC PRIVATE KEY":
			k, err = x509.ParseECPrivateKey(b.Bytes)
		default:
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("private key: %w", err)
		}
		s, ok := k.(crypto.Signer)
		if !ok {
			return nil, errors.New("unsupported private key type")
		}
		return s, nil
	}
}

func samePublic(a, b crypto.PublicKey) bool {
	type eq interface{ Equal(crypto.PublicKey) bool }
	switch k := a.(type) {
	case *rsa.PublicKey, *ecdsa.PublicKey, ed25519.PublicKey:
		return k.(eq).Equal(b)
	}
	return false
}

// PFX packs the material for Windows with a one-time password. The result
// is meant to go straight into the machine key store through a pipe.
func (m *Material) PFX() (pfx []byte, password string, err error) {
	pw := make([]byte, 24)
	if _, err = rand.Read(pw); err != nil {
		return nil, "", err
	}
	password = hex.EncodeToString(pw)
	// Legacy encryption imports on every Windows Server still in support;
	// the file never touches disk, so the weaker cipher is not exposed.
	pfx, err = pkcs12.Legacy.Encode(m.Key, m.Leaf(), m.Chain[1:], password)
	return pfx, password, err
}
