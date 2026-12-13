package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Config holds every scan option, shared by the CLI and the web GUI.
// It mirrors the iOS app's visual config panel.
type Config struct {
	Mode                 string   `json:"mode"` // "quick" | "full" | "custom"
	SamplesPerRange      int      `json:"samplesPerRange"`
	SamplePer24          int      `json:"samplePer24"`
	SampleMode           string   `json:"sampleMode"` // "random" | "fixed" (full mode)
	UseIPv4              bool     `json:"useIPv4"`
	UseIPv6              bool     `json:"useIPv6"`
	Port                 int      `json:"port"`
	TimeoutMs            int      `json:"timeoutMs"`
	ProbesPerIP          int      `json:"probesPerIP"`
	Concurrency          int      `json:"concurrency"`
	LossCapPercent       int      `json:"lossCapPercent"`
	LatencyCapMs         int      `json:"latencyCapMs"` // 0 = unlimited
	DomainValidation     bool     `json:"domainValidation"`
	Domain               string   `json:"domain"`
	ValidationPath       string   `json:"validationPath"`
	ValidationCandidates int      `json:"validationCandidates"`
	SpeedCandidates      int      `json:"speedCandidates"`
	SpeedDataMB          int      `json:"speedDataMB"`
	SpeedDurationSec     int      `json:"speedDurationSec"`
	SpeedConcurrency     int      `json:"speedConcurrency"`
	Region               string   `json:"region"`        // CLI only; "" or "全部" = no filter
	CustomTargets        []string `json:"customTargets"` // mode=custom: user-specified IPs/domains
}

// guiDefaults are the desktop-panel defaults (screenshot-like).
func guiDefaults() Config {
	return Config{
		Mode:                 "quick",
		SamplesPerRange:      40,
		SamplePer24:          1,
		SampleMode:           "random",
		UseIPv4:              true,
		UseIPv6:              false,
		Port:                 443,
		TimeoutMs:            500,
		ProbesPerIP:          5,
		Concurrency:          200,
		LossCapPercent:       20,
		LatencyCapMs:         0,
		DomainValidation:     true,
		Domain:               "rncdn.10jqka.de5.net",
		ValidationPath:       "/",
		ValidationCandidates: 100,
		SpeedCandidates:      10,
		SpeedDataMB:          20,
		SpeedDurationSec:     15,
		SpeedConcurrency:     1,
		Region:               "全部",
	}
}

func (c *Config) normalize() {
	if c.Mode != "full" && c.Mode != "custom" {
		c.Mode = "quick"
	}
	if c.SamplesPerRange < 1 {
		c.SamplesPerRange = 1
	}
	if c.SamplePer24 < 1 {
		c.SamplePer24 = 1
	}
	if c.SampleMode != "fixed" {
		c.SampleMode = "random"
	}
	if !c.UseIPv4 && !c.UseIPv6 {
		c.UseIPv4 = true
	}
	if c.Port < 1 || c.Port > 65535 {
		c.Port = 443
	}
	if c.TimeoutMs < 50 {
		c.TimeoutMs = 50
	}
	if c.ProbesPerIP < 1 {
		c.ProbesPerIP = 1
	}
	if c.Concurrency < 1 {
		c.Concurrency = 1
	}
	if c.LossCapPercent < 0 {
		c.LossCapPercent = 0
	}
	if c.LossCapPercent > 100 {
		c.LossCapPercent = 100
	}
	if c.LatencyCapMs < 0 {
		c.LatencyCapMs = 0
	}
	c.Domain = strings.TrimSpace(c.Domain)
	if c.ValidationPath == "" {
		c.ValidationPath = "/"
	}
	if !strings.HasPrefix(c.ValidationPath, "/") {
		c.ValidationPath = "/" + c.ValidationPath
	}
	if c.ValidationCandidates < 1 {
		c.ValidationCandidates = 1
	}
	if c.SpeedCandidates < 1 {
		c.SpeedCandidates = 1
	}
	if c.SpeedDataMB < 1 {
		c.SpeedDataMB = 1
	}
	if c.SpeedDurationSec < 1 {
		c.SpeedDurationSec = 1
	}
	if c.SpeedConcurrency < 1 {
		c.SpeedConcurrency = 1
	}
}

