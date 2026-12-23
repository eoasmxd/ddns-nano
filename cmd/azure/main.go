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

// AzureProvider implements core.DNSProvider using Microsoft Azure DNS REST API (2018-05-01).
// AzureProvider 封装 Microsoft Azure DNS REST API (2018-05-01) 的 A/AAAA 记录幂等更新操作。
type AzureProvider struct {
	tenantID       string
	clientID       string
	clientSecret   string
	subscriptionID string
	resourceGroup  string
	zoneName       string
	accessToken    string
	tokenExpiry    time.Time
}

type azureRecordSet struct {
	Properties struct {
		TTL            int64             `json:"TTL"`
		Metadata       map[string]string `json:"metadata,omitempty"`
		TargetResource *struct {
			ID string `json:"id"`
		} `json:"targetResource,omitempty"`
		ARecords []struct {
			IPv4Address string `json:"ipv4Address"`
		} `json:"ARecords"`
		AAAARecords []struct {
			IPv6Address string `json:"ipv6Address"`
		} `json:"AAAARecords"`
	} `json:"properties"`
}

func (a *AzureProvider) getAccessToken() (string, error) {
	if a.accessToken != "" && time.Now().Before(a.tokenExpiry) {
		return a.accessToken, nil
	}
	tokenURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", a.tenantID)
	resp, err := httpClient.PostForm(tokenURL, url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {a.clientID},
		"client_secret": {a.clientSecret},
		"scope":         {"https://management.azure.com/.default"},
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var res struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if resp.StatusCode >= 300 || json.Unmarshal(body, &res) != nil || res.AccessToken == "" {
		return "", fmt.Errorf("Azure OAuth2 authentication failed [%d]: %s", resp.StatusCode, string(body))
	}
	ttl := 30 * time.Second
	if res.ExpiresIn > 60 {
		ttl = time.Duration(res.ExpiresIn-60) * time.Second
	}
	a.accessToken = res.AccessToken
	a.tokenExpiry = time.Now().Add(ttl)
	return a.accessToken, nil
}

func (a *AzureProvider) recordURI(fqdn, recordType string) (string, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, a.zoneName, "@")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"https://management.azure.com/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/dnsZones/%s/%s/%s?api-version=2018-05-01",
		url.PathEscape(a.subscriptionID),
		url.PathEscape(a.resourceGroup),
		url.PathEscape(cleanZone),
		url.PathEscape(recordType),
		url.PathEscape(sub),
	), nil
}

func (a *AzureProvider) putRecordSet(uri, token, recordType, ip string, ttl int64, metadata map[string]string) error {
	props := map[string]any{"TTL": ttl}
	if len(metadata) > 0 {
		props["metadata"] = metadata
	}
	if recordType == "AAAA" {
		props["AAAARecords"] = []map[string]string{{"ipv6Address": ip}}
	} else {
		props["ARecords"] = []map[string]string{{"ipv4Address": ip}}
	}
	payload, err := json.Marshal(map[string]any{"properties": props})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPut, uri, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("Azure DNS PUT failed [%d]: %s", resp.StatusCode, string(body))
	}
	return nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record set in Microsoft Azure DNS.
// UpsertRecord 查询、创建或原地更新 Microsoft Azure DNS 中的单条 A/AAAA 记录集。
func (a *AzureProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	uri, err := a.recordURI(fqdn, recordType)
	if err != nil {
		return "", err
	}
	token, err := a.getAccessToken()
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode == http.StatusNotFound {
		if err := a.putRecordSet(uri, token, recordType, ip, 300, nil); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("Azure DNS GET failed [%d]: %s", resp.StatusCode, string(body))
	}

	var existing azureRecordSet
	if err := json.Unmarshal(body, &existing); err != nil {
		return "", fmt.Errorf("failed to parse Azure DNS record set: %s", string(body))
	}
	if existing.Properties.TargetResource != nil && existing.Properties.TargetResource.ID != "" {
		return "", fmt.Errorf("existing %s record for %s is an Alias record; skipping", recordType, fqdn)
	}
	var values []string
	if recordType == "AAAA" {
		for _, r := range existing.Properties.AAAARecords {
			values = append(values, r.IPv6Address)
		}
	} else {
		for _, r := range existing.Properties.ARecords {
			values = append(values, r.IPv4Address)
		}
	}
	if len(values) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, fqdn, len(values))
	}
	if len(values) == 1 && core.EqualIP(values[0], ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.Properties.TTL
	if ttl <= 0 {
		ttl = 300
	}
	if err := a.putRecordSet(uri, token, recordType, ip, ttl, existing.Properties.Metadata); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		tenantID, clientID, okID := strings.Cut(os.Getenv("DNS_ID"), "/")
		zoneParts := strings.SplitN(os.Getenv("DNS_ZONE"), "/", 3)
		secret := os.Getenv("DNS_SECRET")
		if !okID || tenantID == "" || clientID == "" || secret == "" || len(zoneParts) != 3 || zoneParts[0] == "" || zoneParts[1] == "" || zoneParts[2] == "" {
			return nil, fmt.Errorf("Error: set DNS_ID='tenantID/clientID', DNS_SECRET='clientSecret', DNS_ZONE='subscriptionID/resourceGroup/zoneName'")
		}
		return &AzureProvider{
			tenantID:       tenantID,
			clientID:       clientID,
			clientSecret:   secret,
			subscriptionID: zoneParts[0],
			resourceGroup:  zoneParts[1],
			zoneName:       zoneParts[2],
		}, nil
	})
}
