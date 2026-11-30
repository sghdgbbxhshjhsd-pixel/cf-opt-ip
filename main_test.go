package main

import (
	"net/netip"
	"strings"
	"testing"
)

func TestSamplePrefix(t *testing.T) {
	// /22 含 4 个 /24 段，每段取 1 个代表 IP，共 4 个，取 .128
	ips := samplePrefix("103.21.244.0/22", 1)
	if len(ips) != 4 {
		t.Fatalf("want 4 ips, got %d: %v", len(ips), ips)
	}
	want := []string{"103.21.244.128", "103.21.245.128", "103.21.246.128", "103.21.247.128"}
	for i, w := range want {
		if ips[i] != w {
			t.Fatalf("ips[%d] = %s, want %s (all: %v)", i, ips[i], w, ips)
		}
	}
	// 每段取 2 个：/22 应得 8 个，同一 /24 内为 .64 和 .192
	ips = samplePrefix("103.21.244.0/22", 2)
	if len(ips) != 8 {
		t.Fatalf("want 8 ips, got %d: %v", len(ips), ips)
	}
	if ips[0] != "103.21.244.64" || ips[1] != "103.21.244.192" {
		t.Fatalf("first /24 samples = %v, want 103.21.244.64/192", ips[:2])
	}
	// 采样点应避开网络地址和广播地址
	for _, ip := range ips {
		if strings.HasSuffix(ip, ".0") || strings.HasSuffix(ip, ".255") {
			t.Fatalf("sample should not be network/broadcast address: %s", ip)
		}
	}
	// /32 只有一个地址
	if got := samplePrefix("1.2.3.4/32", 8); len(got) != 1 || got[0] != "1.2.3.4" {
		t.Fatalf("/32 sample = %v", got)
	}
	// /20 含 16 个 /24 段
	if got := samplePrefix("173.245.48.0/20", 1); len(got) != 16 {
		t.Fatalf("/20 want 16 ips, got %d", len(got))
	}
}

func TestSampleEvenQuick(t *testing.T) {
	// 快速模式：每 CIDR 均匀取 8 个，/22 应得 8 个，均匀分布且避开 .0/.255
	ips := sampleEven(mustPrefix(t, "103.21.244.0/22"), 8)
	if len(ips) != 8 {
		t.Fatalf("want 8 ips, got %d: %v", len(ips), ips)
	}
	for _, ip := range ips {
		if !strings.HasPrefix(ip, "103.21.24") {
			t.Fatalf("ip %s not in 103.21.244.0/22", ip)
		}
		if strings.HasSuffix(ip, ".0") || strings.HasSuffix(ip, ".255") {
			t.Fatalf("sample should not be network/broadcast address: %s", ip)
		}
	}
	// 15 个官方段每段 8 个，快速模式总数应为 120
	cidrs := []string{"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13", "104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22"}
	total := 0
	for _, c := range cidrs {
		total += len(sampleEven(mustPrefix(t, c), 8))
	}
	if total != 120 {
		t.Fatalf("quick mode total = %d, want 120", total)
	}
}

func TestEffectiveRegion(t *testing.T) {
	// 快速模式 + 没传 --region = 不筛选
	if got := effectiveRegion("亚太", true, false); got != "全部" {
		t.Fatalf("quick without --region = %q, want 全部", got)
	}
	// 快速模式 + 明确传了 --region = 按用户的意思
	if got := effectiveRegion("亚太", true, true); got != "亚太" {
		t.Fatalf("quick with --region = %q, want 亚太", got)
	}
	if got := effectiveRegion("HKG", true, true); got != "HKG" {
		t.Fatalf("quick with --region HKG = %q, want HKG", got)
	}
	// 全样本模式不受影响
	if got := effectiveRegion("亚太", false, false); got != "亚太" {
		t.Fatalf("full sample = %q, want 亚太", got)
	}
}

func mustPrefix(t *testing.T, s string) netip.Prefix {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		t.Fatalf("ParsePrefix %s: %v", s, err)
	}
	return p
}

