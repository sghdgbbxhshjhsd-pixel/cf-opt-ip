#!/bin/sh
# Cloudflare IP 优选工具 - iSH 版（纯 shell + curl，不需要任何二进制文件）
#
# 在 iPhone 的 iSH 里运行：
#   apk add curl
#   sh cf-opt-ip-ish.sh
# 默认快速模式：每 CIDR 均匀取 8 个 IP（共约 120 个），先测延迟选可用 IP，
# 不筛选地区（你手机 5G 落点经常不在亚太，筛亚太会筛空），按延迟排序取前 10 个测速。
# 想筛地区就自己加 --region，如 --region 亚太。
# 想跑全样本（每 /24 段取 1 个代表 IP，约 5956 个）就加 --full，慢很多；全样本默认筛亚太。
#
# 参数：
#   --region 亚太    地区筛选；快速模式默认不筛选（= 全部），全样本默认 亚太；也支持 HKG、香港 等
#   --top 5          测速的 IP 数量（默认 10）
#   --conc 20        延迟测试并发数（默认 20，iSH 模拟器慢，别调太高）
#   --full           全样本模式：每 /24 段取 1 个代表 IP（约 5956 个），跑得久
#   --domain 域名    SNI 验证域名（默认 rncdn.10jqka.de5.net）：只保留对这个域名能通的 IP（见下面说明）。传自定义域名则验证那个；传空则不验证。
#
# --domain 是干什么的：
#   2026-12-01 的教训：优选 IP 162.159.48.128 测速很快，但从用户网络连
#   rncdn.10jqka.de5.net 时不通——那个边缘节点不带这个域名的配置。
#   工具原来只测延迟和速度，不验证域名，所以筛出来的“最快 IP”可能根本不能用。
#   默认域名是 rncdn.10jqka.de5.net（不传 --domain 就验证它）；
#   想验证别的域名就传 --domain 自定义域名；想跳过验证就传 --domain ""。
#   工具在测速前会对每个候选 IP 做一次 SNI 握手：
#   curl --resolve "域名:443:IP" https://域名/ ，只保留返回 200/301/302/400 的 IP
#   （WS 节点对 GET / 回 400 就是通了；403、超时、握手失败的直接丢弃）。
#   只在你自己的网络上跑出来的结果才算数，换网要重跑。
#   用法：sh cf-opt-ip-ish.sh （默认域名）
#        sh cf-opt-ip-ish.sh --domain example.com （自定义域名）
#
# 环境变量（一般不用管）：
#   LIMIT_IPS=40     只测前 N 个 IP（用来快速验证脚本能不能跑）
#   CODES_OVERRIDE    逗号分隔的机场码，覆盖地区筛选

REGION="亚太"
REGION_SET=0
TOP=10
CONC=20
FULL=0
DOMAIN="rncdn.10jqka.de5.net"

while [ $# -gt 0 ]; do
  case "$1" in
    --region) REGION="$2"; REGION_SET=1; shift 2 ;;
    --region=*) REGION="${1#--region=}"; REGION_SET=1; shift ;;
    --top) TOP="$2"; shift 2 ;;
    --top=*) TOP="${1#--top=}"; shift ;;
    --conc) CONC="$2"; shift 2 ;;
    --conc=*) CONC="${1#--conc=}"; shift ;;
    --full) FULL=1; shift ;;
    --domain) DOMAIN="$2"; shift 2 ;;
    --domain=*) DOMAIN="${1#--domain=}"; shift ;;
    --help|-h) sed -n '2,32p' "$0"; exit 0 ;;
    *) echo "未知参数: $1（用 --help 看用法）"; exit 1 ;;
  esac
done

command -v curl >/dev/null 2>&1 || { echo "错误：找不到 curl，先在 iSH 里执行：apk add curl"; exit 1; }
for cmd in awk sort grep cut head tail mktemp; do
  command -v "$cmd" >/dev/null 2>&1 || { echo "错误：找不到 $cmd"; exit 1; }
