# ddns-nano

English | [中文文档](./README.zh.md)

A minimal DDNS client built exclusively with the **Go standard library (zero third-party dependencies)**, focused on **independent IPv4/IPv6 control**, **on-demand single-file entrypoints**, and **rapid code auditability**.

---

## 1. Architecture & Highlights

```text
github.com/eoasmxd/ddns-nano/
├── go.mod                      # Module declaration only; zero external dependencies
├── README.md                   # English documentation (primary)
├── README.zh.md                # Chinese documentation
├── AUDIT.md                    # English security audit guide (primary)
├── AUDIT.zh.md                 # Chinese security audit guide
├── core/                       # [DDNS Core] Pure standard-library implementation
│   ├── version.go              # Single source of truth for version string
│   ├── ip.go                   # Single-endpoint HTTPS IP probe, URL & public-IP guard
│   └── ddns.go                 # CLI parsing, periodic loop & IP cache, DNSProvider interface
├── cmd/                        # [Entrypoints] Standalone auditable single-file binaries
│   ├── manual/main.go          # Zero API dependencies: prints detected record updates only
│   ├── cloudflare/main.go      # Cloudflare API v4 Token provider
│   ├── aliyun/main.go          # Aliyun Alidns (HMAC-SHA1) provider
│   ├── dnspod/main.go          # Tencent Cloud DNSPod API v3 (TC3-HMAC-SHA256) provider
│   └── ...                     # 12 additional provider entrypoints (see table below)
└── worker/                     # [Optional IP Probe] Zero-dependency Cloudflare Worker
    ├── index.js                # Plain-text public IP echo (GET/HEAD / only)
    ├── wrangler.toml           # Default Wrangler deployment config
    ├── README.md               # Worker deployment guide (English)
    └── README.zh.md            # Worker deployment guide (Chinese)
```

- **Zero Supply-Chain Risk**: `go.mod` has zero `require` statements and relies solely on the Go standard library.
- **Strict Core Isolation**: `core/` contains no DNS provider domains or API logic; each `cmd/<provider>/main.go` keeps credentials package-private and builds into a standalone binary.
- **Idempotent Record Upserts**: Queries existing records before writing—skips unchanged records, updates single records in place (preserving TTL and provider-specific attributes such as Cloudflare `proxied` or Aliyun/DNSPod line), creates missing records, and errors without modifying when multiple same-type records exist. (DuckDNS has no query API and submits idempotent updates directly.)
- **Periodic Loop & Fault Isolation**: Defaults to polling every `5m` with an in-memory per-stack IP cache (no local state files), or `-i 0` for one-shot runs. Single-stack or single-domain failures do not block remaining updates.

---

## 2. Quick Start

Binary names for all entrypoints are listed in [Makefile](./Makefile).

### Option 1: Build from Source (Recommended for Self-Audit)

```bash
go build -o ddns-cf ./cmd/cloudflare
# Or build all entrypoints into bin/
make build
```

### Option 2: Prebuilt Binaries

