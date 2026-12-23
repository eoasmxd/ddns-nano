# ddns-nano Security Audit Guide

English | [中文审计指南](./AUDIT.zh.md)

`ddns-nano` is designed so any engineer familiar with basic Go can **audit the entire codebase within 5 minutes**, eliminating supply-chain risks and DNS credential leakage.

---

## 1. Dependency Audit (~10 seconds)

Inspect [go.mod](./go.mod):

- Contains only `module github.com/eoasmxd/ddns-nano` and the Go toolchain version.
- **Zero `require` directives** and no `go.sum` file; building downloads zero external packages.

---

## 2. DDNS Core Isolation Audit (~2 minutes)

The core resides in `core/` and consists of three focused files:

1. [core/version.go](./core/version.go):
   - Single string variable returned by `-v`.
2. [core/ip.go](./core/ip.go):
   - Contains no hardcoded probe URLs; queries only the HTTPS URL explicitly passed via `-4 <url>` and/or `-6 <url>`.
   - Validates that the URL uses `https://` with a valid host, disables HTTP proxy env vars (`Proxy: nil`) and keep-alives (`DisableKeepAlives: true`), pins dialing strictly to `tcp4` or `tcp6`, blocks non-HTTPS redirects (max 3), requires 2xx responses, and caps reads to 128 bytes.
   - Accepts only globally routable unicast addresses matching the requested family (rejecting private, loopback, link-local, CGNAT `100.64.0.0/10`, documentation/reserved ranges, IPv4-mapped IPv6, and IPv6 zone IDs).
3. [core/ddns.go](./core/ddns.go):
   - Handles CLI flags (`-d`, `-4 <url>`, `-6 <url>`, `-i`, `-v`), rejects unexpected positional arguments, validates config/URLs upfront before loading provider credentials, normalizes/deduplicates domains, maintains per-stack in-memory IP cache (zero disk I/O), runs the periodic loop (or one-shot with `-i 0`), and exits gracefully on `SIGINT`/`SIGTERM`.
   - Contains no DNS provider logic or credentials; provider credentials in `cmd/<provider>/main.go` are package-private, and only `(fqdn, recordType, ip)` is passed to `DNSProvider.UpsertRecord`.

---

## 3. Single-File Provider Entrypoint Audit (~1 minute per provider)

Review only the `cmd/<provider>/main.go` file you compile (and [docker/Dockerfile](./docker/Dockerfile), which runs binaries as non-root `USER nobody`):

| Entrypoint | Env Vars Read | Sole External Network Destination |
| :--- | :--- | :--- |
| `cmd/manual/main.go` | None | None (user-specified HTTPS IP probe URL(s) via `core/ip.go` only) |
| `cmd/cloudflare/main.go` | `DNS_SECRET`, `DNS_ZONE` | `https://api.cloudflare.com/client/v4/zones/{ZoneID}/dns_records` |
| `cmd/aliyun/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://alidns.aliyuncs.com/` |
| `cmd/dnspod/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://dnspod.tencentcloudapi.com/` |
| `cmd/aws/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://route53.amazonaws.com/2013-04-01/hostedzone/{ZoneID}/rrset` |
| `cmd/gd/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://api.godaddy.com/v1/domains/{Zone}/records/{Type}/{Name}` |
| `cmd/dgon/main.go` | `DNS_SECRET`, `DNS_ZONE` | `https://api.digitalocean.com/v2/domains/{Zone}/records` |
| `cmd/gcloud/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://dns.googleapis.com/dns/v1/projects/{Project}/managedZones/{Zone}/rrsets` (and OAuth2 `token_uri` when SA JSON is used) |
| `cmd/namecheap/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://api.namecheap.com/xml.response` |
| `cmd/azure/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://management.azure.com/subscriptions/.../dnsZones/...` and `https://login.microsoftonline.com/{TenantID}/oauth2/v2.0/token` |
| `cmd/ovh/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | Selected OVH API v1.0 endpoint (`https://eu.api.ovh.com/1.0` by default) |
| `cmd/hetznercloud/main.go` | `DNS_SECRET`, `DNS_ZONE` | `https://api.hetzner.cloud/v1/zones/{Zone}/rrsets` |
| `cmd/duckdns/main.go` | `DNS_SECRET`, `DNS_ZONE` (optional) | `https://www.duckdns.org/update` |
| `cmd/porkbun/main.go` | `DNS_ID`, `DNS_SECRET`, `DNS_ZONE` | `https://api.porkbun.com/api/json/v3/dns/...` |
| `cmd/namesilo/main.go` | `DNS_SECRET`, `DNS_ZONE` | `https://www.namesilo.com/api/` |
| `cmd/vultr/main.go` | `DNS_SECRET`, `DNS_ZONE` | `https://api.vultr.com/v2/domains/{Zone}/records` |

All provider entrypoints perform only A/AAAA record queries, creation, or in-place updates (plus OAuth2 token exchange where required), with zero telemetry or cross-provider traffic. Because the official Namecheap API only supports full-zone replacement, `cmd/namecheap/main.go` performs read-modify-write via `getHosts` / `setHosts` while preserving existing records and `EmailType`.

---

## 4. Optional Cloudflare Worker Audit (~30 seconds)

Inspect [worker/index.js](./worker/index.js) and [.github/workflows/deploy-worker.yml](./.github/workflows/deploy-worker.yml):

- **Zero JS dependencies**: Standalone ES Module with no `package.json` or lockfile.
- **No outbound traffic or storage**: Accepts only `GET` and `HEAD` on `/`, echoes `CF-Connecting-IP` as `text/plain` with `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`, and rejects all other paths/methods.
- **Manual-only deployment**: Triggers only on `workflow_dispatch` with `contents: read`, using `CLOUDFLARE_API_TOKEN`, `CLOUDFLARE_ACCOUNT_ID`, and optional single hostname `CLOUDFLARE_WORKER_DOMAIN` (validated and lowercased before disabling `workers_dev`/`preview_urls` and adding a `custom_domain = true` route).