done

# 快速模式默认不筛选地区（= 全部）；全样本默认筛亚太。用户明确传了 --region 的以用户为准。
if [ "$FULL" -eq 0 ] && [ "$REGION_SET" -eq 0 ]; then
  REGION="全部"
fi

# ---- 地区映射：名字 -> 机场码（空格分隔）----
case "$REGION" in
  亚太|亚太地区|APAC|AP) CODES="HKG SIN NRT HND KIX ICN" ;;
  全部|全球|ALL|GLOBAL) CODES="" ;;
  欧洲|欧洲地区|EU|EUROPE) CODES="LHR CDG AMS FRA MAD MXP ZRH VIE ARN" ;;
  北美|北美地区|NA) CODES="LAX SJC SEA SFO DFW ORD IAD EWR MIA ATL" ;;
  香港|HK|HKG) CODES="HKG" ;;
  日本|JP|JAPAN|东京|TOKYO|NRT) CODES="NRT HND KIX" ;;
  新加坡|SG|SINGAPORE|SIN) CODES="SIN" ;;
  韩国|KR|KOREA|首尔|SEOUL|ICN) CODES="ICN" ;;
  台北|TAIPEI|TPE) CODES="TPE" ;;
  *) # 三字机场码直接用，如 HKG,SIN
    CODES=$(printf '%s' "$REGION" | tr ',，' '  ' | tr 'a-z' 'A-Z')
    ;;
esac
[ -n "$CODES_OVERRIDE" ] && CODES="$CODES_OVERRIDE"

TMP="${TMPDIR:-/tmp}/cf-opt-$$"
RES_DIR="$TMP/res"
mkdir -p "$RES_DIR" || exit 1
trap 'rm -rf "$TMP"' EXIT INT TERM

echo "=== Cloudflare IP 优选工具（iSH 版）==="
echo "参数: region=$REGION top=$TOP conc=$CONC domain=${DOMAIN:-（不验证）}"
echo