// ResultJSON is the wire form of probeResult for the web GUI.
type ResultJSON struct {
	IP           string  `json:"ip"`
	Colo         string  `json:"colo"`
	ColoName     string  `json:"coloName"`
	LatencyMs    float64 `json:"latencyMs"`
	MinLatencyMs float64 `json:"minLatencyMs"`
	JitterMs     float64 `json:"jitterMs"`
	LossPercent  float64 `json:"lossPercent"`
	TLSMs        float64 `json:"tlsMs"`
	SpeedMBs     float64 `json:"speedMBs"`
	SNIStatus    int     `json:"sniStatus"`
}

func toResultJSON(r probeResult) ResultJSON {
	return ResultJSON{
		IP:           r.IP,
		Colo:         r.Colo,
		ColoName:     coloNames[r.Colo],
		LatencyMs:    r.LatencyMs,
		MinLatencyMs: r.MinLatencyMs,
		JitterMs:     r.JitterMs,
		LossPercent:  r.LossPercent,
		TLSMs:        r.TLSMs,
		SpeedMBs:     r.SpeedMBs,
		SNIStatus:    r.SNIStatus,
	}
}

func toResultsJSON(rs []probeResult) []ResultJSON {
	out := make([]ResultJSON, 0, len(rs))
	for _, r := range rs {
		out = append(out, toResultJSON(r))
	}
	return out
}

// ScanState is the live scan status shared with the GUI (and CLI printer).
type ScanState struct {
	Running         bool         `json:"running"`
	Done            bool         `json:"done"`
	Stage           string       `json:"stage"`
	Message         string       `json:"message"`
	Progress        float64      `json:"progress"` // 0..1, -1 = indeterminate
	CandidateCount  int          `json:"candidateCount"`
	QualifiedCount  int          `json:"qualifiedCount"`
	LowestLatencyMs float64      `json:"lowestLatencyMs"`
	BestSpeedMBs    float64      `json:"bestSpeedMBs"`
	Results         []ResultJSON `json:"results"`
	Error           string       `json:"error"`
}

