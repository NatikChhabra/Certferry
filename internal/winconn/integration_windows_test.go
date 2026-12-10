//go:build windows && integration

// Real IIS and RDP tests. CI prepares the machine (see .github/workflows/ci.yml):
// IIS site "cf-test" with an https binding on 8443 and "cf-test2" on 8444,
// both on a self-signed cert, and RDP listening on 3389.
package winconn

import (
	"context"
	"testing"
	"time"

	"github.com/natikchhabra/certferry/internal/deploy"
)

var it = deploy.Options{Attempts: 15, Wait: 2 * time.Second}

// probeElsewhere keeps a real target but checks another address, to force
// the verify step to fail so rollback runs for real.
type probeElsewhere struct {
	deploy.Target
	p deploy.Probe
}

func (t probeElsewhere) Probe() deploy.Probe { return t.p }

func TestIntegrationIIS(t *testing.T) {
	ctx := context.Background()
	site1 := IIS{PS: Local{}, Site: "cf-test", Port: 8443}
	site2 := IIS{PS: Local{}, Site: "cf-test2", Port: 8444}
	n1, n2 := testMaterial(t, "cf1.example"), testMaterial(t, "cf2.example")

	start, err := site1.Current(ctx)
	if err != nil || start == "" {
		t.Fatalf("site1 should start with a cert: %q %v", start, err)
	}
	r := deploy.Deploy(ctx, site1, n1, it)
	t.Logf("%+v", r)
	if !r.Deployed || r.Previous != start {
		t.Fatalf("deploy to IIS failed: %s", r.Error)
	}
	if r = deploy.Deploy(ctx, site2, n1, it); !r.Deployed {
		t.Fatalf("deploy to site2 failed: %s", r.Error)
	}
	// Same cert again: nothing to do but verify.
	if r = deploy.Deploy(ctx, site1, n1, it); !r.Deployed || len(r.Steps) != 2 {
		t.Fatalf("redeploy should only verify: %+v", r)
	}

	// n2 is bound to site1, but we check site2 (still n1): verify fails,
	// rollback rebinds n1 on site1 and sees n1 served.
	forced := probeElsewhere{site1, site2.Probe()}
	r = deploy.Deploy(ctx, forced, n2, deploy.Options{Attempts: 2, Wait: time.Second})
	t.Logf("%+v", r)
	if r.Deployed || !r.RolledBack {
		t.Fatalf("want a real rollback: %+v", r)
	}
	if cur, _ := site1.Current(ctx); cur != n1.Thumbprint() {
		t.Fatalf("site1 should be back on n1, has %s", cur)
	}
	c, err := deploy.Served(ctx, site1.Probe(), nil)
	if err != nil || deploy.Thumbprint(c) != n1.Thumbprint() {
		t.Fatalf("site1 should serve n1 after rollback: %v", err)
	}
}

func TestIntegrationRDS(t *testing.T) {
	ctx := context.Background()
	rds := RDS{PS: Local{}}
	start, err := rds.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c0, err := deploy.Served(ctx, rds.Probe(), nil)
	if err != nil {
		t.Fatalf("RDP must answer with TLS before the test: %v", err)
	}
	t.Logf("RDP starts on %s, serving %s", start, deploy.Thumbprint(c0))

	r1 := testMaterial(t, "rds1.example")
	r := deploy.Deploy(ctx, rds, r1, it)
	t.Logf("%+v", r)
	if !r.Deployed {
		t.Fatalf("deploy to RDP failed: %s", r.Error)
	}

	// Force a failed verify (probe IIS, which never serves r2): rollback must
	// rebind r1 on the listener.
	r2 := testMaterial(t, "rds2.example")
	forced := probeElsewhere{rds, deploy.Probe{Addr: "127.0.0.1:8443"}}
	r = deploy.Deploy(ctx, forced, r2, deploy.Options{Attempts: 2, Wait: time.Second})
	t.Logf("%+v", r)
	if r.Deployed {
		t.Fatal("should not count as deployed")
	}
	if cur, _ := rds.Current(ctx); cur != r1.Thumbprint() {
		t.Fatalf("listener should be back on r1, has %s", cur)
	}
	c, err := deploy.Served(ctx, rds.Probe(), nil)
	if err != nil || deploy.Thumbprint(c) != r1.Thumbprint() {
		t.Fatalf("RDP should serve r1 after rollback: %v", err)
	}
}
