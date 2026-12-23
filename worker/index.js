// Plain-text public IP echo Cloudflare Worker for ddns-nano.
// 搭配 ddns-nano 使用的纯文本公网 IP 回显 Cloudflare Worker。

const BASE_HEADERS = {
  "Content-Type": "text/plain; charset=utf-8",
  "Cache-Control": "no-store",
  "X-Content-Type-Options": "nosniff",
};

export default {
  async fetch(request) {
    const formatBody = (text) => (request.method === "HEAD" ? null : text);

    if (request.method !== "GET" && request.method !== "HEAD") {
      return new Response("Method Not Allowed\n", {
        status: 405,
        headers: {
          ...BASE_HEADERS,
          Allow: "GET, HEAD",
        },
      });
    }

    const { pathname } = new URL(request.url);
    if (pathname !== "/") {
      return new Response(formatBody("Not Found\n"), {
        status: 404,
        headers: BASE_HEADERS,
      });
    }

    const ip = (request.headers.get("CF-Connecting-IP") || "").trim();
    if (!ip) {
      return new Response(formatBody("Missing CF-Connecting-IP header\n"), {
        status: 400,
        headers: BASE_HEADERS,
      });
    }

    return new Response(formatBody(`${ip}\n`), {
      status: 200,
      headers: BASE_HEADERS,
    });
  },
};
