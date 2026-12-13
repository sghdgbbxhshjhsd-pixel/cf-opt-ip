package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"sync"
)

// webEngine wraps runScan for the GUI: one scan at a time, pollable state.
type webEngine struct {
	mu      sync.Mutex
	state   ScanState
	cancel  context.CancelFunc
	running bool
}

func newWebEngine() *webEngine {
	return &webEngine{state: ScanState{Progress: -1, Results: []ResultJSON{}}}
}

func (w *webEngine) start(cfg Config) error {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return fmt.Errorf("已有任务在运行，请先停止")
	}
	w.running = true
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.state = ScanState{Running: true, Progress: -1, Results: []ResultJSON{}}
	w.mu.Unlock()

	go func() {
		defer func() {
			w.mu.Lock()
			w.running = false
			w.state.Running = false
			w.mu.Unlock()
		}()
		_, _ = runScan(ctx, cfg, func(s ScanState) {
			w.mu.Lock()
			w.state = s
			w.mu.Unlock()
		})
	}()
	return nil
}

func (w *webEngine) stop() {
	w.mu.Lock()
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *webEngine) snapshot() ScanState {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state
}

// serveGUI starts the local web panel and blocks until the process is killed.
func serveGUI(port int, open bool) error {
	eng := newWebEngine()
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = rw.Write([]byte(indexHTML))
	})
	mux.HandleFunc("/api/defaults", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, guiDefaults())
	})
	mux.HandleFunc("/api/state", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, eng.snapshot())
	})
	mux.HandleFunc("/api/start", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var cfg Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeJSON(rw, map[string]string{"error": "配置解析失败: " + err.Error()})
			return
		}
		if err := eng.start(cfg); err != nil {
			writeJSON(rw, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(rw, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/stop", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		eng.stop()
		writeJSON(rw, map[string]bool{"ok": true})
	})

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("启动本地面板失败: %w", err)
	}
	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	fmt.Println("=== Cloudflare IP 优选工具（可视化面板）===")
	fmt.Printf("面板地址: %s\n", url)
	fmt.Println("只连接 Cloudflare 官方网段，不请求第三方站点。关闭此窗口即退出。")
	if open {
		openBrowser(url)
	}
	return http.Serve(ln, mux)
}

func writeJSON(rw http.ResponseWriter, v interface{}) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(rw).Encode(v)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

const indexHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>CF 优选 IP · Cloudflare 官方网段</title>
<style>
  * { box-sizing: border-box; }
  body { margin: 0; font-family: "Segoe UI", "Microsoft YaHei", system-ui, sans-serif; background: #f4f6f8; color: #1c2733; }
  header { background: #fff; border-bottom: 1px solid #e3e8ee; padding: 14px 22px; display: flex; align-items: center; gap: 14px; flex-wrap: wrap; }
  header h1 { font-size: 19px; margin: 0; }
  header .sub { color: #6b7a89; font-size: 13px; }
  .badge { background: #eef4f3; color: #0b7c6c; border: 1px solid #cfe7e2; border-radius: 999px; padding: 3px 10px; font-size: 12px; }
  main { max-width: 1280px; margin: 18px auto; padding: 0 16px; display: grid; grid-template-columns: 360px 1fr; gap: 16px; align-items: start; }
  @media (max-width: 920px) { main { grid-template-columns: 1fr; } }
  .card { background: #fff; border: 1px solid #e3e8ee; border-radius: 12px; padding: 16px; margin-bottom: 16px; }
  .card h2 { font-size: 15px; margin: 0 0 4px; }
  .card .hint { color: #6b7a89; font-size: 12px; margin-bottom: 12px; line-height: 1.5; }
  .group { border-top: 1px solid #eef1f4; padding: 12px 0 4px; }
  .group:first-of-type { border-top: none; }
  .group h3 { font-size: 13px; margin: 0 0 10px; color: #33475c; }
  .group h3 .tag { float: right; font-size: 11px; color: #93a3b3; font-weight: normal; }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 9px; font-size: 13px; }
  .row label { color: #44566b; }
  .row input[type=number], .row input[type=text] { width: 130px; padding: 6px 8px; border: 1px solid #d5dde5; border-radius: 7px; font-size: 13px; text-align: right; }
  .row input[type=text].wide { width: 190px; text-align: left; }
  .unit { color: #93a3b3; font-size: 12px; width: 34px; }
  .seg { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 8px; margin-bottom: 10px; }
  .seg button { border: 1px solid #d5dde5; background: #fff; border-radius: 9px; padding: 9px 8px; cursor: pointer; text-align: left; }
  .seg button b { display: block; font-size: 13px; color: #1c2733; }
  .seg button span { font-size: 11px; color: #6b7a89; }
  .seg button.active { border-color: #0e9f8a; background: #eef8f6; box-shadow: inset 0 0 0 1px #0e9f8a; }
  .checks { display: flex; gap: 16px; font-size: 13px; margin-bottom: 8px; }
  .checks label { display: flex; align-items: center; gap: 6px; cursor: pointer; }
  textarea { width: 100%; min-height: 92px; padding: 8px 10px; border: 1px solid #d5dde5; border-radius: 8px; font-family: Consolas, monospace; font-size: 13px; resize: vertical; }
  .estimate { font-size: 12px; color: #6b7a89; background: #f7f9fb; border-radius: 7px; padding: 7px 10px; margin-bottom: 10px; }
  .switch { position: relative; width: 42px; height: 24px; flex: none; }
  .switch input { opacity: 0; width: 0; height: 0; }
  .slider { position: absolute; inset: 0; background: #ccd6df; border-radius: 999px; transition: .15s; cursor: pointer; }
  .slider:before { content: ""; position: absolute; width: 18px; height: 18px; left: 3px; top: 3px; background: #fff; border-radius: 50%; transition: .15s; }
  .switch input:checked + .slider { background: #0e9f8a; }
  .switch input:checked + .slider:before { transform: translateX(18px); }
  .actions { display: grid; grid-template-columns: 1fr auto; gap: 10px; margin-top: 14px; }
  #startBtn { background: #0e9f8a; color: #fff; border: none; border-radius: 9px; padding: 12px; font-size: 15px; font-weight: 600; cursor: pointer; }
  #startBtn:disabled { background: #9fd3ca; cursor: default; }
  #stopBtn { background: #fff; color: #c0392b; border: 1px solid #e5b4ae; border-radius: 9px; padding: 12px 18px; font-size: 14px; cursor: pointer; }
  #stopBtn:disabled { color: #c9d2db; border-color: #e3e8ee; cursor: default; }
  .steps { display: flex; gap: 6px; flex-wrap: wrap; margin-bottom: 12px; }
  .step { font-size: 12px; color: #93a3b3; background: #f2f5f7; border-radius: 999px; padding: 4px 11px; }
  .step.active { color: #0b7c6c; background: #e2f2ef; font-weight: 600; }
  .step.done { color: #fff; background: #0e9f8a; }
  .bar { height: 8px; background: #e8edf1; border-radius: 999px; overflow: hidden; margin-bottom: 6px; }
  .bar > div { height: 100%; background: #0e9f8a; width: 0; transition: width .3s; }
  #statusText { font-size: 13px; color: #44566b; min-height: 18px; }
  #errorText { font-size: 13px; color: #c0392b; margin-top: 4px; }
  .stats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10px; margin: 14px 0 4px; }
  @media (max-width: 640px) { .stats { grid-template-columns: repeat(2, 1fr); } }
  .stat { background: #f7f9fb; border-radius: 10px; padding: 11px 13px; }
  .stat .t { font-size: 12px; color: #6b7a89; }
  .stat .v { font-size: 19px; font-weight: 700; margin-top: 2px; }
  .stat .s { font-size: 11px; color: #93a3b3; }
  .toolbar { display: flex; gap: 8px; align-items: center; margin: 12px 0 8px; flex-wrap: wrap; }
  .toolbar button { border: 1px solid #d5dde5; background: #fff; border-radius: 7px; padding: 6px 12px; font-size: 12px; cursor: pointer; }
  .toolbar .spacer { flex: 1; }
  .toolbar .note { font-size: 12px; color: #6b7a89; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th { text-align: left; color: #6b7a89; font-weight: 600; font-size: 12px; padding: 8px 8px; border-bottom: 1px solid #e3e8ee; white-space: nowrap; }
  td { padding: 9px 8px; border-bottom: 1px solid #eef1f4; vertical-align: middle; white-space: nowrap; }
  .rank { display: inline-block; width: 24px; height: 24px; line-height: 24px; text-align: center; border-radius: 7px; color: #fff; font-weight: 700; font-size: 12px; background: #b9c4cf; }
  .rank.r1 { background: #f5a623; } .rank.r2 { background: #9aa5b1; } .rank.r3 { background: #cd7f32; }
  .ip { font-family: Consolas, monospace; font-size: 13px; }
  .vtag { font-size: 10px; color: #0b7c6c; background: #e2f2ef; border-radius: 4px; padding: 1px 5px; margin-left: 6px; }
  .sub2 { display: block; font-size: 11px; color: #93a3b3; }
  .speedbar { height: 6px; background: #e8edf1; border-radius: 999px; width: 110px; margin-top: 4px; }
  .speedbar > div { height: 100%; background: #0e9f8a; border-radius: 999px; }
  .ok { color: #0b7c6c; background: #e2f2ef; border-radius: 999px; padding: 2px 9px; font-size: 12px; }
  .colo { font-weight: 600; }
  .empty { color: #93a3b3; font-size: 13px; padding: 22px 0; text-align: center; }
  footer { text-align: center; color: #93a3b3; font-size: 12px; padding: 8px 0 26px; }
  .banner { background: #fff8e6; border: 1px solid #f0dfae; color: #7a5c00; border-radius: 9px; padding: 9px 12px; font-size: 12px; margin-bottom: 12px; display: none; }
</style>
</head>
<body>
<header>
  <h1>CF 优选 IP</h1>
  <span class="sub">Cloudflare 官方网段 · 先延迟后测速</span>
  <span class="badge">官方段 · IPv4 15 段 / IPv6 7 段</span>
  <span class="badge">本地面板</span>
</header>
<main>
  <div>
    <div class="card">
      <h2>扫描配置</h2>
      <div class="hint">官方网段 · 先延迟后测速。每个 IP 先测端口 TCP 延迟，再做 TLS 握手测试，握手不通直接淘汰。</div>

      <div class="group">
        <h3>取样模式</h3>
        <div class="seg">
          <button type="button" id="modeQuick"><b>快速扫描</b><span>每段随机抽样</span></button>
          <button type="button" id="modeFull"><b>高覆盖</b><span>每 /24 一个</span></button>
          <button type="button" id="modeCustom"><b>指定目标</b><span>自己填 IP/域名</span></button>
        </div>
        <div id="customBlock" style="display:none">
          <textarea id="customTargets" spellcheck="false" placeholder="每行一个 IP 或域名，例如：&#10;104.21.87.236&#10;rncdn.10jqka.de5.net"></textarea>
          <div class="hint" style="margin:6px 0 10px">域名会先解析成 IP 再逐个测；指定目标全部测速、不按丢包/延迟上限淘汰。测速走 speed.cloudflare.com，指定 IP 需是 Cloudflare 边缘 IP 才能测出速度。</div>
        </div>
        <div id="rangeBlock">
        <div class="checks">
          <label><input type="checkbox" id="useIPv4" checked> IPv4（15 段）</label>
          <label><input type="checkbox" id="useIPv6"> IPv6（7 段）</label>
        </div>
        <div class="row" id="perRangeRow"><label>每段抽样</label><span><input type="number" id="samplesPerRange" min="1" max="500"> <span class="unit">个</span></span></div>
        </div>
        <div class="estimate" id="estimate"></div>
      </div>

      <div class="group">
        <h3>延迟测试 <span class="tag">先筛</span></h3>
        <div class="row"><label>探测端口</label><span><input type="number" id="port" min="1" max="65535"> <span class="unit"></span></span></div>
        <div class="row"><label>单次超时</label><span><input type="number" id="timeoutMs" min="50" step="50"> <span class="unit">ms</span></span></div>
        <div class="row"><label>每 IP 探测</label><span><input type="number" id="probesPerIP" min="1" max="10"> <span class="unit">次</span></span></div>
        <div class="row"><label>扫描并发</label><span><input type="number" id="concurrency" min="1" max="1000" step="10"> <span class="unit"></span></span></div>
        <div class="row"><label>丢包上限</label><span><input type="number" id="lossCapPercent" min="0" max="100" step="5"> <span class="unit">%</span></span></div>
        <div class="row"><label>平均延迟上限</label><span><input type="number" id="latencyCapMs" min="0" step="50"> <span class="unit">ms</span></span></div>
        <div class="hint" style="margin:0">平均延迟上限 0 表示不限。</div>
      </div>

      <div class="group">
        <h3>域名验证 <span class="tag">可选</span></h3>
        <div class="row"><label>启用域名验证</label>
          <label class="switch"><input type="checkbox" id="domainValidation"><span class="slider"></span></label>
        </div>
        <div id="domainFields">
          <div class="row"><label>验证域名</label><input type="text" class="wide" id="domain" spellcheck="false"></div>
          <div class="row"><label>验证路径</label><span><input type="text" id="validationPath" spellcheck="false"> <span class="unit"></span></span></div>
          <div class="row"><label>验证候选</label><span><input type="number" id="validationCandidates" min="1" max="1000" step="10"> <span class="unit">个</span></span></div>
          <div class="hint" style="margin:0">候选 IP 会以该域名作为 SNI/Host 发一次 HTTPS 请求；只有验证通过的 IP 才进入测速与推荐（WS 节点回 400 算通）。</div>
        </div>
      </div>

      <div class="group">
        <h3>下载测速 <span class="tag">后测</span></h3>
        <div class="row"><label>测速候选</label><span><input type="number" id="speedCandidates" min="1" max="50"> <span class="unit">个</span></span></div>
        <div class="row"><label>数据量</label><span><input type="number" id="speedDataMB" min="1" max="200"> <span class="unit">MB</span></span></div>
        <div class="row"><label>时长上限</label><span><input type="number" id="speedDurationSec" min="1" max="120"> <span class="unit">s</span></span></div>
        <div class="row"><label>测速并发</label><span><input type="number" id="speedConcurrency" min="1" max="10"> <span class="unit">倍</span></span></div>
        <div class="hint" style="margin:0">测速 Host 固定为 speed.cloudflare.com；单并发最接近真实单线程速度。</div>
      </div>

      <div class="actions">
        <button id="startBtn">开始测试</button>
        <button id="stopBtn" disabled>停止</button>
      </div>
    </div>
  </div>

  <div>
    <div class="card">
      <h2>当前任务 / 上次结果</h2>
      <div class="hint">结果按下载速度排序，速度相同则延迟低者优先。客户端里 SNI 和 Host 保持填域名，IP 只填服务器地址一栏。</div>
      <div class="banner" id="lastBanner"></div>
      <div class="steps" id="steps"></div>
      <div class="bar"><div id="progressFill"></div></div>
      <div id="statusText">就绪，点「开始测试」扫描。</div>
      <div id="errorText"></div>
      <div class="stats">
        <div class="stat"><div class="t">候选 IP</div><div class="v" id="statCandidates">—</div><div class="s" id="statCandidatesSub"></div></div>
        <div class="stat"><div class="t">延迟合格</div><div class="v" id="statQualified">—</div><div class="s" id="statQualifiedSub"></div></div>
        <div class="stat"><div class="t">最低延迟</div><div class="v" id="statLowest">—</div><div class="s" id="statLowestSub"></div></div>
        <div class="stat"><div class="t">最佳速度</div><div class="v" id="statBest">—</div><div class="s" id="statBestSub"></div></div>
      </div>
      <div class="toolbar">
        <button id="copyCsvBtn">复制 CSV</button>
        <button id="copyTxtBtn">复制 IP 列表</button>
        <button id="copyBestBtn">复制最佳 IP</button>
        <span class="spacer"></span>
        <span class="note" id="resultNote"></span>
      </div>
      <div style="overflow-x:auto">
      <table>
        <thead><tr>
          <th>#</th><th>IP 地址</th><th>延迟</th><th>抖动</th><th>丢包</th><th>TLS</th><th>下载速度</th><th>域名验证</th><th>边缘节点</th>
        </tr></thead>
        <tbody id="resultBody"></tbody>
      </table>
      </div>
      <div class="empty" id="emptyHint">暂无结果</div>
    </div>
  </div>
</main>
<footer>只连接 Cloudflare 官方网段，不请求第三方站点。优选 IP 会随路由变化过期，变慢就重新扫描；保留一个域名直连节点兜底。</footer>

<script>
var mode = "quick";
var lastState = null;
var pollTimer = null;
var STAGES = ["官方网段", "延迟测试", "域名验证", "下载测速", "完成"];

function $(id) { return document.getElementById(id); }
function num(id) { var v = parseInt($(id).value, 10); return isNaN(v) ? 0 : v; }
function fmt(v, d) { return (v === null || v === undefined) ? "—" : Number(v).toFixed(d); }

function readConfig() {
  return {
    mode: mode,
    samplesPerRange: num("samplesPerRange"),
    samplePer24: 1,
    sampleMode: "random",
    useIPv4: $("useIPv4").checked,
    useIPv6: $("useIPv6").checked,
    port: num("port"),
    timeoutMs: num("timeoutMs"),
    probesPerIP: num("probesPerIP"),
    concurrency: num("concurrency"),
    lossCapPercent: num("lossCapPercent"),
    latencyCapMs: num("latencyCapMs"),
    domainValidation: $("domainValidation").checked,
    domain: $("domain").value.trim(),
    validationPath: $("validationPath").value.trim() || "/",
    validationCandidates: num("validationCandidates"),
    speedCandidates: num("speedCandidates"),
    speedDataMB: num("speedDataMB"),
    speedDurationSec: num("speedDurationSec"),
    speedConcurrency: num("speedConcurrency"),
    region: "全部",
    customTargets: $("customTargets").value.split(/[\n,，;；\s]+/).filter(function(s) { return s.trim() !== ""; })
  };
}

function applyConfig(c) {
  mode = c.mode || "quick";
  $("samplesPerRange").value = c.samplesPerRange;
  $("useIPv4").checked = !!c.useIPv4;
  $("useIPv6").checked = !!c.useIPv6;
  $("port").value = c.port;
  $("timeoutMs").value = c.timeoutMs;
  $("probesPerIP").value = c.probesPerIP;
  $("concurrency").value = c.concurrency;
  $("lossCapPercent").value = c.lossCapPercent;
  $("latencyCapMs").value = c.latencyCapMs;
  $("domainValidation").checked = !!c.domainValidation;
  $("domain").value = c.domain || "";
  $("validationPath").value = c.validationPath || "/";
  $("validationCandidates").value = c.validationCandidates;
  $("speedCandidates").value = c.speedCandidates;
  $("speedDataMB").value = c.speedDataMB;
  $("speedDurationSec").value = c.speedDurationSec;
  $("speedConcurrency").value = c.speedConcurrency;
  $("customTargets").value = (c.customTargets || []).join("\n");
  refreshMode();
}

function refreshMode() {
  $("modeQuick").classList.toggle("active", mode === "quick");
  $("modeFull").classList.toggle("active", mode === "full");
  $("modeCustom").classList.toggle("active", mode === "custom");
  $("customBlock").style.display = mode === "custom" ? "block" : "none";
  $("rangeBlock").style.display = mode === "custom" ? "none" : "block";
  $("perRangeRow").style.display = mode === "quick" ? "flex" : "none";
  $("domainFields").style.display = $("domainValidation").checked ? "block" : "none";
  var ranges = ($("useIPv4").checked ? 15 : 0) + ($("useIPv6").checked ? 7 : 0);
  if (mode === "custom") {
    var lines = $("customTargets").value.split(/[\n,，;；\s]+/).filter(function(s) { return s.trim() !== ""; });
    $("estimate").textContent = lines.length ? ("指定目标 " + lines.length + " 个，域名解析后逐个测速") : "填入 IP 或域名后点开始测试";
  } else if (mode === "quick") {
    $("estimate").textContent = "预计 " + (ranges * num("samplesPerRange")) + " 个候选 · " + ranges + " 段 × 每段 " + num("samplesPerRange");
  } else {
    $("estimate").textContent = "高覆盖：IPv4 每 /24 一个约 5956 个" + ($("useIPv6").checked ? "，IPv6 每段 1 个" : "") + "，耗时较长，建议调低每 IP 探测次数。";
  }
}

function renderSteps(stage, done) {
  if (stage === "解析目标") stage = "官方网段";
  var idx = STAGES.indexOf(stage);
  var html = "";
  for (var i = 0; i < STAGES.length; i++) {
    var cls = "step";
    if (done || (idx >= 0 && i < idx)) cls += " done";
    else if (i === idx) cls += " active";
    html += "<span class=\"" + cls + "\">" + (cls.indexOf("done") >= 0 ? "✓ " : "") + STAGES[i] + "</span>";
  }
  $("steps").innerHTML = html;
}

function render(state) {
  lastState = state;
  renderSteps(state.stage, state.done && !state.error);
  var pct = state.progress >= 0 ? Math.round(state.progress * 100) : 0;
  $("progressFill").style.width = pct + "%";
  $("statusText").textContent = state.message || (state.running ? "运行中…" : "就绪，点「开始测试」扫描。");
  $("errorText").textContent = state.error || "";
  $("startBtn").disabled = !!state.running;
  $("stopBtn").disabled = !state.running;

  $("statCandidates").textContent = state.candidateCount || "—";
  $("statQualified").textContent = state.qualifiedCount || "—";
  $("statLowest").textContent = state.lowestLatencyMs ? fmt(state.lowestLatencyMs, 1) + " ms" : "—";
  $("statBest").textContent = state.bestSpeedMBs ? fmt(state.bestSpeedMBs, 2) + " MB/s" : "—";
  if (state.bestSpeedMBs) {
    $("statBestSub").textContent = fmt(state.bestSpeedMBs * 8, 1) + " Mbps";
  } else {
    $("statBestSub").textContent = "";
  }

  var results = state.results || [];
  $("resultNote").textContent = results.length ? ("共 " + results.length + " 个 IP") : "";
  $("emptyHint").style.display = results.length ? "none" : "block";
  var maxSpeed = 0;
  results.forEach(function(r) { if (r.speedMBs > maxSpeed) maxSpeed = r.speedMBs; });
  var html = "";
  results.forEach(function(r, i) {
    var rankCls = i === 0 ? "rank r1" : i === 1 ? "rank r2" : i === 2 ? "rank r3" : "rank";
    var isV6 = r.ip.indexOf(":") >= 0;
    var speedPct = maxSpeed > 0 ? Math.round(r.speedMBs / maxSpeed * 100) : 0;
    var domainCell = r.sniStatus ? ("<span class=\"ok\">可用 ✓ " + r.sniStatus + "</span>") : "—";
    html += "<tr>" +
      "<td><span class=\"" + rankCls + "\">" + (i + 1) + "</span></td>" +
      "<td><span class=\"ip\">" + r.ip + "</span><span class=\"vtag\">" + (isV6 ? "v6" : "v4") + "</span></td>" +
      "<td>" + fmt(r.latencyMs, 1) + " ms<span class=\"sub2\">最低 " + fmt(r.minLatencyMs, 1) + "</span></td>" +
      "<td>" + fmt(r.jitterMs, 1) + "</td>" +
      "<td>" + fmt(r.lossPercent, 0) + "%</td>" +
      "<td>" + (r.tlsMs ? fmt(r.tlsMs, 0) + " ms" : "—") + "</td>" +
      "<td>" + (r.speedMBs ? fmt(r.speedMBs, 2) + " MB/s" : "—") +
        "<div class=\"speedbar\"><div style=\"width:" + speedPct + "%\"></div></div></td>" +
      "<td>" + domainCell + "</td>" +
      "<td><span class=\"colo\">" + (r.colo || "—") + "</span>" +
        (r.coloName ? "<span class=\"sub2\">" + r.coloName + "</span>" : "") + "</td>" +
      "</tr>";
  });
  $("resultBody").innerHTML = html;
}

function poll() {
  fetch("/api/state").then(function(r) { return r.json(); }).then(function(state) {
    render(state);
    if (state.running) {
      pollTimer = setTimeout(poll, 500);
    } else {
      pollTimer = null;
      if (state.done && !state.error && state.results && state.results.length) {
        try {
          localStorage.setItem("cf-opt-ip-last", JSON.stringify({ date: new Date().toISOString(), state: state }));
        } catch (e) {}
        $("lastBanner").style.display = "none";
      }
    }
  }).catch(function() {
    pollTimer = setTimeout(poll, 1000);
  });
}

function copyText(text, btn) {
  function done() {
    if (!btn) return;
    var old = btn.textContent;
    btn.textContent = "已复制";
    setTimeout(function() { btn.textContent = old; }, 1200);
  }
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(done, function() { fallback(); });
  } else {
    fallback();
  }
  function fallback() {
    var ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); } catch (e) {}
    document.body.removeChild(ta);
    done();
  }
}

$("modeQuick").addEventListener("click", function() { mode = "quick"; refreshMode(); });
$("modeFull").addEventListener("click", function() { mode = "full"; refreshMode(); });
$("modeCustom").addEventListener("click", function() { mode = "custom"; refreshMode(); });
$("customTargets").addEventListener("input", refreshMode);
["useIPv4", "useIPv6", "samplesPerRange", "domainValidation"].forEach(function(id) {
  $(id).addEventListener("change", refreshMode);
  $(id).addEventListener("input", refreshMode);
});

$("startBtn").addEventListener("click", function() {
  var cfg = readConfig();
  try { localStorage.setItem("cf-opt-ip-config", JSON.stringify(cfg)); } catch (e) {}
  $("lastBanner").style.display = "none";
  fetch("/api/start", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(cfg)
  }).then(function(r) { return r.json(); }).then(function(resp) {
    if (resp.error) {
      $("errorText").textContent = resp.error;
      return;
    }
    if (!pollTimer) poll();
  });
});

$("stopBtn").addEventListener("click", function() {
  fetch("/api/stop", { method: "POST" });
});

$("copyCsvBtn").addEventListener("click", function() {
  if (!lastState || !lastState.results.length) return;
  var lines = ["排名,IP,机房,平均延迟ms,最低延迟ms,抖动ms,丢包%,TLSms,下载速度MB/s,域名验证"];
  lastState.results.forEach(function(r, i) {
    lines.push([i + 1, r.ip, r.colo, fmt(r.latencyMs, 2), fmt(r.minLatencyMs, 2), fmt(r.jitterMs, 2),
      fmt(r.lossPercent, 2), fmt(r.tlsMs, 2), fmt(r.speedMBs, 2), r.sniStatus || ""].join(","));
  });
  copyText(lines.join("\n"), this);
});
$("copyTxtBtn").addEventListener("click", function() {
  if (!lastState || !lastState.results.length) return;
  copyText(lastState.results.map(function(r) { return r.ip; }).join("\n"), this);
});
$("copyBestBtn").addEventListener("click", function() {
  if (!lastState || !lastState.results.length) return;
  copyText(lastState.results[0].ip, this);
});

// Init: restore saved config + last result, else server defaults.
(function init() {
  var savedCfg = null;
  try { savedCfg = JSON.parse(localStorage.getItem("cf-opt-ip-config") || "null"); } catch (e) {}
  function afterConfig() {
    var last = null;
    try { last = JSON.parse(localStorage.getItem("cf-opt-ip-last") || "null"); } catch (e) {}
    if (last && last.state && last.state.results && last.state.results.length) {
      render(last.state);
      $("startBtn").disabled = false;
      $("stopBtn").disabled = true;
      var banner = $("lastBanner");
      banner.textContent = "以上为最近一次保存的结果（" + last.date.replace("T", " ").slice(0, 19) + "），点击「开始测试」重新扫描。";
      banner.style.display = "block";
      $("statusText").textContent = "上次结果";
    } else {
      renderSteps("", false);
    }
  }
  if (savedCfg) {
    applyConfig(savedCfg);
    afterConfig();
  } else {
    fetch("/api/defaults").then(function(r) { return r.json(); }).then(function(cfg) {
      applyConfig(cfg);
      afterConfig();
    }).catch(function() { afterConfig(); });
  }
})();
</script>
</body>
</html>
`
