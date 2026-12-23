package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/eoasmxd/ddns-nano/core"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// GoDaddyProvider implements core.DNSProvider using GoDaddy Domains API v1.
// GoDaddyProvider 封装 GoDaddy Domains API v1 的 A/AAAA 记录幂等更新操作。
type GoDaddyProvider struct {
	apiKey    string
	apiSecret string
	domain    string
}

type goDaddyRecord struct {
	Data string `json:"data"`
	TTL  int    `json:"ttl"`
}

func (g *GoDaddyProvider) doRequest(method, path string, bodyData any) (int, []byte, error) {
	var bodyReader io.Reader
	if bodyData != nil {
		payload, err := json.Marshal(bodyData)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, "https://api.godaddy.com/v1/"+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("sso-key %s:%s", g.apiKey, g.apiSecret))
	if bodyData != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, respBody, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in GoDaddy.
// UpsertRecord 查询、创建或原地更新 GoDaddy 域名下的单条 A/AAAA 记录。
func (g *GoDaddyProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, g.domain, "@")
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("domains/%s/records/%s/%s", url.PathEscape(cleanZone), url.PathEscape(recordType), url.PathEscape(sub))

	status, body, err := g.doRequest(http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	var records []goDaddyRecord
	if status == http.StatusNotFound {
		records = nil
	} else if status >= 300 {
		return "", fmt.Errorf("GoDaddy DNS API error [%d]: %s", status, string(body))
	} else if err := json.Unmarshal(body, &records); err != nil {
		return "", fmt.Errorf("failed to parse GoDaddy DNS records: %s", string(body))
	}

	if len(records) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, fqdn, len(records))
	}
	if len(records) == 0 {
		putStatus, putBody, err := g.doRequest(http.MethodPut, path, []goDaddyRecord{
			{Data: ip, TTL: 600},
		})
		if err != nil {
			return "", err
		}
		if putStatus >= 300 {
			return "", fmt.Errorf("GoDaddy DNS API error [%d]: %s", putStatus, string(putBody))
		}
		return core.StatusCreated, nil
	}

	existing := records[0]
	if core.EqualIP(existing.Data, ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.TTL
	if ttl < 600 {
		ttl = 600
	}
	putStatus, putBody, err := g.doRequest(http.MethodPut, path, []goDaddyRecord{
		{Data: ip, TTL: ttl},
	})
	if err != nil {
		return "", err
	}
	if putStatus >= 300 {
		return "", fmt.Errorf("GoDaddy DNS API error [%d]: %s", putStatus, string(putBody))
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &GoDaddyProvider{
			apiKey:    os.Getenv("DNS_ID"),
			apiSecret: os.Getenv("DNS_SECRET"),
			domain:    os.Getenv("DNS_ZONE"),
		}
		if provider.apiKey == "" || provider.apiSecret == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID, DNS_SECRET, and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

