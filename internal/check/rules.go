// Package check holds the free deadline checker: given a certificate chain it
// reports what breaks or gets harder at the dated industry changes.
package check

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// Dated changes. Sources are listed in docs/DEADLINES.md.
var (
	// Chrome stops trusting chains with an ECDSA P-256 CA key (Google, 3 Dec 2026).
	ChromeP256Distrust = time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC)
	// CA/B Forum SC-081: max public TLS lifetime 100 days from this date.
	Lifetime100 = time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC)
	// CA/B Forum SC-081: max public TLS lifetime 47 days from this date.
	Lifetime47 = time.Date(2029, 3, 15, 0, 0, 0, 0, time.UTC)
)

type Severity int

const (
	Info Severity = iota
	Action
	Breaks
)

func (s Severity) String() string {
	switch s {
	case Breaks:
		return "BREAKS"
	case Action:
		return "ACTION"
	default:
		return "INFO"
	}
}

func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Finding is one dated problem with a certificate.
type Finding struct {
	Code     string    `json:"code"`
	Severity Severity  `json:"severity"`
	Date     time.Time `json:"date,omitempty"`
	Message  string    `json:"message"`
}

// Input is everything Analyze needs. Served is the chain as the server sent it
// (leaf first). Chains are the paths to an OS trust store root (built without
// the name and time checks, so a broken cert still shows its real root); empty
// when no public root was found. Trusted is the full verification result.
type Input struct {
	Served  []*x509.Certificate
	Chains  [][]*x509.Certificate
	Trusted bool
	Now     time.Time
}

// ACME issuers we know of: a leaf from one of these is very likely already
// renewed by a client, so the shorter lifetimes are mostly a config check.
var acmeIssuers = []string{
	// Kept to CAs whose certs are almost always ACME-issued. Sectigo, DigiCert
	// and others sell ACME too, but mostly hand-bought certs, so they stay out.
	"let's encrypt", "zerossl", "google trust services", "buypass",
}

// KeyType returns a short label like "ECDSA P-256" or "RSA 2048".
func KeyType(c *x509.Certificate) string {
	switch k := c.PublicKey.(type) {
	case *ecdsa.PublicKey:
		return "ECDSA " + k.Curve.Params().Name
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA %d", k.N.BitLen())
	case ed25519.PublicKey:
		return "Ed25519"
	default:
		return c.PublicKeyAlgorithm.String()
	}
}

func isP256(c *x509.Certificate) bool {
	k, ok := c.PublicKey.(*ecdsa.PublicKey)
	return ok && k.Curve == elliptic.P256()
}

// LifetimeDays is the full validity period of the certificate in days.
func LifetimeDays(c *x509.Certificate) int {
	return int(math.Round(c.NotAfter.Sub(c.NotBefore).Hours() / 24))
}

// DaysLeft is whole days until expiry (negative when expired).
func DaysLeft(c *x509.Certificate, now time.Time) int {
	return int(math.Floor(c.NotAfter.Sub(now).Hours() / 24))
}

func looksACME(c *x509.Certificate) bool {
	iss := strings.ToLower(strings.Join(c.Issuer.Organization, " ") + " " + c.Issuer.CommonName)
	for _, a := range acmeIssuers {
		if strings.Contains(iss, a) {
			return true
		}
	}
	return false
}

func name(c *x509.Certificate) string {
	if c.Subject.CommonName != "" {
		return c.Subject.CommonName
	}
	return c.Subject.String()
}

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

// Analyze returns every finding for one chain, most severe first.
func Analyze(in Input) []Finding {
	if len(in.Served) == 0 {
		return nil
	}
	leaf := in.Served[0]
	now := in.Now
	var out []Finding

	// 1. Expiry today.
	left := DaysLeft(leaf, now)
	switch {
	case now.After(leaf.NotAfter):
		out = append(out, Finding{"EXPIRED", Breaks, leaf.NotAfter,
			fmt.Sprintf("expired on %s", day(leaf.NotAfter))})
	case left <= 30:
		out = append(out, Finding{"EXPIRES_SOON", Action, leaf.NotAfter,
			fmt.Sprintf("expires in %d days (%s)", left, day(leaf.NotAfter))})
	}

	// 2. Chrome P-256 CA distrust: any CA key in the path to the root.
	out = append(out, p256Findings(in, leaf)...)

	// 3. Shorter lifetimes. Renewal load is what hurts hosts renewed by hand.
	life := LifetimeDays(leaf)
	span := leaf.NotAfter.Sub(leaf.NotBefore)
	public := len(in.Chains) > 0
	acme := looksACME(leaf)
	perYear := func(days int) int { return int(math.Ceil(365.0 / float64(days))) }
	if now.Before(Lifetime100) && span > 100*24*time.Hour {
		sev := Action
		if !public {
			sev = Info
		}
		out = append(out, Finding{"LIFETIME_100", sev, Lifetime100,
			fmt.Sprintf("issued for %d days; any public cert issued from %s lasts at most 100 days, so renewals go from %d to at least %d a year", life, day(Lifetime100), perYear(life), perYear(100))})
	}
	if now.Before(Lifetime47) && span > 47*24*time.Hour {
		sev := Info
		msg := fmt.Sprintf("issued for %d days; from %s public certs last at most 47 days (at least %d renewals a year) and domain validation can be reused for only 10 days", life, day(Lifetime47), perYear(47))
		// A cert of 100 days or less is already renewed often, so it is
		// almost surely automated whoever the CA is.
		if !acme && public && span > 100*24*time.Hour {
			sev = Action
			msg += ". The issuer does not look like an ACME CA, so this host is probably renewed by hand and needs automation"
		}
		out = append(out, Finding{"LIFETIME_47", sev, Lifetime47, msg})
	}

	// 4. Leaf key notes.
	if isP256(leaf) {
		out = append(out, Finding{"LEAF_P256", Info, time.Time{},
			"leaf key is ECDSA P-256: fine for now (Chrome's rule covers CA keys only), but Google advises moving server keys off P-256"})
	}
	if k, ok := leaf.PublicKey.(*rsa.PublicKey); ok && k.N.BitLen() < 2048 {
		out = append(out, Finding{"WEAK_KEY", Breaks, time.Time{},
			fmt.Sprintf("RSA %d leaf key is below the 2048-bit minimum", k.N.BitLen())})
	}

	// Most severe first, then earliest date.
	sortFindings(out)
	return out
}