func TestParseRegionFilter(t *testing.T) {
	rf := parseRegionFilter("HKG,SIN")
	if !rf.enabled || !rf.codes["HKG"] || !rf.codes["SIN"] {
		t.Fatalf("HKG,SIN not parsed: %+v", rf)
	}
	rf = parseRegionFilter("香港")
	if !rf.codes["HKG"] {
		t.Fatalf("香港 should map to HKG: %+v", rf)
	}
	rf = parseRegionFilter("HK")
	if !rf.codes["HKG"] {
		t.Fatalf("HK should map to HKG: %+v", rf)
	}
	rf = parseRegionFilter("日本")
	if !rf.codes["NRT"] {
		t.Fatalf("日本 should map to NRT: %+v", rf)
	}
	rf = parseRegionFilter("")
	if rf.enabled {
		t.Fatalf("empty region should be disabled")
	}
}

func TestParseRegionGroupAPAC(t *testing.T) {
	rf := parseRegionFilter("亚太")
	if !rf.enabled || rf.label != "亚太" {
		t.Fatalf("亚太 should be enabled with label 亚太: %+v", rf)
	}
	for _, c := range []string{"HKG", "SIN", "NRT", "HND", "KIX", "ICN"} {
		if !rf.codes[c] {
			t.Fatalf("亚太 should contain %s: %+v", c, rf.codes)
		}
	}
	if len(rf.codes) != 6 {
		t.Fatalf("亚太 should contain exactly 6 colos, got %d: %+v", len(rf.codes), rf.codes)
	}
	if rf.codes["LAX"] || rf.codes["LHR"] || rf.codes["FRA"] || rf.codes["TPE"] || rf.codes["SYD"] || rf.codes["BKK"] {
		t.Fatalf("亚太 should not contain LAX/LHR/FRA/TPE/SYD/BKK: %+v", rf.codes)
	}
	// 全部 = 不筛选
	rf = parseRegionFilter("全部")
	if rf.enabled {
		t.Fatalf("全部 should be disabled")
	}
	rf = parseRegionFilter("欧洲")
	if !rf.enabled || !rf.codes["LHR"] || !rf.codes["FRA"] || rf.codes["HKG"] {
		t.Fatalf("欧洲 should contain LHR/FRA, not HKG: %+v", rf.codes)
	}
}

func TestFilterByRegionAPAC(t *testing.T) {
	results := []probeResult{
		{IP: "1.1.1.1", Colo: "HKG", LatencyMs: 10},
		{IP: "2.2.2.2", Colo: "LAX", LatencyMs: 5},
		{IP: "3.3.3.3", Colo: "SIN", LatencyMs: 20},
		{IP: "4.4.4.4", Colo: "", LatencyMs: 1},
	}
	rf := parseRegionFilter("亚太")
	got := filterByRegion(results, rf)
	if len(got) != 2 || got[0].IP != "1.1.1.1" || got[1].IP != "3.3.3.3" {
		t.Fatalf("亚太 filter = %v, want HKG+SIN only", got)
	}
}

func TestFilterByRegion(t *testing.T) {
	results := []probeResult{
		{IP: "1.1.1.1", Colo: "HKG", LatencyMs: 10},
		{IP: "2.2.2.2", Colo: "SIN", LatencyMs: 20},
		{IP: "3.3.3.3", Colo: "HKG", LatencyMs: 30},
	}
	rf := parseRegionFilter("HKG")
	got := filterByRegion(results, rf)
	if len(got) != 2 {
		t.Fatalf("want 2 HKG results, got %d", len(got))
	}
}

func TestRegionLabel(t *testing.T) {
	if got := regionLabel("HKG"); got != "HKG(香港)" {
		t.Fatalf("regionLabel HKG = %q", got)
	}
	if got := regionLabel(""); got != "未知" {
		t.Fatalf("regionLabel empty = %q", got)
	}
}
