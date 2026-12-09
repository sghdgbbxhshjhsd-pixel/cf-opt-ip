package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/big"
	"math/rand"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	traceHost          = "speed.cloudflare.com"
	traceURL           = "https://speed.cloudflare.com/cdn-cgi/trace"
	downloadURL        = "https://speed.cloudflare.com/__down?bytes=20000000"
	latencyConcurrency = 100
	traceHTTPTimeout   = 5 * time.Second
	speedPerIPLimit    = 15 * time.Second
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
	IP         string
	LatencyMs  float64
	Colo       string
	Loc        string
	SpeedMBs   float64
	SpeedBytes int64
	SNIStatus  int // --domain 验证时对该域名返回的 HTTP 状态码；未验证时为 0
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
	regionRaw := flag.String("region", "亚太", "地区筛选，默认 亚太；全部地区用 --region 全部；支持机场代码、中文名和地区组（亚太/欧洲/北美），逗号分隔；--quick 模式默认不筛选地区，除非你明确传 --region")
	top := flag.Int("top", 10, "测速的 IP 数量（按延迟取前 N 个）")
	sample := flag.Int("sample", 1, "每个 /24 段取样的代表 IP 数（默认 1，全样本约 5956 个 IP）")
	sampleMode := flag.String("sample-mode", "random", "全样本取样模式：random（每 /24 随机取代表 IP，每次运行都不同，和 iSH 脚本一致；默认）或 fixed（固定均匀取点，每次运行结果相同，可复现）；只影响全样本模式，--quick 始终随机")
	// --quick 保留兼容：现在默认就是快速模式，加不加都一样；和 --full 同时传时以 --full 为准。
	flag.Bool("quick", false, "快速模式：每 CIDR 随机取样 8 个 IP（共约 120 个，每次运行都不同，结果不可复现），适合 iSH 等慢速环境；默认不筛选地区；和 --sample 互斥（现在默认就是快速模式，加不加 --quick 一样）")
	full := flag.Bool("full", false, "全样本模式：每 /24 段取 1 个代表 IP（约 5956 个），默认筛亚太；不加 --full 时默认是快速模式（每 CIDR 随机取 8 个 IP，约 120 个，和 iSH 脚本一致）；--full 和 --quick 同时传时以 --full 为准")
	timeoutSec := flag.Int("timeout", 2, "TCP 连接超时时间（秒）")
	outDir := flag.String("out", ".", "输出目录（result.csv 和 best.txt）")
	ipv6 := flag.Bool("ipv6", false, "同时测试 Cloudflare IPv6 段")
	domain := flag.String("domain", "rncdn.10jqka.de5.net", "SNI 验证域名（默认 rncdn.10jqka.de5.net）：只保留对这个域名能通的 IP（测速前逐个验证，WS 节点回 400 即为通）；传自定义域名则验证那个域名；传空字符串则不验证。例：--domain example.com")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintln(out, "Cloudflare IP 优选工具（Windows 命令行版）")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "用法:")
		fmt.Fprintln(out, "  cf-opt-ip-windows-amd64.exe [--region 亚太] [--top 10] [--sample 1] [--timeout 2] [--out .] [--ipv6] [--domain 域名]")
		fmt.Fprintln(out, "  默认流程（和 iSH 脚本一致）：快速模式，每 CIDR 随机取 8 个 IP，共约 120 个，")
		fmt.Fprintln(out, "  先测延迟选可用 IP，再按延迟排序取前 10 个测速，几分钟跑完；")
		fmt.Fprintln(out, "  每次运行取样都不同，结果不可复现；快速模式默认不筛选地区（除非你自己传 --region）。")
		fmt.Fprintln(out, "  加 --full 改成全样本模式：每个 /24 段取 1 个代表 IP，共约 5956 个，默认筛亚太，跑得更久；")
		fmt.Fprintln(out, "  全样本默认随机取样（--sample-mode random）：每个 /24 随机取一个代表 IP，")
		fmt.Fprintln(out, "  每次运行都不同；想固定下来可复现就加 --sample-mode fixed。")
		fmt.Fprintln(out, "  默认对 rncdn.10jqka.de5.net 验证 SNI：只保留对该域名能通的 IP，")
		fmt.Fprintln(out, "  避免筛出测速很快、但你的域名在它上面不通的 IP（2026-12-01 教训：")
		fmt.Fprintln(out, "  162.159.48.128 对 rncdn.10jqka.de5.net 就不通）。")
		fmt.Fprintln(out, "  想验证别的域名就加 --domain 自定义域名；想跳过验证就加 --domain \"\"。")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "不传任何参数时使用全部默认值，可直接双击运行。")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "参数:")
		flag.PrintDefaults()
	}
	flag.Parse()

	// 默认就是快速模式（和 iSH 脚本一致），只有明确传 --full 才跑全样本；--quick 保留兼容。
	isQuick := !*full

	// 快速模式默认不筛选地区：用户没明确传 --region 时，快速模式把地区改成全部。
	regionSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "region" {
			regionSet = true
		}
	})
	*regionRaw = effectiveRegion(*regionRaw, isQuick, regionSet)

	if *sampleMode != "random" && *sampleMode != "fixed" {
		return fmt.Errorf("--sample-mode 只能是 random 或 fixed，当前值：%q", *sampleMode)
	}
	if *sample < 1 {
		*sample = 1
	}
	if *top < 1 {
		*top = 1
	}
	if *timeoutSec < 1 {
		*timeoutSec = 2
	}
	tcpTimeout := time.Duration(*timeoutSec) * time.Second
	rf := parseRegionFilter(*regionRaw)

	regionText := "全部"
	if rf.enabled {
		if rf.label != "" {
			regionText = rf.label
		} else {
			keys := make([]string, 0, len(rf.codes))
			for code := range rf.codes {
				keys = append(keys, code)
			}
			sort.Strings(keys)
			regionText = strings.Join(keys, ",")
		}
	}

	fmt.Println("=== Cloudflare IP 优选工具 ===")
	modeText := "快速"
	if !isQuick {
		modeText = "全样本"
	}
	fmt.Printf("参数: mode=%s sample=%d  top=%d  timeout=%ds  ipv6=%v  region=%s  out=%s  sample-mode=%s\n",
		modeText, *sample, *top, *timeoutSec, *ipv6, regionText, *outDir, *sampleMode)
	fmt.Println()

	ips, err := collectIPs(*sample, *ipv6, isQuick, *sampleMode)
	if err != nil {
		return err
	}

	fmt.Printf("第 1 步：测延迟，选可用 IP（TCP 443 + cdn-cgi/trace，并发 %d，TCP 超时 %ds）...\n", latencyConcurrency, *timeoutSec)
	results := probeAll(ips, tcpTimeout)
	fmt.Printf("延迟测试完成：保留 %d/%d 个可用 IP（TCP 和 trace 都失败的已丢弃）\n", len(results), len(ips))
	if len(results) == 0 {
		return fmt.Errorf("没有可用 IP，可能是当前网络无法连接 Cloudflare")
	}

	if rf.enabled {
		filtered := filterByRegion(results, rf)
		fmt.Printf("第 2 步：筛选地区（%s）后剩余 %d 个 IP\n", regionText, len(filtered))
		results = filtered
		if len(results) == 0 {
			return fmt.Errorf("地区筛选后没有可用 IP，请检查 --region 参数")
		}
	} else {
		printRegionSummary(results)
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].LatencyMs != results[j].LatencyMs {
			return results[i].LatencyMs < results[j].LatencyMs
		}
		return results[i].IP < results[j].IP
	})

	// 第 2.5 步：验证域名 SNI（只在传了 --domain 时跑）。按延迟从低到高验
	// 最多 100 个候选，凑够 top 个能通的为止；能通 = 握手成功且 HTTP 状态
	// 为 200/301/302/400（WS 节点对 GET / 回 400 就是通了）。
	if *domain != "" {
		fmt.Printf("第 2.5 步：验证域名 SNI（%s），按延迟从低到高验，最多验 100 个候选，凑够 %d 个能通的为止...\n", *domain, *top)
		filtered, checked := checkDomainBatch(results, *domain, *top)
		fmt.Printf("SNI 验证完成：验了 %d 个候选，能通 %d 个\n", checked, len(filtered))
		if len(filtered) == 0 {
			return fmt.Errorf("验过的 %d 个 IP 没有一个能通 %s：可能域名写错、域名不在 Cloudflare 上，或当前网络下这些节点都不带这个域名；试试 --region 全部 再跑一次，或直接用域名直连", checked, *domain)
		}
		results = filtered
	}

	if len(results) > *top {
		results = results[:*top]
	}

	fmt.Printf("第 3 步：按延迟排序，取前 %d 个 IP 测速，每个下载 20MB，单 IP 上限 15 秒...\n", len(results))
	for i := range results {
		speed, bytes, err := speedViaIP(results[i].IP, speedPerIPLimit)
		results[i].SpeedMBs = speed
		results[i].SpeedBytes = bytes
		if err != nil {
			fmt.Printf("  [%d/%d] %-39s 测速失败: %v\n", i+1, len(results), results[i].IP, err)
			continue
		}
		fmt.Printf("  [%d/%d] %-39s 下载 %.2f MB，速度 %.2f MB/s\n",
			i+1, len(results), results[i].IP, float64(bytes)/1e6, speed)
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].SpeedMBs != results[j].SpeedMBs {
			return results[i].SpeedMBs > results[j].SpeedMBs
		}
		if results[i].LatencyMs != results[j].LatencyMs {
			return results[i].LatencyMs < results[j].LatencyMs
		}
		return results[i].IP < results[j].IP
	})

	printRanking(results, *domain)
	paths, err := writeOutputs(*outDir, results, *domain)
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

