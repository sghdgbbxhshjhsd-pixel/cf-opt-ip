# cf-opt-ip · Cloudflare IP 优选工具

一个单文件工具：拉取 Cloudflare 官方 IP 段，测延迟、验域名、再测速，帮你挑出**当前网络下**最快的 Cloudflare IP。Windows 版双击打开可视化配置面板（浏览器界面），和 iOS 版 [cf-opt-ip-ios](https://github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip-ios) 同一套规则、同一套选项；命令行模式保留，iPhone 上可用 iSH 脚本/二进制。

## 下载

在仓库首页右侧的 **[Releases（发行版）](https://github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/releases)** 里下载，最新版是 [v1.7.0](https://github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/releases/tag/v1.7.0)：

| 文件 | 用在哪 | 怎么用 |
|---|---|---|
| `cf-opt-ip-windows-amd64.exe` | Windows 电脑（64 位） | 双击打开可视化面板 |
| `cf-opt-ip-windows-386.exe` | Windows 电脑（32 位） | 双击打开可视化面板 |
| `cf-opt-ip-ish-386` | iPhone（iSH） | iSH 里 `chmod +x` 后直接跑（命令行） |
| `cf-opt-ip-ish.sh` | iPhone（iSH） | iSH 里 `sh cf-opt-ip-ish.sh`，纯 shell + curl，不需要任何二进制文件 |

详细用法往下看。

流程分四步走（面板和命令行一致）：

1. **官方网段取样**：从 `https://www.cloudflare.com/ips-v4` 拉取官方段（失败时用 `https://api.cloudflare.com/client/v4/ips` 备用接口），只测官方段，不掺社区列表。**快速扫描**每段随机抽样（面板默认每段 40 个、约 600 候选；命令行默认每段 8 个、约 120 个，和 iSH 脚本一致），每次运行取样都不同；**高覆盖**把每个段拆成 /24 子段、每 /24 随机取 1 个代表 IP，15 个官方 IPv4 段共覆盖 5956 个 /24。IPv6 段可勾选同测。
2. **延迟测试 + TLS 握手**：每个 IP 对探测端口（默认 443）做多次 TCP 探测（默认 5 次），算平均/最低延迟、抖动、丢包，超过丢包上限（默认 20%）或平均延迟上限直接淘汰；再做一次 TLS 握手测试（SNI `speed.cloudflare.com`，同时取 `colo=` 机房代码），**握手不通直接淘汰**——裸 TCP 能连但 TLS 不通的 IP，对 VLESS+WS+TLS 节点没用。
3. **域名验证（默认对 `rncdn.10jqka.de5.net`，可关）**：按延迟从低到高验最多 100 个候选（可调），以该域名为 SNI/Host 发 HTTPS 请求，只保留返回 200/301/302/400 的 IP。WS 节点对 `GET /` 回 400 就是通了。
4. **下载测速**：取前 N 个（默认 10 个）下载测速（默认每 IP 20 MB、时长上限 15 秒、单并发），最后按速度、再按延迟排序。面板里有概览卡片、排名表（延迟/抖动/丢包/TLS/速度条/机房），可复制 CSV、IP 列表、最佳 IP，最近一次结果会保存。

面板默认**不按机房筛选**：延迟和速度都是从你当前网络实测的，排序本身已包含距离和路由影响。命令行 `--full` 仍保留旧的地区筛选（默认亚太，`--region 全部` 关闭）。

## 为什么要验证域名（`--domain`）

2026 年 12 月 1 日的教训：优选 IP `162.159.48.128` 测速很快，但从用户网络连 `rncdn.10jqka.de5.net` 时不通——那个边缘节点不带这个域名的配置。工具原来只测延迟和速度，不验证域名，筛出来的“最快 IP”可能根本不能用。

用法（Go 版和 iSH 脚本版都支持；**默认域名是 `rncdn.10jqka.de5.net`，不传 `--domain` 就验证它**）：

```cmd
cf-opt-ip-windows-amd64.exe
```

```sh
sh cf-opt-ip-ish.sh
```

想验证别的域名就传自定义域名，想跳过验证就传空：

```cmd
cf-opt-ip-windows-amd64.exe --domain example.com
cf-opt-ip-windows-amd64.exe --domain ""
  cf-opt-ip-windows-amd64.exe --targets 104.21.87.236,rncdn.10jqka.de5.net
```

```sh
sh cf-opt-ip-ish.sh --domain example.com
sh cf-opt-ip-ish.sh --domain ""
```

`result.csv` 会多一列 `sni_http`（对该域名返回的 HTTP 状态码），`best.txt` 里每行也会注明 SNI 结果。只在你自己的网络上跑出来的结果才算数，换网（WiFi / 5G）要重跑；传 `--domain ""` 跳过验证时，行为和原来完全一样。

> **注意**：`colo` 是实测出来的落点机房，不是 IP 段本身的归属地。Cloudflare 的 IP 是 anycast，同一个段在全球多个节点同时广播，查 IP 库基本都显示美国；`colo=HKG` 的意思是**你这条连接实际落到了香港机房**。同一个 IP，不同网络连过去落点可能不一样，所以结果只对你自己的网络有效，必须在自己的电脑/手机上跑。

## 文件说明

| 文件 | 说明 |
|---|---|
| `cf-opt-ip-windows-amd64.exe` | Windows 版，单文件，双击打开可视化面板（见下） |
| `cf-opt-ip-ish-386` | iSH（iPhone）版，32 位静态编译（见下） |
| `cf-opt-ip-ish.sh` | iSH 版脚本，纯 shell + curl，不需要任何二进制文件 |
| `main.go`、`engine.go`、`web.go`、`*_test.go`、`go.mod` | Go 源码（Go 1.25，标准库 only，无第三方依赖） |


## Windows 上怎么用

不需要装 Go、Python，不需要管理员权限，Windows 10 / 11 双击就能跑。

- **双击运行 = 可视化面板**：双击 `cf-opt-ip-windows-amd64.exe`，会自动打开浏览器面板（本地地址 `http://127.0.0.1:随机端口/`），左侧调选项、右侧看进度和结果，关掉黑色控制台窗口即退出。面板选项：取样模式（快速扫描/高覆盖/指定目标，自己填 IP 或域名测速，域名先解析成 IP、指定目标全部测速不淘汰）、IPv4/IPv6 网段、每段抽样、探测端口、单次超时、每 IP 探测次数、扫描并发、丢包上限、平均延迟上限、域名验证（开关/域名/路径/候选数）、下载测速（候选/数据量/时长/并发）。配置和最近一次结果保存在浏览器里，下次打开直接看。
- **命令行运行**：传扫描参数或 `--cli` 走命令行，输出 `result.csv` 和 `best.txt`。在文件所在目录按住 Shift 点右键 → “在此处打开 PowerShell / 命令行窗口”，或按 Win+R 输入 `cmd` 后 `cd` 到该目录：
  ```cmd
  cf-opt-ip-windows-amd64.exe --cli
  cf-opt-ip-windows-amd64.exe --full
  cf-opt-ip-windows-amd64.exe --per-range 40
  cf-opt-ip-windows-amd64.exe --region 全部
  cf-opt-ip-windows-amd64.exe --region 欧洲 --top 5
  cf-opt-ip-windows-amd64.exe --ipv6 --top 5
  cf-opt-ip-windows-amd64.exe --domain example.com
  cf-opt-ip-windows-amd64.exe --domain ""
  cf-opt-ip-windows-amd64.exe --targets 104.21.87.236,rncdn.10jqka.de5.net
  cf-opt-ip-windows-amd64.exe --help
  ```

### 命令行参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--gui` | 关闭 | 打开可视化面板（双击不传参数默认就是面板） |
| `--cli` | 关闭 | 强制命令行模式 |
| `--full` | 关闭 | 高覆盖模式：每 /24 段取 1 个代表 IP（约 5956 个）；不加默认快速扫描 |
| `--per-range` | 8 | 快速扫描每段随机取样数（面板默认 40） |
| `--sample` | 1 | 高覆盖每 /24 取样数 |
| `--sample-mode` | random | 高覆盖取样：`random`（每次不同，默认）或 `fixed`（可复现） |
| `--port` | 443 | 探测端口 |
| `--timeout` / `--timeout-ms` | 2 秒 | 单次 TCP 探测超时 |
| `--probes` | 5 | 每 IP 探测次数（算延迟/抖动/丢包） |
| `--concurrency` | 100 | 扫描并发（面板默认 200） |
| `--loss-cap` | 20 | 丢包上限 % |
| `--latency-cap` | 0 | 平均延迟上限 ms，0 不限 |
| `--domain` | rncdn.10jqka.de5.net | SNI 验证域名；传空不验证 |
| `--domain-path` | / | 域名验证路径 |
| `--domain-candidates` | 100 | 域名验证候选数 |
| `--top` | 10 | 测速候选数 |
| `--speed-mb` | 20 | 测速数据量 MB |
| `--speed-timeout` | 15 | 测速时长上限秒 |
| `--speed-concurrency` | 1 | 测速并发 |
| `--region` | 亚太 | 地区筛选（仅命令行；快速扫描默认不筛，除非明确传） |
| `--ipv6` | 关闭 | 同时测试 IPv6 段 |
| `--targets` | 无 | 指定 IP 或域名测速（逗号/空格分隔，可多个；域名先解析成 IP） |
| `--out` | 当前目录 | 输出目录（`result.csv` 和 `best.txt`） |

### 输出文件（命令行模式）

- `result.csv`：`ip,colo,latency_ms,min_latency_ms,jitter_ms,loss_percent,tls_ms,speed_mbps,sni_http`，测速过的 IP 全表。注意：列名是 `speed_mbps`，但数值单位实际是 **MB/s**（兆字节/秒）。
- `best.txt`：前 3 名，每行一个，含 IP、地区、延迟、速度、SNI 结果。
- 控制台会打印排名表：IP、地区/colo、延迟、抖动、丢包、TLS、速度、SNI。
- 面板模式不写文件，结果在页面里复制 CSV / IP 列表 / 最佳 IP。

### 地区（colo）代码是什么意思

`colo` 是 Cloudflare 机场代码，表示 IP 连到的 Cloudflare 节点在哪个城市。常见：

| 代码 | 地区 | 代码 | 地区 |
|---|---|---|---|
| HKG | 香港 | SIN | 新加坡 |
| NRT | 日本东京 | HND | 日本东京（羽田） |
| KIX | 日本大阪 | ICN | 韩国首尔 |
| TPE | 台北 | KHH | 高雄 |
| LAX | 美国洛杉矶 | SJC | 美国圣何塞 |
| SEA | 美国西雅图 | SFO | 美国旧金山 |
| DFW | 美国达拉斯 | ORD | 美国芝加哥 |
| IAD | 美国华盛顿 | LHR | 英国伦敦 |
| FRA | 德国法兰克福 | SYD | 澳大利亚悉尼 |

`--region` 里写代码或中文名都行，如 `--region HKG`、`--region 香港`、`--region HK` 都是香港；`--region 美国` 会映射到 LAX。

## iPhone（iSH）上怎么用

不用打包 IPA、不用签名，在 iPhone 上用免费的 iSH（App Store 里搜 **iSH Shell**）跑。

1. 在 App Store 装 **iSH Shell**。
2. 打开 iSH，等它出现 `~#` 提示符，先装 curl：
   ```
   apk add curl
   ```
3. 下载文件（二选一）：
   - 用 git 拉整个仓库：
     ```
     git clone https://github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip.git
     cd cf-opt-ip
     ```
     没装 git 的话先装：`apk add git`。如果 `git clone` 拉不起来（iSH 里常见），就用下面 curl 直链下载，不用 git 也行。
   - 不用 git，直接用 curl 下单个文件：
     ```
     curl -LO https://raw.githubusercontent.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/main/cf-opt-ip-ish.sh
     curl -LO https://raw.githubusercontent.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/main/cf-opt-ip-ish-386
     chmod +x cf-opt-ip-ish-386
     ```
   - 或者下整个仓库的 zip 包：
     ```
     curl -LO https://codeload.github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/zip/refs/heads/main
     unzip main
     ```
     没装 unzip 的话先装：`apk add unzip`。
4. 跑脚本版（推荐，纯 shell + curl，不需要任何二进制文件），**默认是快速模式**：每 CIDR 随机取 8 个 IP（随机 /24 子段 + 随机主机，共约 120 个，每次运行取样都不同，结果不可复现），**不筛选地区**，几分钟能跑完：
   ```
   sh cf-opt-ip-ish.sh
   ```
   想筛地区就自己加 `--region`，如 `--region 亚太`、`--region HKG`。想跑全样本（每 /24 段取 1 个代表 IP，约 5956 个，默认筛亚太）就加 `--full`，慢很多：
   ```
   sh cf-opt-ip-ish.sh --full
   ```
   或者跑二进制版（快速模式加 `--quick`，默认不筛选地区；不加就是全样本，默认筛亚太）：
   ```
   chmod +x cf-opt-ip-ish-386
   ./cf-opt-ip-ish-386 --quick
   ```
   两个都是默认流程：先测延迟选可用 IP，再按延迟排序取前 10 个测速。

### iSH 常用参数

```
sh cf-opt-ip-ish.sh --region 全部        # 不筛地区
sh cf-opt-ip-ish.sh --region HKG         # 只要香港
sh cf-opt-ip-ish.sh --top 5              # 只测速前 5 个
sh cf-opt-ip-ish.sh --conc 10            # 并发改成 10（更稳，iSH 慢就调低）
sh cf-opt-ip-ish.sh --full               # 全样本：每 /24 段取 1 个（约 5956 个），跑得久
sh cf-opt-ip-ish.sh --domain example.com  # 自定义域名（不传则默认验证 rncdn.10jqka.de5.net）
./cf-opt-ip-ish-386 --quick              # 二进制版快速模式（每 CIDR 取 8 个，约 120 个）
./cf-opt-ip-ish-386 --region 全部 --top 5
./cf-opt-ip-ish-386 --quick --domain example.com  # 自定义域名
```

### iSH 注意事项

- **iSH 只能跑 32 位 x86 程序**，所以二进制必须用 `cf-opt-ip-ish-386`，Windows 的 exe 和 64 位 Linux 版都不能用。
- **慢**：iSH 是 32 位 x86 模拟器，比电脑慢很多。默认快速模式（约 120 个 IP）几分钟能跑完；全样本 5956 个 IP 可能要十几分钟甚至更久。跑的时候 **iSH 必须留在前台，别切出去、别锁屏**，切后台会被系统挂起。
- **先快速验证**：第一次跑可以先只测 40 个 IP，看流程通不通：
  ```
  LIMIT_IPS=40 sh cf-opt-ip-ish.sh --region 全部 --top 2
  ```
  通了再跑全样本。
- 结果文件在当前目录：`result.csv`、`best.txt`，用 `cat best.txt` 就能看。在 iPhone“文件”App 里找到 iSH 的文件夹，也能看到这两个文件（iSH 的家目录是 `/root`）。

## 自己编译

需要 Go 1.25+：

```bash
# Linux 版
go build -o cf-opt-ip-linux .

# Windows 版（交叉编译）
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o cf-opt-ip-windows-amd64.exe .

# iSH 版（32 位静态编译，softfloat 兼容模拟器）
GOARCH=386 GO386=softfloat CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o cf-opt-ip-ish-386 .

# 测试
go vet ./... && go test ./...
```

## 提醒

- 结果只对你自己的网络有效，换个网络（WiFi / 4G / 5G、电信 / 联通）要重新跑。
- 如果手机或电脑走了代理 / VPN，测的是代理那条路的数，不是直连的；平均延迟非常低（如 0.xx ms）就说明走了代理，先关掉代理再测。
- 每次跑的结果都可能不一样，这是正常的：每个 /24 段只取一个代表 IP，网络状况也在变。
