package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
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

var ovhEndpoints = map[string]string{
	"ovh-eu":        "https://eu.api.ovh.com/1.0",
	"ovh-us":        "https://api.us.ovhcloud.com/1.0",
	"ovh-ca":        "https://ca.api.ovh.com/1.0",
	"kimsufi-eu":    "https://eu.api.kimsufi.com/1.0",
	"kimsufi-ca":    "https://ca.api.kimsufi.com/1.0",
	"soyoustart-eu": "https://eu.api.soyoustart.com/1.0",
	"soyoustart-ca": "https://ca.api.soyoustart.com/1.0",
}

// OVHProvider implements core.DNSProvider using OVHcloud Domain API v1.0.
// OVHProvider 封装 OVHcloud Domain API v1.0 的 A/AAAA 记录幂等更新与刷新操作。
type OVHProvider struct {
	endpoint    string
	appKey      string
	appSecret   string
	consumerKey string
	domain      string
}

type ovhRecord struct {
	ID        int64  `json:"id"`
	SubDomain string `json:"subDomain"`
	Target    string `json:"target"`
	TTL       int    `json:"ttl"`
}

type ovhAPIError struct {
	statusCode int
	body       string
}

func (e *ovhAPIError) Error() string {
	return fmt.Sprintf("OVH API error [%d]: %s", e.statusCode, e.body)
}

func (o *OVHProvider) doRequest(method, path string, payload any) ([]byte, error) {
	timeResp, err := httpClient.Get(o.endpoint + "/auth/time")
	if err != nil {
		return nil, err
	}
	timeBytes, err := io.ReadAll(timeResp.Body)
	timeResp.Body.Close()
	if err != nil {
		return nil, err
	}
	if timeResp.StatusCode >= 300 {
		return nil, &ovhAPIError{statusCode: timeResp.StatusCode, body: string(timeBytes)}
	}
	timestamp := strings.TrimSpace(string(timeBytes))

	var bodyStr string
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		bodyStr = string(b)
		bodyReader = bytes.NewReader(b)
	}

	fullURL := o.endpoint + path
	toSign := strings.Join([]string{o.appSecret, o.consumerKey, method, fullURL, bodyStr, timestamp}, "+")
	sum := sha1.Sum([]byte(toSign))
	sig := "$1$" + hex.EncodeToString(sum[:])

	req, err := http.NewRequest(method, fullURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Ovh-Application", o.appKey)
	req.Header.Set("X-Ovh-Consumer", o.consumerKey)
	req.Header.Set("X-Ovh-Timestamp", timestamp)
	req.Header.Set("X-Ovh-Signature", sig)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json;charset=utf-8")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, &ovhAPIError{statusCode: resp.StatusCode, body: string(respBody)}
	}
	return respBody, nil
}

func (o *OVHProvider) refreshZone(cleanZone string) error {
	path := "/domain/zone/" + url.PathEscape(cleanZone) + "/refresh"
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		if _, err := o.doRequest(http.MethodPost, path, nil); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in OVHcloud and refreshes the zone.
// UpsertRecord 查询、创建或原地更新 OVHcloud 域名下的单条 A/AAAA 记录并刷新区域。
func (o *OVHProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, o.domain, "")
	if err != nil {
		return "", err
	}
	listPath := fmt.Sprintf(
		"/domain/zone/%s/record?fieldType=%s&subDomain=%s",
		url.PathEscape(cleanZone), url.QueryEscape(recordType), url.QueryEscape(sub),
	)
	listBody, err := o.doRequest(http.MethodGet, listPath, nil)
	if err != nil {
		return "", err
	}
	var ids []int64
	if err := json.Unmarshal(listBody, &ids); err != nil {
		return "", fmt.Errorf("failed to parse OVH record IDs: %s", string(listBody))
	}

	var matched []ovhRecord
	for _, id := range ids {
		recBody, err := o.doRequest(http.MethodGet, fmt.Sprintf("/domain/zone/%s/record/%d", url.PathEscape(cleanZone), id), nil)
		if err != nil {
			return "", err
		}
		var rec ovhRecord
		if err := json.Unmarshal(recBody, &rec); err != nil {
			return "", fmt.Errorf("failed to parse OVH record %d: %s", id, string(recBody))
		}
		if strings.EqualFold(rec.SubDomain, sub) {
			matched = append(matched, rec)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, fqdn, len(matched))
	}
	if len(matched) == 0 {
		if _, err := o.doRequest(http.MethodPost, "/domain/zone/"+url.PathEscape(cleanZone)+"/record", map[string]any{
			"fieldType": recordType,
			"subDomain": sub,
			"target":    ip,
			"ttl":       300,
		}); err != nil {
			return "", err
		}
		if err := o.refreshZone(cleanZone); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := matched[0]
	if core.EqualIP(existing.Target, ip) {
		statusBody, err := o.doRequest(http.MethodGet, "/domain/zone/"+url.PathEscape(cleanZone)+"/status", nil)
		if err != nil {
			var apiErr *ovhAPIError
			if errors.As(err, &apiErr) && (apiErr.statusCode == http.StatusUnauthorized || apiErr.statusCode == http.StatusForbidden || apiErr.statusCode == http.StatusNotFound) {
				return core.StatusUnchanged, nil
			}
			return "", err
		}
		var zoneStatus struct {
			IsDeployed bool `json:"isDeployed"`
		}
		if err := json.Unmarshal(statusBody, &zoneStatus); err != nil {
			return "", fmt.Errorf("failed to parse OVH zone status: %s", string(statusBody))
		}
		if !zoneStatus.IsDeployed {
			if err := o.refreshZone(cleanZone); err != nil {
				return "", err
			}
			return core.StatusUpdated, nil
		}
		return core.StatusUnchanged, nil
	}
	updatePayload := map[string]any{
		"subDomain": sub,
		"target":    ip,
	}
	if existing.TTL > 0 {
		updatePayload["ttl"] = existing.TTL
	}
	if _, err := o.doRequest(http.MethodPut, fmt.Sprintf("/domain/zone/%s/record/%d", url.PathEscape(cleanZone), existing.ID), updatePayload); err != nil {
		return "", err
	}
	if err := o.refreshZone(cleanZone); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		appKey := os.Getenv("DNS_ID")
		appSecret, consumerKey, okSecret := strings.Cut(os.Getenv("DNS_SECRET"), ":")
		rawZone := os.Getenv("DNS_ZONE")

		endpoint := ovhEndpoints["ovh-eu"]
		domain := rawZone
		if epName, dom, ok := strings.Cut(rawZone, "/"); ok {
			u, exists := ovhEndpoints[epName]
			if !exists {
				return nil, fmt.Errorf("unknown OVH endpoint %q in DNS_ZONE", epName)
			}
			endpoint = u
			domain = dom
		}

		if appKey == "" || !okSecret || appSecret == "" || consumerKey == "" || domain == "" {
			return nil, fmt.Errorf("Error: set DNS_ID='AppKey', DNS_SECRET='AppSecret:ConsumerKey', DNS_ZONE='example.com' (or 'ovh-eu/example.com')")
		}
		return &OVHProvider{
			endpoint:    endpoint,
			appKey:      appKey,
			appSecret:   appSecret,
			consumerKey: consumerKey,
			domain:      domain,
		}, nil
	})
}

