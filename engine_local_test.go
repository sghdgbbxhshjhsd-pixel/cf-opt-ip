package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Local TLS server standing in for a Cloudflare edge IP: trace, download,
// and a WS-like 400 on /. Verifies the probe/trace/speed/SNI code paths
// without touching the real network.
func localEdgeServer(t *testing.T) (string, int) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cdn-cgi/trace":
			_, _ = w.Write([]byte("fl=1\ncolo=TEST\nloc=US\n"))
		case r.URL.Path == "/__down":
			n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
			if n <= 0 {
				n = 1024
			}
			_, _ = w.Write([]byte(strings.Repeat("x", n)))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return u.Hostname(), port
}

func TestTraceViaIPCfgLocal(t *testing.T) {
	ip, port := localEdgeServer(t)
	colo, loc, tlsMs, err := traceViaIPCfg(ip, port, 5*time.Second)
	if err != nil {
		t.Fatalf("trace failed: %v", err)
	}
	if colo != "TEST" || loc != "US" {
		t.Fatalf("colo/loc = %q/%q, want TEST/US", colo, loc)
	}
	if tlsMs <= 0 {
		t.Fatalf("tlsMs = %v, want > 0", tlsMs)
	}
}

func TestProbeIPCfgLocal(t *testing.T) {
	ip, port := localEdgeServer(t)
	cfg := guiDefaults()
	cfg.Port = port
	cfg.TimeoutMs = 2000
	cfg.ProbesPerIP = 3
	r, ok := probeIPCfg(context.Background(), ip, cfg)
	if !ok {
		t.Fatal("probe should succeed against local edge")
	}
	if r.Colo != "TEST" || r.LossPercent != 0 || r.LatencyMs <= 0 || r.TLSMs <= 0 {
		t.Fatalf("unexpected result: %+v", r)
	}
	if r.MinLatencyMs > r.LatencyMs {
		t.Fatalf("min %v > avg %v", r.MinLatencyMs, r.LatencyMs)
	}
}

func TestSpeedAndSNILocal(t *testing.T) {
	ip, port := localEdgeServer(t)
	speed, n, err := speedViaIPCfg(context.Background(), ip, port, 100000, 10*time.Second)
	if err != nil {
		t.Fatalf("speed failed: %v", err)
	}
	if n != 100000 || speed <= 0 {
		t.Fatalf("speed=%v bytes=%d, want bytes=100000 speed>0", speed, n)
	}
	code := checkDomainViaIPCfg(ip, "example.com", "/", port, 5*time.Second)
	if code != 400 || !sniStatusPass(code) {
		t.Fatalf("SNI code = %d, want 400 pass", code)
	}
}

func TestCollectCustomTargets(t *testing.T) {
	ips, err := collectCustomTargets([]string{"104.21.87.236", "https://localhost/path", "104.21.87.236", "  "})
	if err != nil {
		t.Fatalf("collect failed: %v", err)
	}
	found := false
	for _, ip := range ips {
		if ip == "104.21.87.236" {
			found = true
		}
	}
	if !found {
		t.Fatalf("specified IP missing from %v", ips)
	}
	if got := cleanTarget("https://example.com:443/path?x=1"); got != "example.com" {
		t.Fatalf("cleanTarget = %q, want example.com", got)
	}
	if _, err := collectCustomTargets(nil); err == nil {
		t.Fatal("empty targets should error")
	}
}

func TestRunScanCustomLocal(t *testing.T) {
	ip, port := localEdgeServer(t)
	cfg := guiDefaults()
	cfg.Mode = "custom"
	cfg.CustomTargets = []string{ip}
	cfg.Port = port
	cfg.TimeoutMs = 2000
	cfg.ProbesPerIP = 3
	cfg.Domain = "example.com"
	cfg.SpeedDataMB = 1
	results, err := runScan(context.Background(), cfg, nil)
	if err != nil {
		t.Fatalf("custom scan failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	r := results[0]
	if r.Colo != "TEST" || r.SNIStatus != 400 || r.SpeedMBs <= 0 {
		t.Fatalf("unexpected custom result: %+v", r)
	}
}