# ---- 第 0 步：拉 Cloudflare 官方 IP 段 ----
echo "正在获取 Cloudflare 官方 IP 段..."
CIDRS=$(curl -s --max-time 20 https://www.cloudflare.com/ips-v4)
if ! printf '%s' "$CIDRS" | grep -q '/'; then
  echo "官方列表获取失败，改用 JSON 备用接口..."
  CIDRS=$(curl -s --max-time 20 https://api.cloudflare.com/client/v4/ips \
    | grep -o '"[0-9][0-9.]*\/[0-9][0-9]*"' | tr -d '"' | grep -v ':')
fi
printf '%s\n' "$CIDRS" | grep '/' > "$TMP/cidrs.txt" || { echo "错误：没拿到 IP 段，请检查网络"; exit 1; }
echo "IPv4 段：$(wc -l < "$TMP/cidrs.txt" | tr -d ' ') 个"

# ---- 生成待测 IP ----
# 默认快速模式：每 CIDR 随机取 8 个 IP（随机 /24 子段 + 随机主机），共约 120 个，
# 每次运行取样都不同，结果不可复现；iSH 上几分钟能跑完。
# --full 全样本模式：每个 /24 段取 1 个代表 IP（.128），共约 5956 个。
: > "$TMP/ips.txt"
CIDR_N=0
while read -r cidr; do
  [ -z "$cidr" ] && continue
  ip=${cidr%/*}; prefix=${cidr#*/}
  a=${ip%%.*}; rest=${ip#*.}; b=${rest%%.*}; rest=${rest#*.}
  c=${rest%%.*}; d=${rest#*.}
  base=$(( (a << 24) + (b << 16) + (c << 8) + d ))
  if [ "$FULL" -eq 1 ]; then
    if [ "$prefix" -lt 24 ]; then
      n=$(( 1 << (24 - prefix) ))
      s=0
      while [ $s -lt $n ]; do
        v=$(( base + s * 256 + 128 ))
        printf '%d.%d.%d.%d\n' $(( (v >> 24) & 255 )) $(( (v >> 16) & 255 )) $(( (v >> 8) & 255 )) $(( v & 255 )) >> "$TMP/ips.txt"
        s=$((s + 1))
      done
    else
      v=$(( base + 128 ))
      printf '%d.%d.%d.%d\n' $(( (v >> 24) & 255 )) $(( (v >> 16) & 255 )) $(( (v >> 8) & 255 )) $(( v & 255 )) >> "$TMP/ips.txt"
    fi
  else
    # 快速模式：每 CIDR 随机取 8 个 IP（随机 /24 子段 + 随机主机 1~254），每次运行都不同。
    # 注意：不要用 $RANDOM——dash 下它是空的，会导致死循环。这里用 awk 的 srand
    # 一次生成 8 个不重复下标，种子用进程号 + 秒数 + 段序号，每个段都不一样。
    if [ "$prefix" -lt 24 ]; then
      n=$(( 1 << (24 - prefix) ))
    else
      n=1
    fi
    max=$(( n * 254 ))
    seed=$(( $$ + CIDR_N + $(date +%s) ))
    CIDR_N=$((CIDR_N + 1))
    idxs=$(awk -v max="$max" -v seed="$seed" 'BEGIN{
      srand(seed)
      n=0
      while (n < 8) {
        x = int(rand()*max)
        if (!(x in used)) { used[x]=1; print x; n++ }
      }
    }')
    for idx in $idxs; do
      subnet=$(( idx / 254 )); host=$(( idx % 254 + 1 ))
      v=$(( base + subnet * 256 + host ))
      printf '%d.%d.%d.%d\n' $(( (v >> 24) & 255 )) $(( (v >> 16) & 255 )) $(( (v >> 8) & 255 )) $(( v & 255 )) >> "$TMP/ips.txt"
    done
  fi
done < "$TMP/cidrs.txt"
if [ -n "$LIMIT_IPS" ]; then
  head -n "$LIMIT_IPS" "$TMP/ips.txt" > "$TMP/ips2.txt" && mv "$TMP/ips2.txt" "$TMP/ips.txt"
fi
TOTAL=$(wc -l < "$TMP/ips.txt" | tr -d ' ')
if [ "$FULL" -eq 1 ]; then
  echo "全样本：每 /24 段取样 1 个代表 IP，共得到 $TOTAL 个待测 IP"
else
  echo "快速模式：每 CIDR 随机取样 8 个 IP（每次运行都不同），共得到 $TOTAL 个待测 IP"
fi
echo

# ---- 第 1 步：测延迟，选可用 IP ----
# 一次 curl 同时拿到两样东西：TCP 连接时间（time_connect）和 trace 里的 colo
probe_one() {
  ip=$1
  out=$(curl -sk --max-time 5 --resolve "speed.cloudflare.com:443:$ip" \
    -w "\n%{time_connect}" "https://speed.cloudflare.com/cdn-cgi/trace" 2>/dev/null)
  colo=$(printf '%s' "$out" | grep '^colo=' | cut -d= -f2 | tr -d '\r' | head -n 1)
  sec=$(printf '%s' "$out" | tail -n 1)
  ms=$(awk -v t="$sec" 'BEGIN { if (t == "" || t == 0) printf "0.0"; else printf "%.1f", t * 1000 }')
  # TCP 没连上（0.0ms）且没拿到 colo = 不可用，丢弃
  if [ "$ms" = "0.0" ] && [ -z "$colo" ]; then return; fi
  printf '%s %s %s\n' "$ms" "$colo" "$ip" > "$RES_DIR/$ip"
}

echo "第 1 步：测延迟，选可用 IP（并发 $CONC，iSH 模拟器比较慢，请保持在前台等它跑完）..."
n=0
while read -r ip; do
  probe_one "$ip" &
  n=$((n + 1))
  if [ $((n % CONC)) -eq 0 ]; then
    wait
    echo "  延迟测试进度：$n/$TOTAL（可用 $(ls "$RES_DIR" 2>/dev/null | wc -l | tr -d ' ') 个）"
  fi
done < "$TMP/ips.txt"
wait
OK=$(ls "$RES_DIR" 2>/dev/null | wc -l | tr -d ' ')
echo "延迟测试完成：保留 $OK/$TOTAL 个可用 IP"
[ "$OK" -eq 0 ] && { echo "错误：没有可用 IP，可能是当前网络无法连接 Cloudflare"; exit 1; }
cat "$RES_DIR"/* | sort -n > "$TMP/all.txt"

# ---- 第 2 步：筛选地区 ----
if [ -n "$CODES" ]; then
  pat=$(printf '%s' "$CODES" | tr ' ' '|')
  grep -E " ($pat) " "$TMP/all.txt" > "$TMP/filtered.txt" || : > "$TMP/filtered.txt"
  echo "第 2 步：筛选地区（$REGION：$CODES）后剩余 $(wc -l < "$TMP/filtered.txt" | tr -d ' ') 个 IP"
  if [ ! -s "$TMP/filtered.txt" ]; then
    echo "错误：地区筛选后没有可用 IP（可能是 trace 没拿到 colo），试试 --region 全部"
    exit 1
  fi
else
  cp "$TMP/all.txt" "$TMP/filtered.txt"
  echo "第 2 步：不筛选地区（--region 全部），共 $(wc -l < "$TMP/filtered.txt" | tr -d ' ') 个 IP"
  echo "分地区汇总："
  awk '{ c[$2]++; if (min[$2] == "" || $1 < min[$2]) min[$2] = $1 } END { for (k in c) printf "  %-6s %5d 个  最低延迟 %.1f ms\n", (k == "" ? "未知" : k), c[k], min[k] }' "$TMP/filtered.txt" | sort -k2 -nr
fi

# ---- 第 2.5 步：验证域名 SNI（默认对 rncdn.10jqka.de5.net；传 --domain "" 则跳过）----
# 按延迟从低到高逐个验证，直到凑够 TOP 个能通的；最多验 100 个候选，
# 避免在全是坏 IP 的网络上无限跑下去。能通 = 握手成功且 HTTP 状态是
# 200/301/302/400（WS 节点对 GET / 回 400 就是通了）；000（连不上/握手失败）、
# 403（边缘节点不带这个域名）等一律丢弃。
if [ -n "$DOMAIN" ]; then
  : > "$TMP/sni-ok.txt"
  : > "$TMP/sni-codes.txt"
  checked=0
  passed=0
  echo "第 2.5 步：验证域名 SNI（$DOMAIN），按延迟从低到高验，最多验 100 个候选，凑够 $TOP 个能通的为止..."
  while read -r ms colo ip; do
    [ "$passed" -ge "$TOP" ] && break
    [ "$checked" -ge 100 ] && break
    checked=$((checked + 1))
    code=$(curl -sk --max-time 5 --resolve "$DOMAIN:443:$ip" \
      -o /dev/null -w "%{http_code}" "https://$DOMAIN/" 2>/dev/null)
    case "$code" in
      200|301|302|400)
        printf '%s %s %s\n' "$ms" "$colo" "$ip" >> "$TMP/sni-ok.txt"
        printf '%s %s\n' "$ip" "$code" >> "$TMP/sni-codes.txt"
        passed=$((passed + 1))
        echo "  [通过 $passed/$TOP] $ip  HTTP $code"
        ;;
      *) echo "  [丢弃] $ip  HTTP $code（该节点不带 $DOMAIN 或连不上）" ;;
    esac
  done < "$TMP/filtered.txt"
  echo "SNI 验证完成：验了 $checked 个候选，能通 $passed 个"
  if [ "$passed" -eq 0 ]; then
    echo "错误：验过的 $checked 个 IP 没有一个能通 $DOMAIN。"
    echo "可能原因：域名写错了、域名不在 Cloudflare 上，或当前网络下这些节点都不带这个域名。"
    echo "试试 --region 全部 再跑一次，或直接用域名直连（不填优选 IP）。"
    exit 1
  fi
  cp "$TMP/sni-ok.txt" "$TMP/filtered.txt"
fi

# ---- 第 3 步：按延迟排序，取前 N 个测速 ----
head -n "$TOP" "$TMP/filtered.txt" > "$TMP/top.txt"
echo "第 3 步：按延迟排序，取前 $(wc -l < "$TMP/top.txt" | tr -d ' ') 个 IP 测速，每个下载 20MB，上限 15 秒..."
: > "$TMP/speed.txt"
i=0
total_top=$(wc -l < "$TMP/top.txt" | tr -d ' ')
while read -r ms colo ip; do
  i=$((i + 1))
  spd=$(curl -sk --max-time 15 --resolve "speed.cloudflare.com:443:$ip" \
    -o /dev/null -w "%{speed_download}" "https://speed.cloudflare.com/__down?bytes=20000000" 2>/dev/null)
  mbs=$(awk -v s="$spd" 'BEGIN { if (s == "") s = 0; printf "%.2f", s / 1000000 }')
  printf '%s %s %s %s\n' "$mbs" "$ms" "$colo" "$ip" >> "$TMP/speed.txt"
  echo "  [$i/$total_top] $ip  延迟 ${ms} ms  速度 ${mbs} MB/s"
done < "$TMP/top.txt"

# ---- 输出：按速度排序 ----
sort -k1,1nr -k2,2n "$TMP/speed.txt" > "$TMP/ranked.txt"
echo
echo "测速排名（按速度从高到低，速度相同则延迟低者优先）："
echo "排名  IP              地区/colo  延迟(ms)  速度(MB/s)"
echo "----------------------------------------------------"
i=0
: > result.csv
if [ -n "$DOMAIN" ]; then
  printf 'ip,colo,latency_ms,speed_mbps,sni_http\n' > result.csv
else
  printf 'ip,colo,latency_ms,speed_mbps\n' > result.csv
fi
: > best.txt
while read -r mbs ms colo ip; do
  i=$((i + 1))
  [ -z "$colo" ] && colo="未知"
  sni=""
  if [ -n "$DOMAIN" ]; then
    sni=$(awk -v want="$ip" '$1 == want { print $2; exit }' "$TMP/sni-codes.txt")
    printf '%-4s  %-15s  %-8s  %8s  %10s  %s\n' "$i" "$ip" "$colo" "$ms" "$mbs" "SNI $sni"
    printf '%s,%s,%s,%s,%s\n' "$ip" "$colo" "$ms" "$mbs" "$sni" >> result.csv
  else
    printf '%-4s  %-15s  %-8s  %8s  %10s\n' "$i" "$ip" "$colo" "$ms" "$mbs"
    printf '%s,%s,%s,%s\n' "$ip" "$colo" "$ms" "$mbs" >> result.csv
  fi
  if [ "$i" -le 3 ]; then
    if [ -n "$DOMAIN" ]; then
      printf '%s. %s | %s | 延迟 %s ms | 速度 %s MB/s | SNI %s 对 %s 通\n' "$i" "$ip" "$colo" "$ms" "$mbs" "$sni" "$DOMAIN" >> best.txt
    else
      printf '%s. %s | %s | 延迟 %s ms | 速度 %s MB/s\n' "$i" "$ip" "$colo" "$ms" "$mbs" >> best.txt
    fi
  fi
done < "$TMP/ranked.txt"
echo
echo "已生成：result.csv（测速过的 IP 全表）、best.txt（前 3 名）"
echo "注意：iSH 是 32 位 x86 模拟器，跑得比电脑慢很多；默认是快速模式（约 120 个 IP），全样本（--full，约 5956 个）约需十几分钟甚至更久，请保持 iSH 在前台。"
