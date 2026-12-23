# ddns-nano

[English](./README.md) | 中文文档

基于 **Go 纯标准库（零第三方依赖）**、**IPv4/IPv6 独立控制**、**按需单文件入口** 以及 **极致可审查性** 构建的极简 DDNS 客户端。

---

## 一、 工程目录与核心特点

```text
github.com/eoasmxd/ddns-nano/
├── go.mod                      # 仅声明 module 与 Go 版本，零外部依赖
├── README.md                   # 英文主文档
├── README.zh.md                # 中文说明文档
├── AUDIT.md                    # 英文安全审计指南
├── AUDIT.zh.md                 # 中文安全审计指南
├── core/                       # [DDNS 内核] 纯标准库实现
│   ├── version.go              # 版本号单一定义来源
│   ├── ip.go                   # 单源 HTTPS 公网 IP 探测、URL 校验与公网地址过滤
│   └── ddns.go                 # 参数解析、定时循环与内存 IP 缓存、DNSProvider 接口
├── cmd/                        # [主入口层] 每个目录是一个独立可审计的单文件程序
│   ├── manual/main.go          # 零 API 依赖：仅探测公网 IP 并打印拟更新记录
│   ├── cloudflare/main.go      # Cloudflare API v4 Token 驱动入口
│   ├── aliyun/main.go          # 阿里云云解析 Alidns (HMAC-SHA1) 驱动入口
│   ├── dnspod/main.go          # 腾讯云 DNSPod API v3 (TC3-HMAC-SHA256) 驱动入口
│   └── ...                     # 其余 12 个云厂商单文件入口（见下表）
└── worker/                     # [可选探测端] 零依赖 Cloudflare Worker 公网 IP 回显服务
    ├── index.js                # 纯文本公网 IP 回显脚本（仅允许 GET/HEAD /）
    ├── wrangler.toml           # Wrangler 默认部署配置
    ├── README.md               # Worker 英文部署说明
    └── README.zh.md            # Worker 中文部署说明
```

- **零供应链风险**：`go.mod` 无任何 `require`，完全基于 Go 标准库实现。
- **内核与驱动严格隔离**：`core/` 不含任何云厂商逻辑；各 `cmd/<provider>/main.go` 凭证字段包级私有，按需编译独立单二进制。
- **幂等记录更新**：每次更新前查询远端记录——一致则跳过，单条不同则原地更新（保留原 TTL 及 Cloudflare `proxied`、阿里云/DNSPod 线路等属性），不存在则创建，存在多条同类型记录则报错跳过。（DuckDNS 无查询接口，直接幂等提交。）
- **定时循环与容错隔离**：默认每 `5m` 轮询并按协议栈在内存中缓存 IP（无本地状态文件），亦支持 `-i 0` 单次执行。单个协议栈或域名失败不阻断其余更新。

---

## 二、 快速开始

所有入口的二进制命名规则见 [Makefile](./Makefile)。

### 方式一：源码按需编译（推荐用于自主审计）

```bash
go build -o ddns-cf ./cmd/cloudflare
# 或一次性编译全部入口到 bin/ 目录
make build
```

### 方式二：下载预编译二进制