func collectIPs(sample int, withIPv6 bool, quick bool, sampleMode string) ([]string, error) {
	fmt.Println("正在获取 Cloudflare 官方 IP 段...")
	v4, err := getCIDRs(4)
	if err != nil {
		return nil, fmt.Errorf("获取 IPv4 段失败: %w", err)
	}
	fmt.Printf("IPv4 段：%d 个\n", len(v4))
	cidrs := append([]string(nil), v4...)

	if withIPv6 {
		v6, err := getCIDRs(6)
		if err != nil {
			fmt.Printf("警告：获取 IPv6 段失败，将只测试 IPv4：%v\n", err)
		} else {
			fmt.Printf("IPv6 段：%d 个\n", len(v6))
			cidrs = append(cidrs, v6...)
		}
	}

	seen := make(map[string]bool)
	var ips []string
	random := sampleMode == "random"
	var rnd *rand.Rand
	if random {
		rnd = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	for _, cidr := range cidrs {
		var sampled []string
		if quick {
			// 快速模式：每 CIDR 随机取 8 个 IP（随机 /24 子段 + 随机主机），每次运行都不同
			if p, err := netip.ParsePrefix(cidr); err == nil {
				sampled = sampleRandom(p.Masked(), 8)
			}
		} else {
			sampled = samplePrefix(cidr, sample, random, rnd)
		}
		for _, ip := range sampled {
			if !seen[ip] {
				seen[ip] = true
				ips = append(ips, ip)
			}
		}
	}
	if quick {
		fmt.Printf("快速模式：每 CIDR 随机取样 8 个 IP（每次运行都不同），共得到 %d 个待测 IP\n", len(ips))
	} else if random {
		fmt.Printf("全样本（随机取样）：每 /24 段随机取 %d 个代表 IP，共得到 %d 个待测 IP（每次运行都不同）\n", sample, len(ips))
	} else {
		fmt.Printf("全样本（固定取样）：每 /24 段取样 %d 个代表 IP，共得到 %d 个待测 IP（覆盖全部 /24 段，每次运行相同）\n", sample, len(ips))
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("没有采样到任何 IP")
	}
	return ips, nil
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

func probeAll(ips []string, tcpTimeout time.Duration) []probeResult {
	jobs := make(chan string)
	results := make(chan probeResult, len(ips))
	var wg sync.WaitGroup
	var processed atomic.Int64

	workers := latencyConcurrency
	if workers > len(ips) {
		workers = len(ips)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				if r, ok := probeIP(ip, tcpTimeout); ok {
					results <- r
				}
				n := processed.Add(1)
				if n == int64(len(ips)) || n%100 == 0 {
					fmt.Printf("  延迟测试进度：%d/%d\n", n, len(ips))
				}
			}
		}()
	}
	for _, ip := range ips {
		jobs <- ip
	}
	close(jobs)
	wg.Wait()
	close(results)

	out := make([]probeResult, 0, len(ips))
	for r := range results {
		out = append(out, r)
	}
	return out
}

