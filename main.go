package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/big"
	"math/rand"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	traceHost        = "speed.cloudflare.com"
	traceURL         = "https://speed.cloudflare.com/cdn-cgi/trace"
	traceHTTPTimeout = 5 * time.Second
)

var httpFetchClient = &http.Client{Timeout: 20 * time.Second}

// coloNames 是常见 Cloudflare 机场代码对应的中文名，仅用于展示。
var coloNames = map[string]string{
	"HKG": "香港", "SIN": "新加坡", "NRT": "日本东京", "HND": "日本东京",
	"KIX": "日本大阪", "ICN": "韩国首尔", "LAX": "美国洛杉矶", "SJC": "美国圣何塞",
	"SEA": "美国西雅图", "SFO": "美国旧金山", "DFW": "美国达拉斯", "ORD": "美国芝加哥",
	"IAD": "美国华盛顿", "EWR": "美国纽瓦克", "MIA": "美国迈阿密", "ATL": "美国亚特兰大",
	"TPE": "台北", "KHH": "高雄", "YYZ": "加拿大多伦多", "LHR": "英国伦敦",
	"CDG": "法国巴黎", "AMS": "荷兰阿姆斯特丹", "FRA": "德国法兰克福", "DXB": "阿联酋迪拜",
	"KUL": "马来西亚吉隆坡", "CGK": "印尼雅加达", "MNL": "菲律宾马尼拉", "BKK": "泰国曼谷",
	"SYD": "澳大利亚悉尼", "MEL": "澳大利亚墨尔本", "BNE": "澳大利亚布里斯班", "PER": "澳大利亚珀斯",
	"AKL": "新西兰奥克兰", "BOM": "印度孟买", "DEL": "印度新德里", "MAA": "印度钦奈",
	"HYD": "印度海得拉巴", "HAN": "越南河内", "SGN": "越南胡志明市", "DAC": "孟加拉达卡",
	"CMB": "斯里兰卡科伦坡", "KHI": "巴基斯坦卡拉奇", "ISB": "巴基斯坦伊斯兰堡",
	"UBN": "蒙古乌兰巴托", "GRU": "巴西圣保罗",
}

// 亚太地区机场代码组：只留热门的四个地方——香港、日本、新加坡、韩国。
var apacColos = []string{
	"HKG", "SIN", "NRT", "HND", "KIX", "ICN",
}

// 欧洲地区机场代码组。
var europeColos = []string{
	"LHR", "CDG", "AMS", "FRA", "MAD", "MXP", "ZRH", "VIE", "ARN", "OSL",
	"CPH", "HEL", "DUB", "LIS", "ATH", "WAW", "PRG", "BUD", "IST",
}

// 北美地区机场代码组。
var northAmericaColos = []string{
	"LAX", "SJC", "SEA", "SFO", "DFW", "ORD", "IAD", "EWR", "MIA", "ATL",
	"DEN", "PHX", "YYZ", "YVR", "YUL",
}