// runScan executes one scan, calling update on every state change.
// It returns the final ranked results.
func runScan(ctx context.Context, cfg Config, update func(ScanState)) ([]probeResult, error) {
	cfg.normalize()
	state := ScanState{Running: true, Progress: -1, Results: []ResultJSON{}}
	emit := func() {
		if update != nil {
			update(state)
		}
	}
	fail := func(err error) ([]probeResult, error) {
		state.Running = false
		state.Done = true
		state.Progress = -1
		if ctx.Err() != nil {
			state.Stage = ""
			state.Message = "已停止"
			state.Error = ""
			emit()
			return nil, ctx.Err()
		}
		state.Error = err.Error()
		state.Message = ""
		emit()
		return nil, err
	}

	if cfg.Mode == "custom" {
		state.Stage = "解析目标"
		state.Message = "解析指定 IP / 域名…"
	} else {
		state.Stage = "官方网段"
		state.Message = "同步 Cloudflare 官方 IP 段…"
	}
	emit()
	ips, err := collectIPsCfg(cfg)
	if err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	state.CandidateCount = len(ips)

	state.Stage = "延迟测试"
	state.Message = fmt.Sprintf("待测 %d 个 IP，测延迟中…", len(ips))
	state.Progress = 0
	emit()
	results := probeAllCfg(ctx, ips, cfg, func(done, total int) {
		state.Message = fmt.Sprintf("测延迟 %d/%d…", done, total)
		if total > 0 {
			state.Progress = float64(done) / float64(total)
		}
		emit()
	})
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	state.QualifiedCount = len(results)
	if len(results) == 0 {
		if cfg.Mode == "custom" {
			return fail(fmt.Errorf("指定目标都连不上（TCP 探测全部失败），检查 IP/域名和探测端口"))
		}
		return fail(fmt.Errorf("没有可用 IP，放宽丢包/延迟上限或换个网络再试"))
	}

	// Region filter is CLI-only; the GUI passes 全部 (no filtering), matching
	// the iOS app: measured latency/speed already rank by routing.
	if cfg.Region != "" && cfg.Region != "全部" {
		rf := parseRegionFilter(cfg.Region)
		if rf.enabled {
			results = filterByRegion(results, rf)
			state.QualifiedCount = len(results)
			if len(results) == 0 {
				return fail(fmt.Errorf("地区筛选后没有可用 IP，请检查地区参数"))
			}
		}
	}

	sortByLatency(results)
	state.LowestLatencyMs = results[0].LatencyMs
	emit()

	var validated []probeResult
	if cfg.DomainValidation && cfg.Domain != "" {
		state.Stage = "域名验证"
		state.Message = fmt.Sprintf("验证域名 %s…", cfg.Domain)
		state.Progress = -1
		emit()
		if cfg.Mode == "custom" {
			// Custom targets: annotate every target, never filter them out —
			// the user asked about these IPs specifically.
			annotated, _ := checkDomainBatchCfg(ctx, results, cfg, len(results), false)
			if ctx.Err() != nil {
				return fail(ctx.Err())
			}
			validated = annotated
		} else {
			filtered, checked := checkDomainBatchCfg(ctx, results, cfg, cfg.ValidationCandidates, true)
			if ctx.Err() != nil {
				return fail(ctx.Err())
			}
			if len(filtered) == 0 {
				state.Results = toResultsJSON(results)
				emit()
				return fail(fmt.Errorf("验过的 %d 个 IP 没有一个能通 %s：可能域名写错、域名不在 Cloudflare 上，或当前网络下这些节点都不带这个域名", checked, cfg.Domain))
			}
			validated = filtered
		}
	} else {
		validated = results
	}
	// Custom mode speed-tests every specified target; scan mode caps at top N.
	if cfg.Mode != "custom" && len(validated) > cfg.SpeedCandidates {
		validated = validated[:cfg.SpeedCandidates]
	}

	state.Stage = "下载测速"
	state.Message = "测速中…"
	state.Progress = 0
	emit()
	final := speedTestAll(ctx, validated, cfg, func(done []probeResult) {
		sorted := append([]probeResult(nil), done...)
		sortBySpeed(sorted)
		state.Results = toResultsJSON(sorted)
		state.BestSpeedMBs = bestSpeed(sorted)
		state.Message = fmt.Sprintf("测速 %d/%d…", len(done), len(validated))
		state.Progress = float64(len(done)) / float64(len(validated))
		emit()
	})
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}

	sortBySpeed(final)
	state.Results = toResultsJSON(final)
	state.BestSpeedMBs = bestSpeed(final)
	state.Running = false
	state.Done = true
	state.Stage = "完成"
	state.Message = fmt.Sprintf("完成 · %d 个结果", len(final))
	state.Progress = 1
	emit()
	return final, nil
}

func sortByLatency(rs []probeResult) {
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].LatencyMs != rs[j].LatencyMs {
			return rs[i].LatencyMs < rs[j].LatencyMs
		}
		return rs[i].IP < rs[j].IP
	})
}

func sortBySpeed(rs []probeResult) {
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].SpeedMBs != rs[j].SpeedMBs {
			return rs[i].SpeedMBs > rs[j].SpeedMBs
		}
		if rs[i].LatencyMs != rs[j].LatencyMs {
			return rs[i].LatencyMs < rs[j].LatencyMs
		}
		return rs[i].IP < rs[j].IP
	})
}

func bestSpeed(rs []probeResult) float64 {
	best := 0.0
	for _, r := range rs {
		if r.SpeedMBs > best {
			best = r.SpeedMBs
		}
	}
	return best
}

