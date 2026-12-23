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

// PorkbunProvider implements core.DNSProvider using Porkbun API v3.
// PorkbunProvider 封装 Porkbun API v3 的 A/AAAA 记录幂等更新操作。
type PorkbunProvider struct {
	apiKey       string
	secretAPIKey string
	domain       string
}

type porkbunRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     string `json:"ttl"`
	Notes   string `json:"notes"`
}

func (p *PorkbunProvider) doRequest(endpoint string, payload map[string]any) ([]byte, error) {
	payload["apikey"] = p.apiKey
	payload["secretapikey"] = p.secretAPIKey
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	resp, err := httpClient.Post("https://api.porkbun.com/api/json/v3/"+endpoint, "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var status struct {
		Status string `json:"status"`
	}
	if resp.StatusCode >= 300 || json.Unmarshal(body, &status) != nil || status.Status != "SUCCESS" {
		return nil, fmt.Errorf("Porkbun DNS API error [%d]: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in Porkbun.
// UpsertRecord 查询、创建或原地更新 Porkbun 域名下的单条 A/AAAA 记录。
func (p *PorkbunProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, p.domain, "")
	if err != nil {
		return "", err
	}
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	retrievePath := fmt.Sprintf("dns/retrieveByNameType/%s/%s", url.PathEscape(cleanZone), url.PathEscape(recordType))
	if sub != "" {
		retrievePath += "/" + url.PathEscape(sub)
	}
	listBody, err := p.doRequest(retrievePath, map[string]any{})
	if err != nil {
		return "", err
	}
	var listRes struct {
		Records []porkbunRecord `json:"records"`
	}
	if err := json.Unmarshal(listBody, &listRes); err != nil {
		return "", fmt.Errorf("failed to parse Porkbun DNS records: %s", string(listBody))
	}

	var matched []porkbunRecord
	for _, rec := range listRes.Records {
		if strings.EqualFold(rec.Name, cleanFQDN) && strings.EqualFold(rec.Type, recordType) {
			matched = append(matched, rec)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(matched))
	}
	if len(matched) == 0 {
		if _, err := p.doRequest("dns/create/"+url.PathEscape(cleanZone), map[string]any{
			"name":    sub,
			"type":    recordType,
			"content": ip,
			"ttl":     "600",
		}); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := matched[0]
	if core.EqualIP(existing.Content, ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.TTL
	if ttl == "" {
		ttl = "600"
	}
	editPayload := map[string]any{
		"name":    sub,
		"type":    recordType,
		"content": ip,
		"ttl":     ttl,
	}
	if existing.Notes != "" {
		editPayload["notes"] = existing.Notes
	}
	editPath := fmt.Sprintf("dns/edit/%s/%s", url.PathEscape(cleanZone), url.PathEscape(existing.ID))
	if _, err := p.doRequest(editPath, editPayload); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &PorkbunProvider{
			apiKey:       os.Getenv("DNS_ID"),
			secretAPIKey: os.Getenv("DNS_SECRET"),
			domain:       os.Getenv("DNS_ZONE"),
		}
		if provider.apiKey == "" || provider.secretAPIKey == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID, DNS_SECRET, and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