// regionAliases 把用户输入映射到机场代码。
var regionAliases = map[string][]string{
	"HKG": {"HKG"}, "HK": {"HKG"}, "HONGKONG": {"HKG"}, "香港": {"HKG"},
	"SIN": {"SIN"}, "SG": {"SIN"}, "SINGAPORE": {"SIN"}, "新加坡": {"SIN"},
	"NRT": {"NRT"}, "JP": {"NRT"}, "JAPAN": {"NRT"}, "日本": {"NRT"}, "东京": {"NRT"}, "TOKYO": {"NRT"},
	"LAX": {"LAX"}, "US": {"LAX"}, "USA": {"LAX"}, "美国": {"LAX"}, "洛杉矶": {"LAX"}, "LOSANGELES": {"LAX"},
	"ICN": {"ICN"}, "KR": {"ICN"}, "KOREA": {"ICN"}, "韩国": {"ICN"}, "首尔": {"ICN"}, "SEOUL": {"ICN"},
	"TPE": {"TPE"}, "台北": {"TPE"}, "TAIPEI": {"TPE"},
	"KHH": {"KHH"}, "高雄": {"KHH"}, "KAOHSIUNG": {"KHH"},
	"HND": {"HND"}, "羽田": {"HND"},
	"KIX": {"KIX"}, "大阪": {"KIX"}, "OSAKA": {"KIX"},
	"SJC": {"SJC"}, "圣何塞": {"SJC"}, "SANJOSE": {"SJC"},
	"SEA": {"SEA"}, "西雅图": {"SEA"}, "SEATTLE": {"SEA"},
	"SFO": {"SFO"}, "旧金山": {"SFO"}, "SANFRANCISCO": {"SFO"},
	"DFW": {"DFW"}, "达拉斯": {"DFW"}, "DALLAS": {"DFW"},
	"ORD": {"ORD"}, "芝加哥": {"ORD"}, "CHICAGO": {"ORD"},
	"IAD": {"IAD"}, "华盛顿": {"IAD"}, "WASHINGTON": {"IAD"},
	"EWR": {"EWR"}, "纽瓦克": {"EWR"}, "NEWARK": {"EWR"},
	"MIA": {"MIA"}, "迈阿密": {"MIA"}, "MIAMI": {"MIA"},
	"ATL": {"ATL"}, "亚特兰大": {"ATL"}, "ATLANTA": {"ATL"},
	"YYZ": {"YYZ"}, "多伦多": {"YYZ"}, "TORONTO": {"YYZ"},
	"LHR": {"LHR"}, "伦敦": {"LHR"}, "LONDON": {"LHR"},
	"CDG": {"CDG"}, "巴黎": {"CDG"}, "PARIS": {"CDG"},
	"AMS": {"AMS"}, "阿姆斯特丹": {"AMS"}, "AMSTERDAM": {"AMS"},
	"FRA": {"FRA"}, "法兰克福": {"FRA"}, "FRANKFURT": {"FRA"},
	"DXB": {"DXB"}, "迪拜": {"DXB"}, "DUBAI": {"DXB"},
	"KUL": {"KUL"}, "吉隆坡": {"KUL"}, "KUALALUMPUR": {"KUL"},
	"CGK": {"CGK"}, "雅加达": {"CGK"}, "JAKARTA": {"CGK"},
	"MNL": {"MNL"}, "马尼拉": {"MNL"}, "MANILA": {"MNL"},
	"BKK": {"BKK"}, "曼谷": {"BKK"}, "BANGKOK": {"BKK"},
	"SYD": {"SYD"}, "悉尼": {"SYD"}, "SYDNEY": {"SYD"},
	"MEL": {"MEL"}, "墨尔本": {"MEL"}, "MELBOURNE": {"MEL"},
	"GRU": {"GRU"}, "圣保罗": {"GRU"}, "SAOPAULO": {"GRU"},
	// 地区组：一个名字对应一组机场代码。
	"亚太": apacColos, "亚太地区": apacColos, "APAC": apacColos, "AP": apacColos,
	"欧洲": europeColos, "欧洲地区": europeColos, "EU": europeColos, "EUROPE": europeColos,
	"北美": northAmericaColos, "北美地区": northAmericaColos, "NA": northAmericaColos, "NORTHAMERICA": northAmericaColos,
}

type probeResult struct {
	IP           string
	LatencyMs    float64 // 平均延迟
	MinLatencyMs float64 // 最低延迟
	JitterMs     float64 // 抖动（延迟标准差）
	LossPercent  float64 // 丢包率 %
	TLSMs        float64 // TCP+TLS 握手耗时
	Colo         string
	Loc          string
	SpeedMBs     float64
	SpeedBytes   int64
	SNIStatus    int // --domain 验证时对该域名返回的 HTTP 状态码；未验证时为 0
}

type regionFilter struct {
	enabled bool
	codes   map[string]bool
	label   string // 地区组名（如“亚太”），有则优先用于显示
}