// collectCustomTargets resolves user-specified IPs/domains to candidate IPs.
func collectCustomTargets(targets []string) ([]string, error) {
	seen := make(map[string]bool)
	var ips []string
	var unresolved []string
	for _, raw := range targets {
		t := cleanTarget(raw)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if addr, err := netip.ParseAddr(t); err == nil {
			ip := addr.String()
			if !seen[ip] {
				seen[ip] = true
				ips = append(ips, ip)
			}
			continue
		}
		resolved, err := net.LookupIP(t)
		if err != nil || len(resolved) == 0 {
			unresolved = append(unresolved, t)
			continue
		}
		for _, rip := range resolved {
			ip := rip.String()
			if !seen[ip] {
				seen[ip] = true
				ips = append(ips, ip)
			}
		}
	}
	if len(ips) == 0 {
		if len(unresolved) > 0 {
			return nil, fmt.Errorf("指定目标无法解析：%s", strings.Join(unresolved, "、"))
		}
		return nil, fmt.Errorf("没有指定 IP 或域名")
	}
	return ips, nil
}

// cleanTarget tolerates pasted URLs: https://example.com/path, example.com:443.
func cleanTarget(t string) string {
	t = strings.TrimSpace(t)
	if i := strings.Index(t, "://"); i >= 0 {
		t = t[i+3:]
	}
	if i := strings.IndexAny(t, "/?#"); i >= 0 {
		t = t[:i]
	}
	if strings.Count(t, ":") == 1 {
		if host, _, err := net.SplitHostPort(t); err == nil {
			t = host
		}
	}
	return strings.TrimSpace(t)
}

// collectIPsCfg fetches official CIDRs and samples candidate IPs per config.
func collectIPsCfg(cfg Config) ([]string, error) {
	if cfg.Mode == "custom" {
		return collectCustomTargets(cfg.CustomTargets)
	}
	var cidrs []string
	if cfg.UseIPv4 {
		v4, err := getCIDRs(4)
		if err != nil {
			return nil, fmt.Errorf("获取 IPv4 段失败: %w", err)
		}
		cidrs = append(cidrs, v4...)
	}
	if cfg.UseIPv6 {
		v6, err := getCIDRs(6)
		if err != nil {
			if len(cidrs) == 0 {
				return nil, fmt.Errorf("获取 IPv6 段失败: %w", err)
			}
			// IPv4 already collected; continue without IPv6.
		} else {
			cidrs = append(cidrs, v6...)
		}
	}
	if len(cidrs) == 0 {
		return nil, fmt.Errorf("没有获取到官方 IP 段")
	}

	seen := make(map[string]bool)
	var ips []string
	random := cfg.SampleMode == "random"
	var rnd *rand.Rand
	if random {
		rnd = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	for _, cidr := range cidrs {
		var sampled []string
		if cfg.Mode == "quick" {
			p, err := netip.ParsePrefix(cidr)
			if err != nil {
				continue
			}
			p = p.Masked()
			if p.Addr().Is4() {
				sampled = sampleRandom(p, cfg.SamplesPerRange)
			} else {
				// IPv6 quick sampling: random addresses inside the range.
				r := rnd
				if r == nil {
					r = rand.New(rand.NewSource(time.Now().UnixNano()))
				}
				sampled = sampleEvenRandom(p, cfg.SamplesPerRange, r)
			}
		} else {
			sampled = samplePrefix(cidr, cfg.SamplePer24, random, rnd)
		}
		for _, ip := range sampled {
			if !seen[ip] {
				seen[ip] = true
				ips = append(ips, ip)
			}
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("没有采样到任何 IP")
	}
	return ips, nil
}

// probeAllCfg probes every IP with bounded concurrency, reporting progress.
func probeAllCfg(ctx context.Context, ips []string, cfg Config, onProgress func(done, total int)) []probeResult {
	jobs := make(chan string)
	results := make(chan probeResult, len(ips))
	var wg sync.WaitGroup
	var processed atomic.Int64

	workers := cfg.Concurrency
	if workers > len(ips) {
		workers = len(ips)
	}
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				if ctx.Err() == nil {
					if r, ok := probeIPCfg(ctx, ip, cfg); ok {
						results <- r
					}
				}
				n := processed.Add(1)
				if onProgress != nil && (n == int64(len(ips)) || n%10 == 0) {
					onProgress(int(n), len(ips))
				}
			}
		}()
	}
	go func() {
		for _, ip := range ips {
			select {
			case jobs <- ip:
			case <-ctx.Done():
				close(jobs)
				return
			}
		}
		close(jobs)
	}()
	wg.Wait()
	close(results)

	out := make([]probeResult, 0, len(ips))
	for r := range results {
		out = append(out, r)
	}
	return out
}