Download an archive (`ddns-nano_<version>_<os>_<arch>.tar.gz` or `.zip`) from [GitHub Releases](https://github.com/eoasmxd/ddns-nano/releases), extract it, and run the desired `ddns-<provider>` binary.

### Option 3: Docker Image

Multi-arch images (`ghcr.io/eoasmxd/ddns-nano:latest`, `docker.io/eoasmxd/ddns-nano:latest`) include all `ddns-<provider>` binaries and run as non-root (`nobody`):

```bash
docker run -d --restart unless-stopped --network host \
  -e DNS_SECRET="your_cloudflare_api_token" \
  -e DNS_ZONE="your_zone_id" \
  ghcr.io/eoasmxd/ddns-nano:latest \
  ddns-cf -4 "https://ipv4.icanhazip.com/" -6 "https://ipv6.icanhazip.com/" -d "home.example.com"
```

### Usage Examples

```bash
# Manual / dry-run mode (prints detected IP updates without calling any DNS API)
./ddns-manual -4 "https://ipv4.icanhazip.com/" -6 "https://ipv6.icanhazip.com/" -d "example.com,home.example.com"

# Cloudflare (set environment variables per the table below for any other provider)
export DNS_SECRET="your_cloudflare_api_token"
export DNS_ZONE="your_zone_id"
./ddns-cf -4 "https://ipv4.icanhazip.com/" -d "home.example.com"
```

---

## 3. Unified Environment Variables

All API-based entrypoints share `DNS_ID`, `DNS_SECRET`, and `DNS_ZONE`:

| DNS Provider | `DNS_ID` | `DNS_SECRET` | `DNS_ZONE` |
| :--- | :--- | :--- | :--- |
| Cloudflare (`cmd/cloudflare`) | Not required | Cloudflare API Token | Zone ID |
| Aliyun DNS (`cmd/aliyun`) | AccessKeyId | AccessKeySecret | Apex domain (e.g. `example.com`) |
| Tencent Cloud DNSPod (`cmd/dnspod`) | SecretId | SecretKey | Apex domain (e.g. `example.com`) |
| AWS Route 53 (`cmd/aws`) | AWS Access Key ID | AWS Secret Access Key | Hosted Zone ID (e.g. `Z123456`) |
| GoDaddy (`cmd/gd`) | API Key | API Secret | Apex domain (e.g. `example.com`) |
| DigitalOcean (`cmd/dgon`) | Not required | DigitalOcean API Token | Apex domain (e.g. `example.com`) |
| Google Cloud DNS (`cmd/gcloud`) | GCP Project ID | OAuth2 Bearer Token or Service Account JSON | Managed Zone name |
| Namecheap (`cmd/namecheap`) | `ApiUser:ClientIp` (defaults to `127.0.0.1` if omitted) | Namecheap API Key | Apex domain (e.g. `example.com`) |
| Microsoft Azure DNS (`cmd/azure`) | `TenantID/ClientID` | Client Secret | `SubscriptionID/ResourceGroup/ZoneName` |
| OVHcloud (`cmd/ovh`) | Application Key (`AK`) | `ApplicationSecret:ConsumerKey` (`AS:CK`) | Apex domain (or `ovh-us/example.com` with endpoint) |
| Hetzner Cloud DNS (`cmd/hetznercloud`) | Not required | Hetzner Cloud API Token | Apex domain (e.g. `example.com`) |
| DuckDNS (`cmd/duckdns`) | Not required | DuckDNS Token | Optional, domain (auto-extracted from `-d` if unset) |
| Porkbun (`cmd/porkbun`) | API Key | Secret API Key | Apex domain (e.g. `example.com`) |
| NameSilo (`cmd/namesilo`) | Not required | NameSilo API Key | Apex domain (e.g. `example.com`) |
| Vultr (`cmd/vultr`) | Not required | Vultr API Key | Apex domain (e.g. `example.com`) |

---

## 4. CLI Flags & Probe Constraints

| Flag | Default | Description |
| :--- | :--- | :--- |
| `-d` | Required | Comma-separated list of domains (e.g. `example.com,home.example.com`) |
| `-4` | Empty | HTTPS probe URL for IPv4 (`A` record) detection and update |
| `-6` | Empty | HTTPS probe URL for IPv6 (`AAAA` record) detection and update |
| `-i` | `5m` | Polling interval (Go duration, e.g. `5m`, `30s`, `1h`); `0` for one-shot mode |
| `-v` | `false` | Print version and exit |

- **Required flags**: `-d` and at least one of `-4 <url>` or `-6 <url>` must be specified (unexpected positional arguments are rejected).
- **Loop & cache**: With `-i > 0`, `ddns-nano` syncs immediately on startup and waits the configured interval after each pass. Each stack caches its last fully synced IP in memory and silently skips DNS API calls while unchanged; failed stacks retry on the next pass. `SIGINT`/`SIGTERM` trigger graceful shutdown. Use `-i 0` for one-shot `cron` / `systemd timer` runs (exits non-zero on error).
- **Probe URLs**: No probe URLs are hardcoded; the `icanhazip.com` URLs above are examples only and can be replaced with any plain-text HTTPS endpoint returning your public IP. Probes ignore proxy env vars, pin dialing to `tcp4`/`tcp6`, and accept only globally routable unicast IPs matching the requested family (see [AUDIT.md](./AUDIT.md) for full security constraints).

---

## 5. Self-Hosted Cloudflare Worker IP Probe

To avoid relying on third-party IP services, deploy the zero-dependency Cloudflare Worker in [worker/](./worker/) via [.github/workflows/deploy-worker.yml](./.github/workflows/deploy-worker.yml):

1. Set `CLOUDFLARE_API_TOKEN` and `CLOUDFLARE_ACCOUNT_ID` in GitHub Repository Secrets (plus optional single hostname `CLOUDFLARE_WORKER_DOMAIN` to bind a custom domain and disable `workers_dev` and `preview_urls`).
2. Run **Actions → Deploy Worker → Run workflow**.
3. Pass the same deployed HTTPS URL to both `-4` and `-6` (Cloudflare Workers are dual-stack):

```bash
./ddns-cf -4 "https://ip.example.com/" -6 "https://ip.example.com/" -d "home.example.com"
```

See [worker/README.md](./worker/README.md) for token permissions and local Wrangler instructions.