type countingWriter struct {
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

func main() {
	err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n错误: %v\n", err)
	}
	if shouldPause() {
		fmt.Print("\n运行结束，按回车键退出...")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}

func run() error {
	gui := flag.Bool("gui", false, "打开可视化面板（浏览器界面）；不传任何参数双击运行默认就是面板")
	cli := flag.Bool("cli", false, "强制命令行模式")
	listen := flag.Int("listen", 0, "面板监听端口（默认 0 = 自动选空闲端口，仅面板模式）")
	noBrowser := flag.Bool("no-browser", false, "面板模式下不自动打开浏览器（仅打印地址）")

	regionRaw := flag.String("region", "亚太", "地区筛选，默认 亚太；全部地区用 --region 全部；支持机场代码、中文名和地区组（亚太/欧洲/北美），逗号分隔；快速模式默认不筛选地区，除非你明确传 --region（面板模式不筛地区）")
	top := flag.Int("top", 10, "测速的 IP 数量（按延迟取前 N 个）")
	sample := flag.Int("sample", 1, "全样本模式每个 /24 段取样的代表 IP 数（默认 1，全样本约 5956 个 IP）")
	sampleMode := flag.String("sample-mode", "random", "全样本取样模式：random（每 /24 随机取代表 IP，每次运行都不同；默认）或 fixed（固定均匀取点，可复现）")
	flag.Bool("quick", false, "快速模式：每 CIDR 随机取样（默认就是快速模式，加不加 --quick 一样）")
	full := flag.Bool("full", false, "全样本模式：每 /24 段取 1 个代表 IP（约 5956 个）；不加 --full 时默认是快速模式")
	perRange := flag.Int("per-range", 8, "快速模式每 CIDR 随机取样数（默认 8，共约 120 个，和 iSH 脚本一致；面板默认 40）")
	timeoutSec := flag.Int("timeout", 2, "TCP 连接超时时间（秒）；被 --timeout-ms 覆盖")
	timeoutMs := flag.Int("timeout-ms", 0, "TCP 连接超时时间（毫秒，0 = 用 --timeout 的秒数）")
	probePort := flag.Int("port", 443, "探测端口")
	probes := flag.Int("probes", 5, "每 IP 探测次数（算平均/最低延迟、抖动、丢包）")
	concurrency := flag.Int("concurrency", 100, "扫描并发（面板默认 200）")
	lossCap := flag.Int("loss-cap", 20, "丢包上限（%），超过的 IP 淘汰")
	latencyCap := flag.Int("latency-cap", 0, "平均延迟上限（ms，0 = 不限）")
	outDir := flag.String("out", ".", "输出目录（result.csv 和 best.txt）")
	ipv6 := flag.Bool("ipv6", false, "同时测试 Cloudflare IPv6 段")
	domain := flag.String("domain", "rncdn.10jqka.de5.net", "SNI 验证域名（默认 rncdn.10jqka.de5.net）：只保留对这个域名能通的 IP；传自定义域名则验证那个域名；传空字符串则不验证")
	domainPath := flag.String("domain-path", "/", "域名验证路径")
	domainCandidates := flag.Int("domain-candidates", 100, "域名验证候选数（按延迟取前 N 个验证）")
	speedMB := flag.Int("speed-mb", 20, "测速数据量（MB）")
	speedTimeout := flag.Int("speed-timeout", 15, "测速时长上限（秒）")
	speedConcurrency := flag.Int("speed-concurrency", 1, "测速并发（1 = 单并发，最接近真实单线程速度）")
	targets := flag.String("targets", "", "指定 IP 或域名测速（逗号/空格分隔，可多个；域名先解析成 IP；指定后进入指定目标模式，不扫官方段）")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintln(out, "Cloudflare IP 优选工具（Windows 版）")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "用法:")
		fmt.Fprintln(out, "  双击运行（不传参数）      打开可视化面板：浏览器里调选项、看结果，和截图/iOS 版一样的配置面板")
		fmt.Fprintln(out, "  cf-opt-ip-windows-amd64.exe --gui            同上，显式打开面板")
		fmt.Fprintln(out, "  cf-opt-ip-windows-amd64.exe --cli [参数]     命令行模式，输出 result.csv 和 best.txt")
		fmt.Fprintln(out, "  传了扫描参数（如 --full）时自动走命令行模式。")
		fmt.Fprintln(out, "  指定 IP/域名测速：面板里选「指定目标」填入，或命令行 --targets 1.2.3.4,example.com")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "默认规则（面板和命令行一致）：只测 Cloudflare 官方网段；每 IP 多次探测算延迟/抖动/丢包；")
		fmt.Fprintln(out, "再做 443 TLS 握手测试（握手不通淘汰）；默认对 rncdn.10jqka.de5.net 验证 SNI，")
		fmt.Fprintln(out, "只保留对该域名能通的 IP；最后按下载速度排序。")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "参数:")
		flag.PrintDefaults()
	}
	flag.Parse()

	// Windows 双击运行（不传参数）= 可视化面板；传了扫描参数或 --cli = 命令行。
	// Linux/iSH 不传参数保持旧行为（命令行快速扫描），--gui 可强制打开面板。
	if !*cli && (*gui || (flag.NFlag() == 0 && runtime.GOOS == "windows")) {
		return serveGUI(*listen, !*noBrowser)
	}

	isQuick := !*full
	regionSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "region" {
			regionSet = true
		}
	})
	region := effectiveRegion(*regionRaw, isQuick, regionSet)

	if *sampleMode != "random" && *sampleMode != "fixed" {
		return fmt.Errorf("--sample-mode 只能是 random 或 fixed，当前值：%q", *sampleMode)
	}
	timeout := *timeoutMs
	if timeout <= 0 {
		timeout = *timeoutSec * 1000
	}
	mode := "quick"
	if !isQuick {
		mode = "full"
	}
	var customTargets []string
	if strings.TrimSpace(*targets) != "" {
		mode = "custom"
		region = "全部"
		customTargets = strings.FieldsFunc(*targets, func(r rune) bool {
			return r == ',' || r == '，' || r == ' ' || r == '\t' || r == '\n' || r == ';' || r == '；'
		})
	}
	cfg := Config{
		Mode:                 mode,
		SamplesPerRange:      *perRange,
		SamplePer24:          *sample,
		SampleMode:           *sampleMode,
		UseIPv4:              true,
		UseIPv6:              *ipv6,
		Port:                 *probePort,
		TimeoutMs:            timeout,
		ProbesPerIP:          *probes,
		Concurrency:          *concurrency,
		LossCapPercent:       *lossCap,
		LatencyCapMs:         *latencyCap,
		DomainValidation:     *domain != "",
		Domain:               *domain,
		ValidationPath:       *domainPath,
		ValidationCandidates: *domainCandidates,
		SpeedCandidates:      *top,
		SpeedDataMB:          *speedMB,
		SpeedDurationSec:     *speedTimeout,
		SpeedConcurrency:     *speedConcurrency,
		Region:               region,
		CustomTargets:        customTargets,
	}

	fmt.Println("=== Cloudflare IP 优选工具（命令行模式）===")
	fmt.Printf("参数: mode=%s per-range=%d sample=%d top=%d port=%d timeout=%dms probes=%d concurrency=%d loss-cap=%d%% latency-cap=%dms ipv6=%v region=%s domain=%s out=%s\n",
		mode, cfg.SamplesPerRange, cfg.SamplePer24, cfg.SpeedCandidates, cfg.Port, cfg.TimeoutMs,
		cfg.ProbesPerIP, cfg.Concurrency, cfg.LossCapPercent, cfg.LatencyCapMs, cfg.UseIPv6, region, cfg.Domain, *outDir)

	lastStage := ""
	lastPct := -1
	update := func(s ScanState) {
		if s.Stage != "" && s.Stage != lastStage {
			fmt.Printf("\n[%s] %s\n", s.Stage, s.Message)
			lastStage = s.Stage
			lastPct = -1
			return
		}
		if s.Progress >= 0 {
			pct := int(s.Progress * 10)
			if pct != lastPct {
				fmt.Printf("  %s\n", s.Message)
				lastPct = pct
			}
		}
	}

	results, err := runScan(context.Background(), cfg, update)
	if err != nil {
		return err
	}
	printRanking(results, cfg.Domain)
	paths, err := writeOutputs(*outDir, results, cfg.Domain)
	if err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("已生成以下文件：")
	for _, p := range paths {
		fmt.Printf("  %s\n", p)
	}
	return nil
}

