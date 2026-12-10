package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Target is one service that serves a certificate. Connectors implement it.
type Target interface {
	// Describe names the target for reports, e.g. "IIS site X, *:443".
	Describe() string
	// Current returns the thumbprint the service is bound to now ("" if none).
	Current(ctx context.Context) (string, error)
	// Install puts the material where the service can use it. It must not
	// remove anything, so the old certificate stays available for rollback.
	Install(ctx context.Context, m *Material) error
	// Bind points the service at the certificate with this thumbprint.
	Bind(ctx context.Context, thumbprint string) error
	// Probe says where to check the live service.
	Probe() Probe
}

// Options tune verification.
type Options struct {
	Dial     Dialer
	Attempts int           // probe attempts after a bind, default 10
	Wait     time.Duration // between attempts, default 2 s
}

// Step is one line of the deploy report.
type Step struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Note string `json:"note,omitempty"`
}

// Report says what happened. Deployed is true only when the live service
// was seen serving the new certificate.
type Report struct {
	Target     string `json:"target"`
	Previous   string `json:"previous_thumbprint,omitempty"`
	New        string `json:"new_thumbprint"`
	Deployed   bool   `json:"deployed"`
	RolledBack bool   `json:"rolled_back"`
	Changed    bool   `json:"changed"` // a bind was attempted, so the service may differ from before
	Steps      []Step `json:"steps"`
	Error      string `json:"error,omitempty"`
}

func (r *Report) step(name string, err error, note string) bool {
	s := Step{Name: name, OK: err == nil, Note: note}
	if err != nil {
		s.Note = strings.TrimSpace(note + " " + err.Error())
	}
	r.Steps = append(r.Steps, s)
	return err == nil
}

// Deploy installs and binds m on t, proves the live service serves it, and
// rolls back to the previous binding if anything after the bind fails.
func Deploy(ctx context.Context, t Target, m *Material, o Options) Report {
	if o.Attempts <= 0 {
		o.Attempts = 10
	}
	if o.Wait <= 0 {
		o.Wait = 2 * time.Second
	}
	r := Report{Target: t.Describe(), New: m.Thumbprint()}
	fail := func(err error) Report { r.Error = err.Error(); return r }

	prev, err := t.Current(ctx)
	if !r.step("read current binding", err, "") {
		return fail(err)
	}
	r.Previous = strings.ToUpper(prev)
	if strings.EqualFold(prev, r.New) {
		err = verify(ctx, t.Probe(), r.New, o)
		r.step("already bound; verify live service", err, "")
		if err != nil {
			return fail(err)
		}
		r.Deployed = true
		return r
	}
	if err := t.Install(ctx, m); !r.step("install certificate and key", err, "") {
		return fail(err)
	}
	r.Changed = true
	bindErr := t.Bind(ctx, r.New)
	var verr error
	if r.step("bind service to new certificate", bindErr, "") {
		verr = verify(ctx, t.Probe(), r.New, o)
		if r.step("verify live service serves it", verr, "") {
			r.Deployed = true
			return r
		}
	}
	cause := bindErr
	if cause == nil {
		cause = verr
	}

	// Roll back on a context of its own: a Ctrl-C or timeout that ended the
	// verify must not also stop the rollback.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	ctx = rctx

	// With no previous binding there is nothing to restore.
	if prev == "" {
		r.step("roll back", errors.New("no previous certificate to restore"), "")
		return fail(cause)
	}
	if err := t.Bind(ctx, prev); !r.step("roll back to previous certificate", err, "") {
		return fail(fmt.Errorf("%v; ROLLBACK FAILED: %v", cause, err))
	}
	if err := verify(ctx, t.Probe(), prev, o); !r.step("verify previous certificate is served again", err, "") {
		return fail(fmt.Errorf("%v; rollback bound but not verified: %v", cause, err))
	}
	r.RolledBack = true
	return fail(cause)
}

func verify(ctx context.Context, p Probe, thumb string, o Options) error {
	var last error
	for i := 0; i < o.Attempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(o.Wait):
			}
		}
		c, err := Served(ctx, p, o.Dial)
		switch {
		case err != nil:
			last = err
		case sameCert(c, thumb):
			return nil
		default:
			last = fmt.Errorf("%s serves %s, want %s", p.Addr, Thumbprint(c), strings.ToUpper(thumb))
		}
	}
	return last
}
