# ddns-nano-ip（Cloudflare Worker）

[English](./README.md) | 中文文档

一个零外部依赖、极简可审计的 Cloudflare Worker 脚本，用于以纯文本（`text/plain`）形式回显访问者的公网 IP 地址，专为与 `ddns-nano` 搭配作为自建 HTTPS 探测源而设计。

---

## 一、 接口行为

- **允许方法**：仅允许 `GET`、`HEAD`（其余方法返回 `405 Method Not Allowed`）。
- **允许路径**：仅响应根路径 `/`（其余路径返回 `404 Not Found`）。
- **返回内容**：以纯文本返回 `CF-Connecting-IP`（`Content-Type: text/plain; charset=utf-8`、`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`）；缺少该头时返回 `400 Bad Request`。
- **天然双栈**：Cloudflare Workers 同时支持 IPv4 与 IPv6，配合 `ddns-nano` 的 `tcp4`/`tcp6` 直连，同一个 URL 可同时用于 `-4` 和 `-6`。

---

## 二、 通过 GitHub Actions 一键发布（推荐）

仓库已内置 [.github/workflows/deploy-worker.yml](../.github/workflows/deploy-worker.yml)，支持通过 `workflow_dispatch` 手动一键部署。

### 步骤 1：创建 Cloudflare API Token

前往 Cloudflare 控制台（**个人资料 → API 令牌 → 创建令牌**），可直接基于官方 **Edit Cloudflare Workers** 模板创建（并将资源范围限定到当前账户与目标主域名），或手动授予以下权限：

| 作用域 | 权限 | 说明 |
| :--- | :--- | :--- |
| 账户（Account） | `Workers Scripts: Edit`（编辑 Workers 脚本） | 始终必需 |
| 区域（Zone） | `Workers Routes: Edit`（目标主域名 Workers 路由编辑权限） | 配置 `CLOUDFLARE_WORKER_DOMAIN` 时必需 |
| 区域（Zone） | `DNS: Edit`（目标主域名 DNS 编辑权限） | 配置 `CLOUDFLARE_WORKER_DOMAIN` 时必需 |
| 区域（Zone） | `SSL and Certificates: Edit`（目标主域名 SSL 证书编辑权限） | 配置 `CLOUDFLARE_WORKER_DOMAIN` 时必需 |

### 步骤 2：配置 GitHub 仓库 Secrets

进入仓库 **Settings → Secrets and variables → Actions → New repository secret**，添加以下机密变量：

| Secret 名称 | 是否必填 | 说明 |
| :--- | :--- | :--- |
| `CLOUDFLARE_API_TOKEN` | 必填 | 步骤 1 创建的 Cloudflare API Token |
| `CLOUDFLARE_ACCOUNT_ID` | 必填 | Cloudflare 账户 ID（可在 Workers & Pages 概览页右侧查看） |
| `CLOUDFLARE_WORKER_DOMAIN` | 可选 | 单个自定义域名（如 `ip.example.com`，所属主域名需在当前 Cloudflare 账户下）。配置后工作流会自动绑定 `custom_domain = true` 并同时关闭 `workers_dev` 与 `preview_urls`；未配置则默认发布到 `https://ddns-nano-ip.<子域>.workers.dev/`。 |

### 步骤 3：触发发布

在 GitHub 仓库进入 **Actions** 页面 → 选择 **Deploy Worker** → 点击 **Run workflow** 即可一键发布。

---

## 三、 本地使用 Wrangler 手动发布

1. （可选）如需绑定自定义域名，取消注释并修改 [wrangler.toml](./wrangler.toml) 中的 `routes`，将 `workers_dev` 改为 `false` 并补充 `preview_urls = false`。
2. 在 `worker/` 目录下执行：

```bash
cd worker
npx wrangler login
npx wrangler deploy
```

---

## 四、 与 `ddns-nano` 搭配使用

将部署好的 Worker HTTPS 地址直接传入 `-4` 和/或 `-6`：

```bash
# 仅 IPv4
./ddns-cf -4 "https://ip.example.com/" -d "home.example.com"

# IPv4 + IPv6 双栈（直接共用同一个 Worker URL）
./ddns-cf -4 "https://ip.example.com/" -6 "https://ip.example.com/" -d "home.example.com"
```
