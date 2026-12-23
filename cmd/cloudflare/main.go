package main

import (
	"bytes"
	"encoding/json"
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

// CloudflareProvider implements core.DNSProvider using Cloudflare API v4.
// CloudflareProvider 封装 Cloudflare API v4 的 A/AAAA 记录幂等更新操作。
type CloudflareProvider struct {
	token  string
	zoneID string
}

type cfRecord struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied *bool  `json:"proxied"`
}

func (c *CloudflareProvider) doRequest(method, apiURL string, bodyData any) ([]byte, error) {
	var reader io.Reader
	if bodyData != nil {
		payload, err := json.Marshal(bodyData)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, apiURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if bodyData != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var status struct {
		Success bool `json:"success"`
	}
	if resp.StatusCode >= 300 || json.Unmarshal(body, &status) != nil || !status.Success {
		return nil, fmt.Errorf("Cloudflare DNS API error [%d]: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in the Cloudflare zone.
// UpsertRecord 查询、创建或原地更新 Cloudflare Zone 中的单条 A/AAAA 记录。
func (c *CloudflareProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	listURL := fmt.Sprintf(
		"https://api.cloudflare.com/client/v4/zones/%s/dns_records?type=%s&name=%s",
		url.PathEscape(c.zoneID), url.QueryEscape(recordType), url.QueryEscape(cleanFQDN),
	)
	listBody, err := c.doRequest(http.MethodGet, listURL, nil)
	if err != nil {
		return "", err
	}
	var listRes struct {
		Result []cfRecord `json:"result"`
	}
	if err := json.Unmarshal(listBody, &listRes); err != nil {
		return "", fmt.Errorf("failed to parse Cloudflare DNS records: %s", string(listBody))
	}
	if len(listRes.Result) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(listRes.Result))
	}
	if len(listRes.Result) == 0 {
		createURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records", url.PathEscape(c.zoneID))
		if _, err := c.doRequest(http.MethodPost, createURL, map[string]any{
			"type":    recordType,
			"name":    cleanFQDN,
			"content": ip,
			"ttl":     1,
		}); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := listRes.Result[0]
	if core.EqualIP(existing.Content, ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.TTL
	if ttl <= 0 {
		ttl = 1
	}
	patchPayload := map[string]any{
		"type":    recordType,
		"name":    cleanFQDN,
		"content": ip,
		"ttl":     ttl,
	}
	if existing.Proxied != nil {
		patchPayload["proxied"] = *existing.Proxied
	}
	updateURL := fmt.Sprintf(
		"https://api.cloudflare.com/client/v4/zones/%s/dns_records/%s",
		url.PathEscape(c.zoneID), url.PathEscape(existing.ID),
	)
	if _, err := c.doRequest(http.MethodPatch, updateURL, patchPayload); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &CloudflareProvider{
			token:  os.Getenv("DNS_SECRET"),
			zoneID: os.Getenv("DNS_ZONE"),
		}
		if provider.token == "" || provider.zoneID == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_SECRET and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