前往 [GitHub Releases](https://github.com/eoasmxd/ddns-nano/releases) 下载对应平台的压缩包（`ddns-nano_<version>_<os>_<arch>.tar.gz` 或 `.zip`），解压后直接运行所需的 `ddns-<provider>` 二进制。

### 方式三：Docker 镜像

官方多架构镜像（`ghcr.io/eoasmxd/ddns-nano:latest`、`docker.io/eoasmxd/ddns-nano:latest`）内置全部 `ddns-<provider>` 入口，以非 root 用户（`nobody`）运行：

```bash
docker run -d --restart unless-stopped --network host \
  -e DNS_SECRET="你的_Cloudflare_API_Token" \
  -e DNS_ZONE="你的_Zone_ID" \
  ghcr.io/eoasmxd/ddns-nano:latest \
  ddns-cf -4 "https://ipv4.icanhazip.com/" -6 "https://ipv6.icanhazip.com/" -d "home.example.com"
```

### 运行示例

```bash
# 手动调试模式（仅探测公网 IP 并打印拟更新记录，不调用任何 DNS API）
./ddns-manual -4 "https://ipv4.icanhazip.com/" -6 "https://ipv6.icanhazip.com/" -d "example.com,home.example.com"

# Cloudflare 示例（其余服务商按下方环境变量表替换即可）
export DNS_SECRET="你的_Cloudflare_API_Token"
export DNS_ZONE="你的_Zone_ID"
./ddns-cf -4 "https://ipv4.icanhazip.com/" -d "home.example.com"
```

---

## 三、 统一环境变量对照

所有 API 入口统一使用 `DNS_ID`、`DNS_SECRET`、`DNS_ZONE`：

| DNS 服务商 | `DNS_ID` | `DNS_SECRET` | `DNS_ZONE` |
| :--- | :--- | :--- | :--- |
| Cloudflare (`cmd/cloudflare`) | 无需设置 | Cloudflare API Token | Zone ID |
| 阿里云 DNS (`cmd/aliyun`) | AccessKeyId | AccessKeySecret | 主域名（如 `example.com`） |
| 腾讯云 DNSPod (`cmd/dnspod`) | SecretId | SecretKey | 主域名（如 `example.com`） |
| AWS Route 53 (`cmd/aws`) | AWS Access Key ID | AWS Secret Access Key | Hosted Zone ID（如 `Z123456`） |
| GoDaddy (`cmd/gd`) | API Key | API Secret | 主域名（如 `example.com`） |
| DigitalOcean (`cmd/dgon`) | 无需设置 | DigitalOcean API Token | 主域名（如 `example.com`） |
| Google Cloud DNS (`cmd/gcloud`) | GCP Project ID | OAuth2 Bearer Token 或 Service Account JSON | Managed Zone 名称 |
| Namecheap (`cmd/namecheap`) | `ApiUser:ClientIp`（省略 IP 时默认 `127.0.0.1`） | Namecheap API Key | 主域名（如 `example.com`） |
| Microsoft Azure DNS (`cmd/azure`) | `TenantID/ClientID` | Client Secret | `SubscriptionID/ResourceGroup/ZoneName` |
| OVHcloud (`cmd/ovh`) | Application Key (`AK`) | `ApplicationSecret:ConsumerKey` (`AS:CK`) | 主域名（或 `ovh-us/example.com` 指定端点） |
| Hetzner Cloud DNS (`cmd/hetznercloud`) | 无需设置 | Hetzner Cloud API Token | 主域名（如 `example.com`） |
| DuckDNS (`cmd/duckdns`) | 无需设置 | DuckDNS Token | 可选，主域名（不设则从 `-d` 自动提取） |
| Porkbun (`cmd/porkbun`) | API Key | Secret API Key | 主域名（如 `example.com`） |
| NameSilo (`cmd/namesilo`) | 无需设置 | NameSilo API Key | 主域名（如 `example.com`） |
| Vultr (`cmd/vultr`) | 无需设置 | Vultr API Key | 主域名（如 `example.com`） |

---

## 四、 命令行参数与探测约束

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `-d` | 必填 | 逗号分隔的域名列表，如 `example.com,home.example.com` |
| `-4` | 空 | IPv4（`A` 记录）公网 IP 探测 HTTPS 地址，传入即启用 IPv4 更新 |
| `-6` | 空 | IPv6（`AAAA` 记录）公网 IP 探测 HTTPS 地址，传入即启用 IPv6 更新 |
| `-i` | `5m` | 定时轮询间隔（Go Duration 格式，如 `5m`、`30s`、`1h`）；设为 `0` 时仅执行单次后退出 |
| `-v` | `false` | 打印版本号并退出 |

- **必填校验**：必须指定 `-d` 以及 `-4 <url>`、`-6 <url>` 中的至少一个（存在多余位置参数会直接报错）。
- **循环与缓存**：`-i > 0` 时启动即执行首轮同步，之后每轮结束等待设定间隔。各协议栈仅在全部域名更新成功后才刷新内存 IP 缓存；IP 未变化时静默跳过 DNS API 调用，失败协议栈在下轮自动重试。收到 `SIGINT`/`SIGTERM` 时优雅退出。配合外部 `cron` / `systemd timer` 请传入 `-i 0`（出错时以非 0 退出）。
- **探测地址**：程序不内置任何探测源；上方 `icanhazip.com` 仅为示例，可替换为任意返回纯文本公网 IP 的 `https://` 接口。探测请求忽略代理环境变量、按协议栈强制 `tcp4`/`tcp6` 直连，并仅接受对应协议族的全球公网单播 IP（完整安全约束见 [AUDIT.zh.md](./AUDIT.zh.md)）。

---

## 五、 自建 Cloudflare Worker 公网 IP 探测源

如需脱离第三方 IP 探测服务，可通过 [.github/workflows/deploy-worker.yml](./.github/workflows/deploy-worker.yml) 一键发布仓库内置的零依赖 Worker（[worker/](./worker/)）：

1. 在 GitHub 仓库 Secrets 中配置 `CLOUDFLARE_API_TOKEN`、`CLOUDFLARE_ACCOUNT_ID`（以及可选单域名 `CLOUDFLARE_WORKER_DOMAIN`，配置后自动绑定自定义域名并关闭 `workers_dev` 与 `preview_urls`）。
2. 进入 **Actions → Deploy Worker → Run workflow** 一键发布。
3. 将部署后的 HTTPS 地址同时传给 `-4` 和 `-6`（Cloudflare Workers 原生支持双栈）：

```bash
./ddns-cf -4 "https://ip.example.com/" -6 "https://ip.example.com/" -d "home.example.com"
```

API Token 权限与本地 Wrangler 部署步骤见 [worker/README.zh.md](./worker/README.zh.md)。