// probeIPCfg runs the per-IP latency probes plus the TLS handshake test.
func probeIPCfg(ctx context.Context, ip string, cfg Config) (probeResult, bool) {
	custom := cfg.Mode == "custom"
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	allowedFailures := cfg.LossCapPercent * cfg.ProbesPerIP / 100
	var latencies []float64
	failures := 0
	for i := 0; i < cfg.ProbesPerIP; i++ {
		if ctx.Err() != nil {
			return probeResult{}, false
		}
		start := time.Now()
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(cfg.Port)), timeout)
		if err == nil {
			_ = conn.Close()
			latencies = append(latencies, float64(time.Since(start).Microseconds())/1000.0)
		} else {
			failures++
			if !custom && failures > allowedFailures {
				return probeResult{}, false
			}
		}
	}
	if len(latencies) == 0 {
		return probeResult{}, false
	}
	loss := float64(failures) / float64(cfg.ProbesPerIP) * 100
	avg := 0.0
	minLat := math.Inf(1)
	for _, l := range latencies {
		avg += l
		if l < minLat {
			minLat = l
		}
	}
	avg /= float64(len(latencies))
	if !custom && cfg.LatencyCapMs > 0 && avg > float64(cfg.LatencyCapMs) {
		return probeResult{}, false
	}
	variance := 0.0
	for _, l := range latencies {
		variance += (l - avg) * (l - avg)
	}
	jitter := math.Sqrt(variance / float64(len(latencies)))

	// TLS handshake test on the port (also fetches colo). Required in scan
	// mode: an IP where TLS does not work is useless for a VLESS+WS+TLS node.
	// Custom targets are kept even if trace fails, with colo/TLS left blank.
	colo, loc, tlsMs, err := traceViaIPCfg(ip, cfg.Port, traceHTTPTimeout)
	if err != nil {
		if !custom {
			return probeResult{}, false
		}
		colo, loc, tlsMs = "", "", 0
	}
	return probeResult{
		IP:           ip,
		LatencyMs:    avg,
		MinLatencyMs: minLat,
		JitterMs:     jitter,
		LossPercent:  loss,
		TLSMs:        tlsMs,
		Colo:         colo,
		Loc:          loc,
	}, true
}

// traceViaIPCfg fetches cdn-cgi/trace through the IP, measuring TCP+TLS time.
func traceViaIPCfg(ip string, port int, timeout time.Duration) (colo, loc string, tlsMs float64, err error) {
	client := newIPClientForHostPort(ip, traceHost, port, timeout)
	req, err := http.NewRequest("GET", traceURL, nil)
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.1")

	var connectStart time.Time
	trace := &httptrace.ClientTrace{
		ConnectStart: func(_, _ string) {
			connectStart = time.Now()
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, herr error) {
			if herr == nil && !connectStart.IsZero() {
				tlsMs = float64(time.Since(connectStart).Microseconds()) / 1000.0
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))

	resp, err := client.Do(req)
	if err != nil {
		return "", "", 0, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", "", 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "colo=") {
			colo = strings.TrimSpace(strings.TrimPrefix(line, "colo="))
		}
		if strings.HasPrefix(line, "loc=") {
			loc = strings.TrimSpace(strings.TrimPrefix(line, "loc="))
		}
	}
	if colo == "" {
		return "", "", 0, fmt.Errorf("trace 未返回 colo")
	}
	return colo, loc, tlsMs, nil
}

// newIPClientForHostPort returns an HTTP client that always dials ip:port
// while using host as TLS SNI (and HTTP Host via the request URL).
func newIPClientForHostPort(ip, host string, port int, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			ServerName:         host,
		},
		ForceAttemptHTTP2: true,
		DisableKeepAlives: true,
	}
	return &http.Client{Transport: transport, Timeout: timeout}
}

