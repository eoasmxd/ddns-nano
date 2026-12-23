package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/eoasmxd/ddns-nano/core"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// DuckDNSProvider implements core.DNSProvider using DuckDNS HTTP update API.
// DuckDNSProvider 封装 DuckDNS 官方更新接口的 A/AAAA 记录幂等提交操作。
type DuckDNSProvider struct {
	token  string
	domain string
}

func (d *DuckDNSProvider) resolveSubDomain(fqdn string) (string, error) {
	target := d.domain
	if target == "" {
		target = fqdn
	}
	clean := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(target), "."))
	if clean == "" {
		return "", fmt.Errorf("unable to extract DuckDNS domain from %s", target)
	}
	if prefix, ok := strings.CutSuffix(clean, ".duckdns.org"); ok {
		parts := strings.Split(prefix, ".")
		sub := parts[len(parts)-1]
		if sub == "" {
			return "", fmt.Errorf("unable to extract DuckDNS domain from %s", target)
		}
		return sub, nil
	}
	if strings.Contains(clean, ".") {
		return "", fmt.Errorf("invalid DuckDNS domain %q: expected <subname> or <subname>.duckdns.org", target)
	}
	return clean, nil
}

// UpsertRecord submits the target IPv4 or IPv6 address to DuckDNS /update.
// UpsertRecord 向 DuckDNS /update 接口幂等提交目标 IPv4 或 IPv6 地址。
func (d *DuckDNSProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	sub, err := d.resolveSubDomain(fqdn)
	if err != nil {
		return "", err
	}
	params := url.Values{
		"domains": {sub},
		"token":   {d.token},
	}
	if recordType == "AAAA" {
		params.Set("ipv6", ip)
	} else {
		params.Set("ip", ip)
	}
	resp, err := httpClient.Get("https://www.duckdns.org/update?" + params.Encode())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 || strings.TrimSpace(string(body)) != "OK" {
		return "", fmt.Errorf("DuckDNS update failed [%d]: %s", resp.StatusCode, string(body))
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &DuckDNSProvider{
			token:  os.Getenv("DNS_SECRET"),
			domain: os.Getenv("DNS_ZONE"),
		}
		if provider.token == "" {
			return nil, fmt.Errorf("Error: environment variable DNS_SECRET must be set")
		}
		return provider, nil
	})
}

