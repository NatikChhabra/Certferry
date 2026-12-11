package javaconn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"

	"github.com/natikchhabra/boottop/internal/deploy"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// entry is one private-key entry of a PKCS12 keystore.
type entry struct {
	Alias string
	Leaf  *x509.Certificate
}

// readEntries lists the private-key entries of a PKCS12 keystore. Trusted
// certificate entries and chain certificates are not entries here.
func readEntries(data []byte, pass string) ([]entry, error) {
	blocks, err := pkcs12.ToPEM(data, pass) //nolint:staticcheck // the only API that keeps the alias and the key id per bag
	if err != nil {
		return nil, fmt.Errorf("read keystore: %w", err)
	}
	type keyInfo struct {
		alias, id string
		pub       any
	}
	var keys []keyInfo
	var certs []*x509.Certificate
	ids := map[*x509.Certificate]string{}
	for _, b := range blocks {
		switch b.Type {
		case "CERTIFICATE":
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return nil, fmt.Errorf("read keystore: %w", err)
			}
			certs = append(certs, c)
			ids[c] = b.Headers["localKeyId"]
		case "PRIVATE KEY":
			k := keyInfo{alias: b.Headers["friendlyName"], id: b.Headers["localKeyId"]}
			if pk, err := x509.ParsePKCS1PrivateKey(b.Bytes); err == nil {
				k.pub = &pk.PublicKey
			} else if ek, err := x509.ParseECPrivateKey(b.Bytes); err == nil {
				k.pub = &ek.PublicKey
			} else if p8, err := x509.ParsePKCS8PrivateKey(b.Bytes); err == nil {
				if s, ok := p8.(crypto.Signer); ok {
					k.pub = s.Public()
				}
			}
			keys = append(keys, k)
		}
	}
	var out []entry
	for _, k := range keys {
		var leaf *x509.Certificate
		for _, c := range certs {
			if k.id != "" && ids[c] == k.id {
				leaf = c
				break
			}
		}
		if leaf == nil { // no key id on the bags: match by public key
			for _, c := range certs {
				if samePub(c.PublicKey, k.pub) {
					leaf = c
					break
				}
			}
		}
		if leaf == nil {
			return nil, errors.New("keystore has a private key without a matching certificate")
		}
		alias := k.alias
		if alias == "" {
			alias = k.id // Java names such an entry by its key id
		}
		out = append(out, entry{Alias: strings.ToLower(alias), Leaf: leaf})
	}
	return out, nil
}

func samePub(a, b any) bool {
	switch k := a.(type) {
	case *rsa.PublicKey:
		o, ok := b.(*rsa.PublicKey)
		return ok && k.Equal(o)
	case *ecdsa.PublicKey:
		o, ok := b.(*ecdsa.PublicKey)
		return ok && k.Equal(o)
	}
	return false
}

// pick chooses the entry to work on: the named alias, or the only one.
func pick(es []entry, alias string) (entry, error) {
	if alias != "" {
		for _, e := range es {
			if e.Alias == strings.ToLower(alias) {
				return e, nil
			}
		}
		have := make([]string, 0, len(es))
		for _, e := range es {
			have = append(have, e.Alias)
		}
		return entry{}, fmt.Errorf("keystore has no key entry %q (it has: %s)", alias, strings.Join(have, ", "))
	}
	switch len(es) {
	case 0:
		return entry{}, errors.New("keystore has no private-key entry")
	case 1:
		return es[0], nil
	}
	return entry{}, fmt.Errorf("keystore has %d key entries; name one with -alias", len(es))
}

func thumb(e entry) string { return deploy.Thumbprint(e.Leaf) }