// checkDomainViaIPCfg does the SNI validation request for one IP.
func checkDomainViaIPCfg(ip, domain, path string, port int, timeout time.Duration) int {
	client := newIPClientForHostPort(ip, domain, port, timeout)
	req, err := http.NewRequest("GET", "https://"+domain+path, nil)
	if err != nil {
		return 0
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.1")
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	return resp.StatusCode
}

// checkDomainBatchCfg validates the lowest-latency candidates concurrently.
// With filter=true it returns only passing IPs; with filter=false it returns
// every checked IP annotated with its status. Also returns how many checked.
func checkDomainBatchCfg(ctx context.Context, sorted []probeResult, cfg Config, limit int, filter bool) ([]probeResult, int) {
	n := len(sorted)
	if n > limit {
		n = limit
	}
	type verdict struct {
		idx  int
		code int
	}
	jobs := make(chan int)
	out := make(chan verdict, n)
	var wg sync.WaitGroup
	workers := cfg.Concurrency
	if workers > 50 {
		workers = 50
	}
	if workers > n {
		workers = n
	}
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				code := 0
				if ctx.Err() == nil {
					code = checkDomainViaIPCfg(sorted[idx].IP, cfg.Domain, cfg.ValidationPath, cfg.Port, 5*time.Second)
				}
				out <- verdict{idx: idx, code: code}
			}
		}()
	}
	go func() {
		for i := 0; i < n; i++ {
			select {
			case jobs <- i:
			case <-ctx.Done():
				close(jobs)
				return
			}
		}
		close(jobs)
	}()
	wg.Wait()
	close(out)

	passed := make([]probeResult, 0, n)
	for v := range out {
		if !filter || sniStatusPass(v.code) {
			r := sorted[v.idx]
			r.SNIStatus = v.code
			passed = append(passed, r)
		}
	}
	sortByLatency(passed)
	return passed, n
}

// speedTestAll downloads through each candidate with bounded concurrency,
// calling onDone with the finished-so-far list after each completion.
func speedTestAll(ctx context.Context, candidates []probeResult, cfg Config, onDone func(done []probeResult)) []probeResult {
	type job struct{ idx int }
	jobs := make(chan job)
	doneCh := make(chan probeResult, len(candidates))
	var wg sync.WaitGroup
	workers := cfg.SpeedConcurrency
	if workers > len(candidates) {
		workers = len(candidates)
	}
	if workers < 1 {
		workers = 1
	}
	bytes := cfg.SpeedDataMB * 1_000_000
	limit := time.Duration(cfg.SpeedDurationSec) * time.Second
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				r := candidates[j.idx]
				if ctx.Err() == nil {
					speed, n, err := speedViaIPCfg(ctx, r.IP, cfg.Port, bytes, limit)
					r.SpeedMBs = speed
					r.SpeedBytes = n
					_ = err
				}
				doneCh <- r
			}
		}()
	}
	go func() {
		for i := range candidates {
			select {
			case jobs <- job{idx: i}:
			case <-ctx.Done():
				close(jobs)
				return
			}
		}
		close(jobs)
	}()
	go func() {
		wg.Wait()
		close(doneCh)
	}()

	var done []probeResult
	for r := range doneCh {
		done = append(done, r)
		if onDone != nil {
			onDone(done)
		}
	}
	return done
}

// speedViaIPCfg downloads bytes through the IP and returns MB/s.
func speedViaIPCfg(parent context.Context, ip string, port, bytes int, limit time.Duration) (float64, int64, error) {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			ServerName:         traceHost,
		},
		ForceAttemptHTTP2: true,
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: transport}

	download := fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", bytes)
	req, err := http.NewRequestWithContext(ctx, "GET", download, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.1")
	req.Header.Set("Cache-Control", "no-cache")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	counter := &countingWriter{}
	_, copyErr := io.Copy(counter, resp.Body)
	elapsed := time.Since(start).Seconds()
	n := counter.n
	if n == 0 {
		if copyErr != nil {
			return 0, 0, copyErr
		}
		return 0, 0, fmt.Errorf("下载到 0 字节")
	}
	if elapsed <= 0 {
		elapsed = 0.001
	}
	// Even if truncated by the duration cap, rate by bytes actually downloaded.
	return float64(n) / 1e6 / elapsed, n, nil
}
