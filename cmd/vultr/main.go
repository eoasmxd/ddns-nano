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

// VultrProvider implements core.DNSProvider using Vultr API v2.
// VultrProvider 封装 Vultr API v2 的 A/AAAA 记录幂等更新操作。
type VultrProvider struct {
	apiKey string
	domain string
}

type vultrRecord struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	Data string `json:"data"`
	TTL  int    `json:"ttl"`
}

func (v *VultrProvider) doRequest(method, apiURL string, bodyData any) ([]byte, error) {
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
	req.Header.Set("Authorization", "Bearer "+v.apiKey)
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
		return nil, fmt.Errorf("Vultr DNS API error [%d]: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

func (v *VultrProvider) listRecords(cleanZone string) ([]vultrRecord, error) {
	var all []vultrRecord
	cursor := ""
	for {
		listURL := fmt.Sprintf("https://api.vultr.com/v2/domains/%s/records?per_page=500", url.PathEscape(cleanZone))
		if cursor != "" {
			listURL += "&cursor=" + url.QueryEscape(cursor)
		}
		body, err := v.doRequest(http.MethodGet, listURL, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			Records []vultrRecord `json:"records"`
			Meta    struct {
				Links struct {
					Next string `json:"next"`
				} `json:"links"`
			} `json:"meta"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("failed to parse Vultr DNS records: %s", string(body))
		}
		all = append(all, page.Records...)
		if page.Meta.Links.Next == "" {
			break
		}
		cursor = page.Meta.Links.Next
	}
	return all, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in Vultr.
// UpsertRecord 查询、创建或原地更新 Vultr 域名下的单条 A/AAAA 记录。
func (v *VultrProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, v.domain, "")
	if err != nil {
		return "", err
	}
	records, err := v.listRecords(cleanZone)
	if err != nil {
		return "", err
	}

	var matched []vultrRecord
	for _, rec := range records {
		if strings.EqualFold(rec.Name, sub) && strings.EqualFold(rec.Type, recordType) {
			matched = append(matched, rec)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, fqdn, len(matched))
	}
	if len(matched) == 0 {
		createURL := fmt.Sprintf("https://api.vultr.com/v2/domains/%s/records", url.PathEscape(cleanZone))
		if _, err := v.doRequest(http.MethodPost, createURL, map[string]any{
			"name": sub,
			"type": recordType,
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
		"name": sub,
		"data": ip,
	}
	if existing.TTL > 0 {
		updatePayload["ttl"] = existing.TTL
	}
	updateURL := fmt.Sprintf("https://api.vultr.com/v2/domains/%s/records/%s", url.PathEscape(cleanZone), url.PathEscape(existing.ID))
	if _, err := v.doRequest(http.MethodPatch, updateURL, updatePayload); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &VultrProvider{
			apiKey: os.Getenv("DNS_SECRET"),
			domain: os.Getenv("DNS_ZONE"),
		}
		if provider.apiKey == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_SECRET and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

