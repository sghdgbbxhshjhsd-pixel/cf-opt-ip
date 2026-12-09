# cf-opt-ip · Cloudflare IP 优选工具

一个单文件命令行工具：拉取 Cloudflare 官方 IP 段，全样本测延迟、筛地区、再测速，帮你挑出**当前网络下**最快的 Cloudflare IP。

## 下载

在仓库首页右侧的 **[Releases（发行版）](https://github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/releases)** 里下载，最新版是 [v1.5.1](https://github.com/sghdgbbxhshjhsd-pixel/cf-opt-ip/releases/tag/v1.5.1)：

| 文件 | 用在哪 | 怎么用 |
|---|---|---|
| `cf-opt-ip-windows-amd64.exe` | Windows 电脑（64 位） | 双击就能跑 |
| `cf-opt-ip-windows-386.exe` | Windows 电脑（32 位） | 双击就能跑 |
| `cf-opt-ip-ish-386` | iPhone（iSH） | iSH 里 `chmod +x` 后直接跑 |
| `cf-opt-ip-ish.sh` | iPhone（iSH） | iSH 里 `sh cf-opt-ip-ish.sh`，纯 shell + curl，不需要任何二进制文件 |

详细用法往下看。

流程分三步走：

1. **第 1 步，测延迟选可用 IP**：从 `https://www.cloudflare.com/ips-v4` 拉取官方 IPv4 段（失败时用 `https://api.cloudflare.com/client/v4/ips` 备用接口），**默认是快速模式（和 iSH 脚本一致）：每 CIDR 随机取 8 个 IP，共约 120 个，每次运行取样都不同**；想跑全样本就加 `--full`，把每个段拆成 /24 子段，每个 /24 随机取 1 个代表 IP（默认随机取样，每次运行都不同；想固定下来可复现就加 `--sample-mode fixed`），15 个官方段共覆盖 5956 个 /24 段。每个 IP 直连 TCP 443 测延迟，再请求 `https://<IP>/cdn-cgi/trace`（Host / SNI 均为 `speed.cloudflare.com`）拿到 `colo=` 机场代码，两个都失败的 IP 直接丢弃。
2. **第 2 步，筛地区**：全样本模式默认只留**亚太热门地区**：香港 HKG、新加坡 SIN、日本东京 NRT/HND、日本大阪 KIX、韩国首尔 ICN，共 6 个机场码；快速模式默认不筛地区（除非你自己传 `--region`）。
3. **第 2.5 步，验证域名 SNI（默认对 `rncdn.10jqka.de5.net`；传 `--domain ""` 则跳过）**：按延迟从低到高，对每个候选 IP 做一次 SNI 握手（`curl --resolve "域名:443:IP" https://域名/`），只保留返回 200/301/302/400 的 IP。WS 节点对 `GET /` 回 400 就是通了；403、超时、握手失败的直接丢弃。最多验 100 个候选，凑够 `--top` 个能通的为止。
4. **第 3 步，按延迟排序再测速**：亚太 IP 按延迟从低到高排，取前 N 个（默认 10 个），每个下载 20 MB（`speed.cloudflare.com/__down?bytes=20000000`，单 IP 上限 15 秒），算出 MB/s，最后按速度、再按延迟排序输出。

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
| `cf-opt-ip-windows-amd64.exe` | Windows 版，单文件，双击就能跑（见下） |
| `cf-opt-ip-ish-386` | iSH（iPhone）版，32 位静态编译（见下） |
| `cf-opt-ip-ish.sh` | iSH 版脚本，纯 shell + curl，不需要任何二进制文件 |
| `main.go`、`main_test.go`、`go.mod` | Go 源码（Go 1.25，标准库 only，无第三方依赖） |

## Windows 上怎么用

不需要装 Go、Python，不需要管理员权限，Windows 10 / 11 双击就能跑。

- **双击运行**：直接双击 `cf-opt-ip-windows-amd64.exe`，全部用默认值（快速模式约 120 个 IP、默认不筛地区、测速前 10 个，和 iSH 脚本一致），几分钟跑完，跑完按回车退出。同目录下生成 `result.csv` 和 `best.txt`。想跑全样本（约 5956 个 IP、默认筛亚太）就加 `--full`，跑得更久。
- **命令行运行**：在文件所在目录按住 Shift 点右键 → “在此处打开 PowerShell / 命令行窗口”，或按 Win+R 输入 `cmd` 后 `cd` 到该目录：
  ```cmd
  cf-opt-ip-windows-amd64.exe
  cf-opt-ip-windows-amd64.exe --full
  cf-opt-ip-windows-amd64.exe --region 全部
  cf-opt-ip-windows-amd64.exe --region 欧洲 --top 5
  cf-opt-ip-windows-amd64.exe --region HKG,SIN --top 5
  cf-opt-ip-windows-amd64.exe --region 香港 --top 10
  cf-opt-ip-windows-amd64.exe --ipv6 --top 5
  cf-opt-ip-windows-amd64.exe --full --sample-mode fixed
  cf-opt-ip-windows-amd64.exe --help
  ```

### 参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--region` | 亚太 | 地区筛选：地区组（`亚太`、`欧洲`、`北美`）、机场代码（`HKG,SIN`）、中文名（`香港`），`--region 全部` 不筛选 |
| `--top` | 10 | 测速的 IP 数量（按延迟取前 N 个） |
| `--sample` | 1 | 每个 /24 段取样的代表 IP 数；改成 2 就是每个 /24 取 2 个（约 11912 个 IP），跑得更久 |
| `--sample-mode` | random | 全样本取样模式：`random`（每 /24 随机取代表 IP，每次运行都不同，默认）和 `fixed`（固定均匀取点，每次运行结果相同，可复现）；只影响全样本模式，快速模式始终随机 |
| `--quick` | 关闭 | 快速模式：每 CIDR 随机取样 8 个 IP（共约 120 个，每次运行都不同，结果不可复现），适合 iSH 等慢速环境；默认不筛选地区（现在默认就是快速模式，加不加 `--quick` 一样） |
| `--full` | 关闭 | 全样本模式：每 /24 段取 1 个代表 IP（约 5956 个），默认筛亚太；不加 `--full` 时默认是快速模式；和 `--quick` 同时传时以 `--full` 为准 |
| `--timeout` | 2 | TCP 连接超时（秒） |
| `--out` | 当前目录 | 输出目录（`result.csv` 和 `best.txt`） |
| `--ipv6` | 关闭 | 同时测试 Cloudflare IPv6 段 |
| `--domain` | rncdn.10jqka.de5.net | SNI 验证域名：只保留对这个域名能通的 IP；WS 节点回 400 即为通。传自定义域名则验证那个；传空则不验证 |

### 输出文件

- `result.csv`：`ip,colo,latency_ms,speed_mbps`，测速过的 IP 全表。注意：列名是 `speed_mbps`，但数值单位实际是 **MB/s**（兆字节/秒）。
- `best.txt`：前 3 名，每行一个，含 IP、地区、延迟、速度。
- 控制台会打印排名表：IP、地区/colo、延迟 ms、速度 MB/s。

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