func probeIP(ip string, tcpTimeout time.Duration) (probeResult, bool) {
	r := probeResult{IP: ip}

	tcpStart := time.Now()
	conn, tcpErr := net.DialTimeout("tcp", net.JoinHostPort(ip, "443"), tcpTimeout)
	tcpMs := float64(time.Since(tcpStart).Microseconds()) / 1000.0
	tcpOK := tcpErr == nil
	if tcpOK {
		_ = conn.Close()
	}

	colo, loc, traceDur, traceErr := traceViaIP(ip, traceHTTPTimeout)
	traceOK := traceErr == nil
	if !tcpOK && !traceOK {
		return r, false
	}

	r.Colo = colo
	r.Loc = loc
	if tcpOK {
		r.LatencyMs = tcpMs
	} else {
		r.LatencyMs = float64(traceDur.Microseconds()) / 1000.0
	}
	return r, true
}

func traceViaIP(ip string, timeout time.Duration) (string, string, time.Duration, error) {
	client := newIPClient(ip, timeout)
	req, err := http.NewRequest("GET", traceURL, nil)
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.0")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return "", "", time.Since(start), err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	elapsed := time.Since(start)
	if err != nil {
		return "", "", elapsed, err
	}

	colo, loc := "", ""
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
		return "", "", elapsed, fmt.Errorf("trace 未返回 colo")
	}
	return colo, loc, elapsed, nil
}