func shouldPause() bool {
	if len(os.Args) != 1 {
		return false
	}
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func getCIDRs(version int) ([]string, error) {
	primary := "https://www.cloudflare.com/ips-v4"
	if version == 6 {
		primary = "https://www.cloudflare.com/ips-v6"
	}
	text, err := fetchText(primary)
	if err == nil {
		if cidrs := parseCIDRLines(text); len(cidrs) > 0 {
			return cidrs, nil
		}
		err = fmt.Errorf("返回内容为空或格式不正确")
	}
	fmt.Printf("官方列表 %s 获取失败（%v），改用 JSON 备用接口...\n", primary, err)

	cidrs, ferr := fetchFallbackCIDRs(version)
	if ferr != nil {
		return nil, fmt.Errorf("主接口失败：%v；JSON 备用接口失败：%v", err, ferr)
	}
	if len(cidrs) == 0 {
		return nil, fmt.Errorf("JSON 备用接口未返回 IPv%d 段", version)
	}
	return cidrs, nil
}

func fetchText(rawURL string) (string, error) {
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.0")
	resp, err := httpFetchClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func parseCIDRLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, err := netip.ParsePrefix(line); err != nil {
			continue
		}
		out = append(out, line)
	}
	return out
}

type cfIPsResponse struct {
	Result struct {
		IPv4CIDRs []string `json:"ipv4_cidrs"`
		IPv6CIDRs []string `json:"ipv6_cidrs"`
	} `json:"result"`
}

