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

// HetznerCloudProvider implements core.DNSProvider using Hetzner Cloud DNS API v1.
// HetznerCloudProvider 封装 Hetzner Cloud DNS API v1 的 A/AAAA RRSet 幂等更新操作。
type HetznerCloudProvider struct {
	token  string
	domain string
}

type hetznerRecord struct {
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

func (h *HetznerCloudProvider) doRequest(method, apiURL string, bodyData any) (int, []byte, error) {
	var reader io.Reader
	if bodyData != nil {
		payload, err := json.Marshal(bodyData)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, apiURL, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	if bodyData != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA RRSet in Hetzner Cloud DNS.
// UpsertRecord 查询、创建或原地更新 Hetzner Cloud DNS 中的单条 A/AAAA 记录集。
func (h *HetznerCloudProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, h.domain, "@")
	if err != nil {
		return "", err
	}
	baseURL := fmt.Sprintf("https://api.hetzner.cloud/v1/zones/%s/rrsets", url.PathEscape(cleanZone))
	itemURL := fmt.Sprintf("%s/%s/%s", baseURL, url.PathEscape(sub), url.PathEscape(recordType))

	status, body, err := h.doRequest(http.MethodGet, itemURL, nil)
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound {
		postStatus, postBody, err := h.doRequest(http.MethodPost, baseURL, map[string]any{
			"name":    sub,
			"type":    recordType,
			"ttl":     300,
			"records": []hetznerRecord{{Value: ip}},
		})
		if err != nil {
			return "", err
		}
		if postStatus >= 300 {
			return "", fmt.Errorf("Hetzner Cloud DNS create failed [%d]: %s", postStatus, string(postBody))
		}
		return core.StatusCreated, nil
	}
	if status >= 300 {
		return "", fmt.Errorf("Hetzner Cloud DNS get failed [%d]: %s", status, string(body))
	}

	var res struct {
		RRSet struct {
			Records []hetznerRecord `json:"records"`
		} `json:"rrset"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("failed to parse Hetzner Cloud DNS rrset: %s", string(body))
	}
	if len(res.RRSet.Records) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, fqdn, len(res.RRSet.Records))
	}
	if len(res.RRSet.Records) == 1 && core.EqualIP(res.RRSet.Records[0].Value, ip) {
		return core.StatusUnchanged, nil
	}

	newRecord := hetznerRecord{Value: ip}
	if len(res.RRSet.Records) == 1 {
		newRecord.Comment = res.RRSet.Records[0].Comment
	}
	setURL := itemURL + "/actions/set_records"
	setStatus, setBody, err := h.doRequest(http.MethodPost, setURL, map[string]any{
		"records": []hetznerRecord{newRecord},
	})
	if err != nil {
		return "", err
	}
	if setStatus >= 300 {
		return "", fmt.Errorf("Hetzner Cloud DNS set_records failed [%d]: %s", setStatus, string(setBody))
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &HetznerCloudProvider{
			token:  os.Getenv("DNS_SECRET"),
			domain: os.Getenv("DNS_ZONE"),
		}
		if provider.token == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_SECRET and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

