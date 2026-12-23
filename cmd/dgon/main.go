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

// DigitalOceanProvider implements core.DNSProvider using DigitalOcean API v2.
// DigitalOceanProvider 封装 DigitalOcean API v2 的 A/AAAA 记录幂等更新操作。
type DigitalOceanProvider struct {
	token  string
	domain string
}

type doRecord struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	Data string `json:"data"`
	TTL  int    `json:"ttl"`
}

func (d *DigitalOceanProvider) doRequest(method, apiURL string, bodyData any) ([]byte, error) {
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
	req.Header.Set("Authorization", "Bearer "+d.token)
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
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("DigitalOcean DNS API error [%d]: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in DigitalOcean.
// UpsertRecord 查询、创建或原地更新 DigitalOcean 域名下的单条 A/AAAA 记录。
func (d *DigitalOceanProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, d.domain, "@")
	if err != nil {
		return "", err
	}
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	listURL := fmt.Sprintf(
		"https://api.digitalocean.com/v2/domains/%s/records?name=%s&type=%s&per_page=200",
		url.PathEscape(cleanZone), url.QueryEscape(cleanFQDN), url.QueryEscape(recordType),
	)
	listBody, err := d.doRequest(http.MethodGet, listURL, nil)
	if err != nil {
		return "", err
	}
	var listRes struct {
		DomainRecords []doRecord `json:"domain_records"`
	}
	if err := json.Unmarshal(listBody, &listRes); err != nil {
		return "", fmt.Errorf("failed to parse DigitalOcean DNS records: %s", string(listBody))
	}

	var matched []doRecord
	for _, rec := range listRes.DomainRecords {
		if strings.EqualFold(rec.Name, sub) && strings.EqualFold(rec.Type, recordType) {
			matched = append(matched, rec)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(matched))
	}
	if len(matched) == 0 {
		createURL := fmt.Sprintf("https://api.digitalocean.com/v2/domains/%s/records", url.PathEscape(cleanZone))
		if _, err := d.doRequest(http.MethodPost, createURL, map[string]any{
			"type": recordType,
			"name": sub,
			"data": ip,
			"ttl":  300,
		}); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := matched[0]
	if core.EqualIP(existing.Data, ip) {
		return core.StatusUnchanged, nil
	}
	updatePayload := map[string]any{
		"data": ip,
	}
	if existing.TTL > 0 {
		updatePayload["ttl"] = existing.TTL
	}
	updateURL := fmt.Sprintf(
		"https://api.digitalocean.com/v2/domains/%s/records/%d",
		url.PathEscape(cleanZone), existing.ID,
	)
	if _, err := d.doRequest(http.MethodPut, updateURL, updatePayload); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &DigitalOceanProvider{
			token:  os.Getenv("DNS_SECRET"),
			domain: os.Getenv("DNS_ZONE"),
		}
		if provider.token == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_SECRET and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