func fetchFallbackCIDRs(version int) ([]string, error) {
	text, err := fetchText("https://api.cloudflare.com/client/v4/ips")
	if err != nil {
		return nil, err
	}
	var resp cfIPsResponse
	if err := json.Unmarshal([]byte(text), &resp); err != nil {
		return nil, err
	}
	if version == 4 {
		return resp.Result.IPv4CIDRs, nil
	}
	return resp.Result.IPv6CIDRs, nil
}

// samplePrefix 全样本取样：IPv4 段先拆成 /24 子段，每个 /24 段内均匀取 k 个
// 代表 IP（k=1 时取 .128，避开网络地址 .0 和广播地址 .255）；前缀大于等于
// /24 的段或 IPv6 段沿用旧逻辑，在整个段内均匀取 k 个。这样 15 个官方 IPv4
// 段共覆盖 5956 个 /24 段，而不是每段只抽几个点。
func samplePrefix(cidr string, k int, random bool, rnd *rand.Rand) []string {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return nil
	}
	p = p.Masked()
	addr := p.Addr()
	if random {
		if addr.Is4() && p.Bits() < 24 {
			return samplePer24Random(p, k, rnd)
		}
		return sampleEvenRandom(p, k, rnd)
	}
	if addr.Is4() && p.Bits() < 24 {
		return samplePer24(p, k)
	}
	return sampleEven(p, k)
}

// samplePer24Random 把一个 IPv4 CIDR 拆成 /24 子段，每段随机取 k 个不同的代表 IP
// （主机位 1~254，避开 .0 和 .255），每次运行的结果都不同。
func samplePer24Random(p netip.Prefix, k int, rnd *rand.Rand) []string {
	base := p.Addr().As4()
	// /24 子段个数 = 2^(24 - prefixBits)
	nSubnets := 1 << (24 - p.Bits())
	baseInt := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	kk := k
	if kk > 254 {
		kk = 254
	}
	if kk <= 0 {
		return nil
	}
	var out []string
	for s := 0; s < nSubnets; s++ {
		subBase := baseInt + uint32(s)<<8
		seen := make(map[int]bool, kk)
		for len(seen) < kk {
			host := rnd.Intn(254) + 1 // 1~254
			if seen[host] {
				continue
			}
			seen[host] = true
			ipInt := subBase + uint32(host)
			ip := netip.AddrFrom4([4]byte{byte(ipInt >> 24), byte(ipInt >> 16), byte(ipInt >> 8), byte(ipInt)})
			out = append(out, ip.String())
		}
	}
	return out
}

