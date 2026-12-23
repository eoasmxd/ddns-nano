# ddns-nano-ip (Cloudflare Worker)

English | [中文文档](./README.zh.md)

A minimal, zero-dependency Cloudflare Worker that echoes the caller's public IP address as plain text (`text/plain`), designed to pair with `ddns-nano` as a self-hosted HTTPS IP probe endpoint.

---

## 1. Behavior

- **Allowed methods**: `GET`, `HEAD` (other methods return `405 Method Not Allowed`).
- **Allowed path**: `/` only (other paths return `404 Not Found`).
- **Response**: Returns `CF-Connecting-IP` followed by a newline (`text/plain; charset=utf-8`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`). Returns `400 Bad Request` if `CF-Connecting-IP` is absent.
- **Dual-stack ready**: Cloudflare Workers serve both IPv4 and IPv6; because `ddns-nano` pins `-4` to `tcp4` and `-6` to `tcp6`, one Worker URL works for both.

---

## 2. Deploy via GitHub Actions (Recommended)

This repository includes [.github/workflows/deploy-worker.yml](../.github/workflows/deploy-worker.yml) for one-click manual deployment via `workflow_dispatch`.

### Step 1: Create a Cloudflare API Token

In the Cloudflare Dashboard (**My Profile → API Tokens → Create Token**), you can either start from the official **Edit Cloudflare Workers** template (scoped to your account and target zone), or grant these permissions manually:

| Scope | Permission | Required When |
| :--- | :--- | :--- |
| Account | `Workers Scripts: Edit` | Always required |
| Zone | `Workers Routes: Edit` (for the target zone) | Required when using `CLOUDFLARE_WORKER_DOMAIN` |
| Zone | `DNS: Edit` (for the target zone) | Required when using `CLOUDFLARE_WORKER_DOMAIN` |
| Zone | `SSL and Certificates: Edit` (for the target zone) | Required when using `CLOUDFLARE_WORKER_DOMAIN` |

### Step 2: Configure GitHub Repository Secrets

Go to your repository **Settings → Secrets and variables → Actions → New repository secret** and add:

| Secret | Required | Description |
| :--- | :--- | :--- |
| `CLOUDFLARE_API_TOKEN` | Yes | Cloudflare API Token created in Step 1 |
| `CLOUDFLARE_ACCOUNT_ID` | Yes | Cloudflare Account ID (visible on the Workers & Pages overview page) |
| `CLOUDFLARE_WORKER_DOMAIN` | Optional | Single custom domain (e.g. `ip.example.com`) in the same Cloudflare account. When set, the workflow binds `custom_domain = true` and disables both `workers_dev` and `preview_urls`. When unset, the Worker is deployed to `https://ddns-nano-ip.<subdomain>.workers.dev/`. |

### Step 3: Trigger Deployment

Open the **Actions** tab → select **Deploy Worker** → click **Run workflow**.

---

## 3. Manual Deployment with Wrangler

1. (Optional) To bind a custom domain, uncomment and edit `routes` in [wrangler.toml](./wrangler.toml), set `workers_dev = false`, and add `preview_urls = false`.
2. Deploy from `worker/`:

```bash
cd worker
npx wrangler login
npx wrangler deploy
```

---

## 4. Pair with `ddns-nano`

Pass your deployed Worker HTTPS URL to `-4` and/or `-6`:

```bash
# Single-stack IPv4
./ddns-cf -4 "https://ip.example.com/" -d "home.example.com"

# Dual-stack IPv4 + IPv6 using the same Worker URL
./ddns-cf -4 "https://ip.example.com/" -6 "https://ip.example.com/" -d "home.example.com"
```
