# ddns-nano 安全审计指南

[English](./AUDIT.md) | 中文审计指南

`ddns-nano` 的设计目标是让具备基础 Go 阅读能力的开发者在 **5 分钟内完成全量安全审计**，消除供应链风险与 DNS 凭证泄露隐患。

---

## 一、 外部依赖审计（耗时：10 秒）

检查 [go.mod](./go.mod)：

- 仅包含 `module github.com/eoasmxd/ddns-nano` 与 Go 版本声明。
- **无任何 `require` 块**，不存在 `go.sum`，编译过程不下载任何第三方包。

---

## 二、 DDNS 内核隔离性审计（耗时：2 分钟）

内核位于 `core/` 目录，仅包含三个文件：

1. [core/version.go](./core/version.go)：
   - 仅定义 `-v` 输出的程序版本号。
2. [core/ip.go](./core/ip.go)：
   - 不内置任何硬编码探测地址，仅请求通过 `-4 <url>` 和/或 `-6 <url>` 显式传入的 HTTPS 地址。
   - 校验地址必须为包含有效主机名的 `https://` URL，显式禁用代理环境变量（`Proxy: nil`）与长连接（`DisableKeepAlives: true`），强制 `tcp4`/`tcp6` 直连拨号，禁止非 HTTPS 重定向（最多 3 次），仅接受 2xx 响应，响应体读取上限 128 字节。
   - 仅接受匹配目标协议族的全球公网单播地址（拒绝私网、回环、链路本地、CGNAT `100.64.0.0/10`、文档/保留段、IPv4-mapped IPv6 及带 Zone ID 的 IPv6）。
3. [core/ddns.go](./core/ddns.go)：
   - 负责解析 `-d`、`-4 <url>`、`-6 <url>`、`-i`、`-v` 参数并拦截多余位置参数，在读取服务商凭证前完成入参与 URL 校验；规范化去重域名、按协议栈维护纯内存 IP 缓存（零本地磁盘读写）、编排定时循环（或 `-i 0` 单次执行）以及响应 `SIGINT`/`SIGTERM` 优雅退出。
   - 不包含任何云厂商逻辑；各 `cmd/<provider>/main.go` 凭证字段均为包级私有，内核仅向 `DNSProvider.UpsertRecord` 传递 `(fqdn, recordType, ip)`。

---

## 三、 按需审计单文件 DNS 入口（耗时：1 分钟/入口）

只需审查自己编译的 `cmd/<provider>/main.go`（容器运行时见 [docker/Dockerfile](./docker/Dockerfile)，以非 root `USER nobody` 运行）：

| 入口文件 | 读取环境变量 | 唯一外部网络目标 |
| :--- | :--- | :--- |
| `cmd/manual/main.go` | 无 | 无（仅访问用户通过 `-4`/`-6` 传入的 HTTPS 探测地址） |
| `cmd/cloudflare/main.go` | `DNS_SECRET`、`DNS_ZONE` | `https://api.cloudflare.com/client/v4/zones/{ZoneID}/dns_records` |
| `cmd/aliyun/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://alidns.aliyuncs.com/` |
| `cmd/dnspod/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://dnspod.tencentcloudapi.com/` |
| `cmd/aws/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://route53.amazonaws.com/2013-04-01/hostedzone/{ZoneID}/rrset` |
| `cmd/gd/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://api.godaddy.com/v1/domains/{Zone}/records/{Type}/{Name}` |
| `cmd/dgon/main.go` | `DNS_SECRET`、`DNS_ZONE` | `https://api.digitalocean.com/v2/domains/{Zone}/records` |
| `cmd/gcloud/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://dns.googleapis.com/dns/v1/projects/{Project}/managedZones/{Zone}/rrsets`（使用 SA JSON 时含 OAuth2 `token_uri`） |
| `cmd/namecheap/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://api.namecheap.com/xml.response` |
| `cmd/azure/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://management.azure.com/subscriptions/.../dnsZones/...` 及 `https://login.microsoftonline.com/{TenantID}/oauth2/v2.0/token` |
| `cmd/ovh/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | 所选 OVH API v1.0 端点（默认 `https://eu.api.ovh.com/1.0`） |
| `cmd/hetznercloud/main.go` | `DNS_SECRET`、`DNS_ZONE` | `https://api.hetzner.cloud/v1/zones/{Zone}/rrsets` |
| `cmd/duckdns/main.go` | `DNS_SECRET`、`DNS_ZONE`（可选） | `https://www.duckdns.org/update` |
| `cmd/porkbun/main.go` | `DNS_ID`、`DNS_SECRET`、`DNS_ZONE` | `https://api.porkbun.com/api/json/v3/dns/...` |
| `cmd/namesilo/main.go` | `DNS_SECRET`、`DNS_ZONE` | `https://www.namesilo.com/api/` |
| `cmd/vultr/main.go` | `DNS_SECRET`、`DNS_ZONE` | `https://api.vultr.com/v2/domains/{Zone}/records` |

所有入口均仅执行 A/AAAA 记录查询、创建或原地更新（及 OAuth2 令牌换取），无任何遥测或跨厂商通信。因 Namecheap 官方 API 仅支持整区覆盖，`cmd/namecheap/main.go` 通过 `getHosts` / `setHosts` 读改写并保留既有记录与 `EmailType`。

---

## 四、 可选 Cloudflare Worker 探测端审计（耗时：30 秒）

检查 [worker/index.js](./worker/index.js) 与 [.github/workflows/deploy-worker.yml](./.github/workflows/deploy-worker.yml)：

- **零 JS 依赖**：独立纯 ES Module，无 `package.json` 或锁文件。
- **无出站请求与持久化**：仅接受 `GET` 与 `HEAD` 访问 `/`，以 `text/plain`、`Cache-Control: no-store`、`X-Content-Type-Options: nosniff` 回显 `CF-Connecting-IP`，拒绝其余路径与方法。
- **仅手动触发部署**：仅允许 `workflow_dispatch` 触发且权限收敛为 `contents: read`，读取 `CLOUDFLARE_API_TOKEN`、`CLOUDFLARE_ACCOUNT_ID` 及可选单域名 `CLOUDFLARE_WORKER_DOMAIN`（校验并转小写后关闭 `workers_dev` 与 `preview_urls`，再注入 `custom_domain = true` 路由）。