// sampleEvenRandom 在整个 CIDR 内随机取最多 k 个不同的地址，每次运行的结果都不同。
// IPv4 段有 3 个以上地址时避开网络地址和广播地址。
func sampleEvenRandom(p netip.Prefix, k int, rnd *rand.Rand) []string {
	addr := p.Addr()
	byteLen := 4
	if addr.Is6() {
		byteLen = 16
	}
	hostBits := addr.BitLen() - p.Bits()
	base := new(big.Int).SetBytes(addr.AsSlice())
	count := new(big.Int).Lsh(big.NewInt(1), uint(hostBits))

	// 可取的偏移范围：IPv4 且地址数 > 2 时从 1 取到 count-2（避开 .0 和广播），其余从 0 取到 count-1
	start := big.NewInt(0)
	total := new(big.Int).Set(count)
	if addr.Is4() && count.Cmp(big.NewInt(2)) > 0 {
		start = big.NewInt(1)
		total.Sub(count, big.NewInt(2))
	}
	if total.Sign() <= 0 {
		return nil
	}
	kk := k
	if total.Cmp(big.NewInt(int64(kk))) < 0 {
		kk = int(total.Int64())
	}
	if kk <= 0 {
		return nil
	}

	seen := make(map[string]bool, kk)
	out := make([]string, 0, kk)
	for len(out) < kk {
		off := new(big.Int).Rand(rnd, total)
		off.Add(off, start)
		ipInt := new(big.Int).Add(base, off)
		b := ipInt.Bytes()
		buf := make([]byte, byteLen)
		copy(buf[byteLen-len(b):], b)
		var a netip.Addr
		if byteLen == 4 {
			a = netip.AddrFrom4([4]byte(buf))
		} else {
			a = netip.AddrFrom16([16]byte(buf))
		}
		s := a.String()
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// samplePer24 把一个 IPv4 CIDR 拆成 /24 子段，每段取 k 个代表 IP。
func samplePer24(p netip.Prefix, k int) []string {
	base := p.Addr().As4()
	// /24 子段个数 = 2^(24 - prefixBits)
	nSubnets := 1 << (24 - p.Bits())
	var out []string
	for s := 0; s < nSubnets; s++ {
		// 子段第三个字节 = 基址第三字节 + s（跨过 255 时进位到第二字节，由整数加法处理）
		subBase := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
		subBase += uint32(s) << 8
		for i := 0; i < k; i++ {
			// 在 256 个地址内均匀取点，避开 .0 和 .255
			offset := (2*i + 1) * 256 / (2 * k)
			if offset == 0 {
				offset = 1
			}
			if offset >= 255 {
				offset = 254
			}
			ip := netip.AddrFrom4([4]byte{byte(subBase >> 24), byte(subBase >> 16), byte(subBase >> 8), byte(offset)})
			out = append(out, ip.String())
		}
	}
	return out
}

// sampleEven 在整个 CIDR 内均匀取最多 k 个地址（用于 /24 及更小的段、IPv6）。
func sampleEven(p netip.Prefix, k int) []string {
	addr := p.Addr()
	byteLen := 4
	if addr.Is6() {
		byteLen = 16
	}
	hostBits := addr.BitLen() - p.Bits()
	base := new(big.Int).SetBytes(addr.AsSlice())
	count := new(big.Int).Lsh(big.NewInt(1), uint(hostBits))

	kk := k
	if hostBits < 63 {
		if count.Cmp(big.NewInt(int64(k))) < 0 {
			kk = int(count.Int64())
		}
	}
	if kk <= 0 {
		return nil
	}

	out := make([]string, 0, kk)
	for i := 0; i < kk; i++ {
		numerator := big.NewInt(int64(2*i + 1))
		denominator := big.NewInt(int64(2 * kk))
		offset := new(big.Int).Mul(numerator, count)
		offset.Div(offset, denominator)
		ipInt := new(big.Int).Add(base, offset)

		b := ipInt.Bytes()
		buf := make([]byte, byteLen)
		copy(buf[byteLen-len(b):], b)
		var a netip.Addr
		if byteLen == 4 {
			a = netip.AddrFrom4([4]byte(buf))
		} else {
			a = netip.AddrFrom16([16]byte(buf))
		}
		out = append(out, a.String())
	}
	return out
}

// sampleRandom 在一个 IPv4 CIDR 内随机取 k 个不同的 IP（随机 /24 子段 + 随机主机 1~254），
// 每次运行的结果都不同（时间种子）。小段取不满 k 个时有多少取多少。
func sampleRandom(p netip.Prefix, k int) []string {
	base := p.Addr().As4()
	nSubnets := 1
	if p.Bits() < 24 {
		nSubnets = 1 << (24 - p.Bits())
	}
	maxHosts := nSubnets * 254
	kk := k
	if kk > maxHosts {
		kk = maxHosts
	}
	if kk <= 0 {
		return nil
	}
	baseInt := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	rnd := rand.New(rand.NewSource(time.Now().UnixNano()))
	seen := make(map[int]bool, kk)
	out := make([]string, 0, kk)
	for len(out) < kk {
		idx := rnd.Intn(maxHosts) // 0..maxHosts-1，对应（子段，主机）
		if seen[idx] {
			continue
		}
		seen[idx] = true
		subnet, host := idx/254, idx%254+1
		ipInt := baseInt + uint32(subnet)<<8 + uint32(host)
		ip := netip.AddrFrom4([4]byte{byte(ipInt >> 24), byte(ipInt >> 16), byte(ipInt >> 8), byte(ipInt)})
		out = append(out, ip.String())
	}
	return out
}

// sniStatusPass 判断对某域名的一次验证是否算“通”：握手成功且 HTTP 状态
// 为 200/301/302/400。WS 节点对 GET / 回 400 就是通了；403 表示该边缘
// 节点不带这个域名的配置，404/5xx/526 同样不算通，0 表示没拿到响应。
func sniStatusPass(code int) bool {
	switch code {
	case 200, 301, 302, 400:
		return true
	default:
		return false
	}
}

// effectiveRegion 决定最终用的地区：快速模式默认不筛选地区（= 全部），
// 除非用户明确传了 --region；全样本模式默认按传入的值（默认亚太）。
func effectiveRegion(raw string, quick bool, regionSet bool) string {
	if quick && !regionSet {
		return "全部"
	}
	return raw
}

func parseRegionFilter(raw string) regionFilter {
	rf := regionFilter{codes: make(map[string]bool)}
	if strings.TrimSpace(raw) == "" {
		return rf
	}
	rf.enabled = true
	replacer := strings.NewReplacer(",", " ", "，", " ", "、", " ", ";", " ", "；", " ")
	for _, tok := range strings.Fields(replacer.Replace(raw)) {
		key := strings.ToUpper(strings.TrimSpace(tok))
		// 全部/全球 = 不筛选
		if key == "全部" || key == "全球" || key == "ALL" || key == "GLOBAL" {
			return regionFilter{codes: make(map[string]bool)}
		}
		if codes, ok := regionAliases[key]; ok {
			for _, c := range codes {
				rf.codes[c] = true
			}
			// 一个名字对应多个机场代码的就是地区组，记下来用于显示
			if len(codes) > 1 && rf.label == "" {
				rf.label = tok
			}
			continue
		}
		if isColoCode(key) {
			rf.codes[key] = true
			continue
		}
		fmt.Printf("警告：无法识别地区 %q，已忽略\n", tok)
	}
	return rf
}

func isColoCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func filterByRegion(results []probeResult, rf regionFilter) []probeResult {
	out := make([]probeResult, 0, len(results))
	for _, r := range results {
		if rf.codes[strings.ToUpper(r.Colo)] {
			out = append(out, r)
		}
	}
	return out
}

func printRegionSummary(results []probeResult) {
	type stat struct {
		count int
		min   float64
	}
	stats := make(map[string]*stat)
	for _, r := range results {
		key := r.Colo
		if key == "" {
			key = "未知"
		}
		s := stats[key]
		if s == nil {
			s = &stat{min: r.LatencyMs}
			stats[key] = s
		}
		s.count++
		if r.LatencyMs < s.min {
			s.min = r.LatencyMs
		}
	}

	keys := make([]string, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if stats[keys[i]].count != stats[keys[j]].count {
			return stats[keys[i]].count > stats[keys[j]].count
		}
		return keys[i] < keys[j]
	})

	fmt.Println()
	fmt.Println("分地区汇总（--region 全部，保留全部地区）：")
	fmt.Printf("%-8s %-14s %6s %14s\n", "colo", "地区", "数量", "最低延迟(ms)")
	for _, k := range keys {
		name := coloNames[k]
		if name == "" {
			if k == "未知" {
				name = "未知"
			} else {
				name = "-"
			}
		}
		fmt.Printf("%-8s %-14s %6d %14.1f\n", k, name, stats[k].count, stats[k].min)
	}
	fmt.Println()
}

func regionLabel(colo string) string {
	if colo == "" {
		return "未知"
	}
	if name := coloNames[colo]; name != "" {
		return fmt.Sprintf("%s(%s)", colo, name)
	}
	return colo
}

func printRanking(results []probeResult, domain string) {
	fmt.Println()
	fmt.Println("测速排名（按速度从高到低，速度相同则延迟低者优先）：")
	fmt.Printf("%-4s %-39s %-18s %10s %8s %7s %9s %12s %6s\n",
		"排名", "IP", "地区/colo", "延迟(ms)", "抖动", "丢包", "TLS(ms)", "速度(MB/s)", "SNI")
	fmt.Println(strings.Repeat("-", 118))
	for i, r := range results {
		fmt.Printf("%-4d %-39s %-18s %10.1f %8.1f %6.0f%% %9.0f %12.2f %6d\n",
			i+1, r.IP, regionLabel(r.Colo), r.LatencyMs, r.JitterMs, r.LossPercent, r.TLSMs, r.SpeedMBs, r.SNIStatus)
	}
}

func writeOutputs(outDir string, results []probeResult, domain string) ([]string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	csvPath := filepath.Join(outDir, "result.csv")
	f, err := os.Create(csvPath)
	if err != nil {
		return nil, fmt.Errorf("创建 result.csv 失败: %w", err)
	}
	w := csv.NewWriter(f)
	header := []string{"ip", "colo", "latency_ms", "min_latency_ms", "jitter_ms", "loss_percent", "tls_ms", "speed_mbps", "sni_http"}
	if err := w.Write(header); err != nil {
		f.Close()
		return nil, err
	}
	for _, r := range results {
		record := []string{
			r.IP,
			r.Colo,
			fmt.Sprintf("%.1f", r.LatencyMs),
			fmt.Sprintf("%.1f", r.MinLatencyMs),
			fmt.Sprintf("%.1f", r.JitterMs),
			fmt.Sprintf("%.0f", r.LossPercent),
			fmt.Sprintf("%.0f", r.TLSMs),
			fmt.Sprintf("%.3f", r.SpeedMBs),
			fmt.Sprintf("%d", r.SNIStatus),
		}
		if err := w.Write(record); err != nil {
			f.Close()
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}

	bestPath := filepath.Join(outDir, "best.txt")
	bf, err := os.Create(bestPath)
	if err != nil {
		return nil, fmt.Errorf("创建 best.txt 失败: %w", err)
	}
	for i := 0; i < 3 && i < len(results); i++ {
		r := results[i]
		if domain != "" {
			if _, err := fmt.Fprintf(bf, "%d. %s | %s | 延迟 %.1f ms | 速度 %.2f MB/s | SNI %d 对 %s 通\n",
				i+1, r.IP, regionLabel(r.Colo), r.LatencyMs, r.SpeedMBs, r.SNIStatus, domain); err != nil {
				bf.Close()
				return nil, err
			}
			continue
		}
		if _, err := fmt.Fprintf(bf, "%d. %s | %s | 延迟 %.1f ms | 速度 %.2f MB/s\n",
			i+1, r.IP, regionLabel(r.Colo), r.LatencyMs, r.SpeedMBs); err != nil {
			bf.Close()
			return nil, err
		}
	}
	if err := bf.Close(); err != nil {
		return nil, err
	}

	paths := make([]string, 0, 2)
	for _, p := range []string{csvPath, bestPath} {
		if abs, err := filepath.Abs(p); err == nil {
			paths = append(paths, abs)
		} else {
			paths = append(paths, p)
		}
	}
	return paths, nil
}