func newIPClient(ip string, timeout time.Duration) *http.Client {
	return newIPClientForHost(ip, traceHost, timeout)
}

func speedViaIP(ip string, limit time.Duration) (float64, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, "443"))
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			ServerName:         traceHost,
		},
		ForceAttemptHTTP2: true,
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: transport}

	req, err := http.NewRequestWithContext(ctx, "GET", downloadURL, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.0")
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
	bytes := counter.n

	if bytes == 0 {
		if copyErr != nil {
			return 0, 0, copyErr
		}
		return 0, 0, fmt.Errorf("下载到 0 字节")
	}
	if elapsed <= 0 {
		elapsed = 0.001
	}
	// 即使因为 15 秒上限被截断，也按已下载字节数计算速度。
	return float64(bytes) / 1e6 / elapsed, bytes, nil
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

// checkDomainViaIP 对单个 IP 做 SNI 验证：直连该 IP 的 443，SNI 和 Host
// 均为 domain，GET https://domain/，返回 HTTP 状态码；连不上或握手失败
// 返回 0。注意 InsecureSkipVerify 只跳过证书校验，握手本身仍按 SNI 走。
func checkDomainViaIP(ip, domain string, timeout time.Duration) int {
	client := newIPClientForHost(ip, domain, timeout)
	req, err := http.NewRequest("GET", "https://"+domain+"/", nil)
	if err != nil {
		return 0
	}
	req.Header.Set("User-Agent", "cf-opt-ip/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	return resp.StatusCode
}

func newIPClientForHost(ip, host string, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, "443"))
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

// checkDomainBatch 对按延迟排好序的候选 IP 做 SNI 验证（并发 20，单 IP
// 超时 5 秒），最多验前 100 个，返回能通的 IP（仍按延迟排序、最多 want
// 个）和实际验的个数。
func checkDomainBatch(sorted []probeResult, domain string, want int) ([]probeResult, int) {
	const maxCheck = 100
	const workers = 20
	n := len(sorted)
	if n > maxCheck {
		n = maxCheck
	}
	type verdict struct {
		idx  int
		code int
	}
	jobs := make(chan int)
	out := make(chan verdict, n)
	var wg sync.WaitGroup
	for i := 0; i < workers && i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				code := checkDomainViaIP(sorted[idx].IP, domain, 5*time.Second)
				out <- verdict{idx: idx, code: code}
			}
		}()
	}
	for i := 0; i < n; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	close(out)

	passed := make([]probeResult, 0, want)
	for v := range out {
		if sniStatusPass(v.code) {
			r := sorted[v.idx]
			r.SNIStatus = v.code
			passed = append(passed, r)
		}
	}
	// 并发返回顺序不定，按延迟重新排好；只留前 want 个。
	sort.Slice(passed, func(i, j int) bool {
		if passed[i].LatencyMs != passed[j].LatencyMs {
			return passed[i].LatencyMs < passed[j].LatencyMs
		}
		return passed[i].IP < passed[j].IP
	})
	if len(passed) > want {
		passed = passed[:want]
	}
	return passed, n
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
	if domain != "" {
		fmt.Printf("%-4s %-39s %-18s %12s %12s %10s\n", "排名", "IP", "地区/colo", "延迟(ms)", "速度(MB/s)", "SNI")
		fmt.Println(strings.Repeat("-", 104))
		for i, r := range results {
			fmt.Printf("%-4d %-39s %-18s %12.1f %12.2f %10d\n", i+1, r.IP, regionLabel(r.Colo), r.LatencyMs, r.SpeedMBs, r.SNIStatus)
		}
		return
	}
	fmt.Printf("%-4s %-39s %-18s %12s %12s\n", "排名", "IP", "地区/colo", "延迟(ms)", "速度(MB/s)")
	fmt.Println(strings.Repeat("-", 92))
	for i, r := range results {
		fmt.Printf("%-4d %-39s %-18s %12.1f %12.2f\n", i+1, r.IP, regionLabel(r.Colo), r.LatencyMs, r.SpeedMBs)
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
	header := []string{"ip", "colo", "latency_ms", "speed_mbps"}
	if domain != "" {
		header = append(header, "sni_http")
	}
	if err := w.Write(header); err != nil {
		f.Close()
		return nil, err
	}
	for _, r := range results {
		record := []string{
			r.IP,
			r.Colo,
			fmt.Sprintf("%.1f", r.LatencyMs),
			fmt.Sprintf("%.3f", r.SpeedMBs),
		}
		if domain != "" {
			record = append(record, fmt.Sprintf("%d", r.SNIStatus))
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