func sortFindings(f []Finding) {
	for i := 1; i < len(f); i++ {
		for j := i; j > 0 && less(f[j], f[j-1]); j-- {
			f[j], f[j-1] = f[j-1], f[j]
		}
	}
}

func less(a, b Finding) bool {
	if a.Severity != b.Severity {
		return a.Severity > b.Severity
	}
	if a.Date.IsZero() != b.Date.IsZero() {
		return !a.Date.IsZero()
	}
	return a.Date.Before(b.Date)
}

// MarshalJSON writes the date as YYYY-MM-DD and leaves it out when unset.
func (f Finding) MarshalJSON() ([]byte, error) {
	type out struct {
		Code     string   `json:"code"`
		Severity Severity `json:"severity"`
		Date     string   `json:"date,omitempty"`
		Message  string   `json:"message"`
	}
	o := out{Code: f.Code, Severity: f.Severity, Message: f.Message}
	if !f.Date.IsZero() {
		o.Date = day(f.Date)
	}
	return json.Marshal(o)
}

func p256Names(certs []*x509.Certificate) []string {
	var out []string
	for _, c := range certs {
		if isP256(c) {
			out = append(out, name(c))
		}
	}
	return out
}

func p256Findings(in Input, leaf *x509.Certificate) []Finding {
	d := day(ChromeP256Distrust)
	if len(in.Chains) == 0 {
		// No public root found: only the served certs can be checked.
		if n := p256Names(in.Served[1:]); len(n) > 0 {
			return []Finding{{"P256_CA", Action, ChromeP256Distrust,
				fmt.Sprintf("chain has a P-256 CA key (%s). Chrome distrusts these from %s for publicly trusted chains; this one did not reach a public root, so check whether it is a private CA", strings.Join(n, ", "), d)}}
		}
		return nil
	}
	var bad []string
	clean := false
	for _, ch := range in.Chains {
		n := p256Names(ch[1:])
		if len(n) == 0 {
			clean = true
		} else if bad == nil {
			bad = n
		}
	}
	if clean {
		used := map[string]bool{}
		for _, ch := range in.Chains {
			for _, c := range ch {
				used[string(c.Raw)] = true
			}
		}
		var unused []string
		for _, c := range in.Served[1:] {
			if isP256(c) && !used[string(c.Raw)] {
				unused = append(unused, name(c))
			}
		}
		switch {
		case bad != nil:
			return []Finding{{"P256_CA", Action, ChromeP256Distrust,
				fmt.Sprintf("one path to a root goes through a P-256 CA (%s) and another does not. Chrome should pick the clean path after %s, but serve only the clean chain to be safe", strings.Join(bad, ", "), d)}}
		case len(unused) > 0:
			return []Finding{{"P256_CA", Info, ChromeP256Distrust,
				fmt.Sprintf("server also sends a P-256 CA cert it does not need (%s); remove it from the served chain", strings.Join(unused, ", "))}}
		}
		return nil
	}
	who := strings.Join(bad, ", ")
	switch {
	case !in.Now.Before(ChromeP256Distrust):
		return []Finding{{"P256_CA", Breaks, ChromeP256Distrust,
			fmt.Sprintf("chain has a P-256 CA key (%s); Chrome distrusts it since %s", who, d)}}
	case leaf.NotAfter.After(ChromeP256Distrust):
		return []Finding{{"P256_CA", Breaks, ChromeP256Distrust,
			fmt.Sprintf("chain has a P-256 CA key (%s); Chrome shows a full-page warning from %s, before this cert expires on %s. Reissue from a CA without a P-256 key", who, d, day(leaf.NotAfter))}}
	default:
		return []Finding{{"P256_CA", Action, ChromeP256Distrust,
			fmt.Sprintf("chain has a P-256 CA key (%s); this cert expires first, but a renewal from the same CA breaks in Chrome from %s. Make sure the next one comes from a CA without a P-256 key", who, d)}}
	}
}
