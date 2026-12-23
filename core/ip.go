package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// parseProbeURL trims raw and verifies that it is a well-formed HTTPS URL with a non-empty host.
// parseProbeURL 去除首尾空白并校验其为包含有效主机名的合法 HTTPS 地址。
func parseProbeURL(raw string) (string, error) {
	probeURL := strings.TrimSpace(raw)
	if probeURL == "" {
		return "", fmt.Errorf("IP probe URL must not be empty")
	}
	parsed, err := url.Parse(probeURL)
	if err != nil {
		return "", fmt.Errorf("invalid IP probe URL %q: %w", probeURL, err)
	}
	if parsed.Scheme != "https" {
		return "", fmt.Errorf("non-HTTPS IP probe URL rejected: %s", probeURL)
	}
	if parsed.Hostname() == "" {
		return "", fmt.Errorf("IP probe URL missing host: %s", probeURL)
	}
	return probeURL, nil
}

// isPublicIP checks whether addr matches the target IP family and is a globally routable unicast address.
// isPublicIP 校验地址是否匹配目标协议族且属于全球公网单播地址。
func isPublicIP(addr netip.Addr, wantV6 bool) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	if wantV6 {
		if !addr.Is6() || addr.Is4In6() {
			return false
		}
	} else {
		if !addr.Is4() {
			return false
		}
	}
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// newStackHTTPClient builds an HTTP client pinned to tcp4 or tcp6 with HTTPS-only redirects.
// newStackHTTPClient 创建强制绑定 tcp4 或 tcp6 且仅允许 HTTPS 重定向的 HTTP 客户端。
func newStackHTTPClient(network string) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableKeepAlives = true
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, addr)
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("stopped after 3 redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refusing redirect to non-HTTPS URL: %s", req.URL.String())
			}
			return nil
		},
	}
}

// DetectPublicIP retrieves and validates the public IP address from a single HTTPS probe URL.
// DetectPublicIP 从单个指定 HTTPS 探测地址获取并校验公网 IP 地址。
func DetectPublicIP(probeURL string, wantV6 bool) (string, error) {
	return detectPublicIP(context.Background(), probeURL, wantV6)
}

func detectPublicIP(ctx context.Context, probeURL string, wantV6 bool) (string, error) {
	cleanURL, err := parseProbeURL(probeURL)
	if err != nil {
		return "", err
	}
	network := "tcp4"
	if wantV6 {
		network = "tcp6"
	}
	client := newStackHTTPClient(network)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ddns-nano/"+Version())

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(raw))
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return "", fmt.Errorf("invalid IP response %q", text)
	}
	if !isPublicIP(addr, wantV6) {
		return "", fmt.Errorf("non-public or mismatched IP %q", addr.String())
	}
	return addr.String(), nil
}

