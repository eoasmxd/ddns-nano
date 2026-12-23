package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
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

// GCloudProvider implements core.DNSProvider using Google Cloud DNS REST API v1.
// GCloudProvider 封装 Google Cloud DNS REST API v1 的 A/AAAA 记录幂等更新操作。
type GCloudProvider struct {
	projectID   string
	secret      string
	zoneName    string
	accessToken string
	tokenExpiry time.Time
}

type gcloudRRSet struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	RRDatas []string `json:"rrdatas"`
}

func (g *GCloudProvider) getAccessToken() (string, error) {
	trimmed := strings.TrimSpace(g.secret)
	if !strings.HasPrefix(trimmed, "{") {
		return trimmed, nil
	}
	if g.accessToken != "" && time.Now().Before(g.tokenExpiry) {
		return g.accessToken, nil
	}
	var sa struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(trimmed), &sa); err != nil {
		return "", fmt.Errorf("invalid GCP service account JSON: %w", err)
	}
	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return "", fmt.Errorf("failed to decode service account PEM private key")
	}
	parsedKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return "", err
	}
	rsaKey, ok := parsedKey.(*rsa.PrivateKey)
	if !ok {
		return "", fmt.Errorf("service account key is not RSA")
	}
	tokenURI := sa.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}
	now := time.Now().Unix()
	headerJSON, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claimJSON, _ := json.Marshal(map[string]any{
		"iss":   sa.ClientEmail,
		"scope": "https://www.googleapis.com/auth/ndev.clouddns.readwrite",
		"aud":   tokenURI,
		"iat":   now,
		"exp":   now + 3600,
	})
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimJSON)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)

	resp, err := httpClient.PostForm(tokenURI, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {jwt},
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var tokenRes struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if resp.StatusCode >= 300 || json.Unmarshal(body, &tokenRes) != nil || tokenRes.AccessToken == "" {
		return "", fmt.Errorf("GCP OAuth2 token exchange failed [%d]: %s", resp.StatusCode, string(body))
	}
	ttl := 30 * time.Second
	if tokenRes.ExpiresIn > 60 {
		ttl = time.Duration(tokenRes.ExpiresIn-60) * time.Second
	}
	g.accessToken = tokenRes.AccessToken
	g.tokenExpiry = time.Now().Add(ttl)
	return g.accessToken, nil
}

func (g *GCloudProvider) doRequest(token, method, apiURL string, bodyData any) (int, []byte, error) {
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
	req.Header.Set("Authorization", "Bearer "+token)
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

// UpsertRecord queries, creates, or updates a single A/AAAA record set in Google Cloud DNS.
// UpsertRecord 查询、创建或原地更新 Google Cloud DNS 中的单条 A/AAAA 记录集。
func (g *GCloudProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	token, err := g.getAccessToken()
	if err != nil {
		return "", err
	}
	dnsName := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), ".")) + "."
	baseURL := fmt.Sprintf(
		"https://dns.googleapis.com/dns/v1/projects/%s/managedZones/%s/rrsets",
		url.PathEscape(g.projectID), url.PathEscape(g.zoneName),
	)
	itemURL := fmt.Sprintf("%s/%s/%s", baseURL, url.PathEscape(dnsName), url.PathEscape(recordType))

	status, body, err := g.doRequest(token, http.MethodGet, itemURL, nil)
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound {
		postStatus, postBody, err := g.doRequest(token, http.MethodPost, baseURL, gcloudRRSet{
			Name:    dnsName,
			Type:    recordType,
			TTL:     300,
			RRDatas: []string{ip},
		})
		if err != nil {
			return "", err
		}
		if postStatus >= 300 {
			return "", fmt.Errorf("Google Cloud DNS create failed [%d]: %s", postStatus, string(postBody))
		}
		return core.StatusCreated, nil
	}
	if status >= 300 {
		return "", fmt.Errorf("Google Cloud DNS get failed [%d]: %s", status, string(body))
	}

	var existing gcloudRRSet
	if err := json.Unmarshal(body, &existing); err != nil {
		return "", fmt.Errorf("failed to parse Google Cloud DNS rrset: %s", string(body))
	}
	if len(existing.RRDatas) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, dnsName, len(existing.RRDatas))
	}
	if len(existing.RRDatas) == 1 && core.EqualIP(existing.RRDatas[0], ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.TTL
	if ttl <= 0 {
		ttl = 300
	}
	patchStatus, patchBody, err := g.doRequest(token, http.MethodPatch, itemURL, gcloudRRSet{
		Name:    dnsName,
		Type:    recordType,
		TTL:     ttl,
		RRDatas: []string{ip},
	})
	if err != nil {
		return "", err
	}
	if patchStatus >= 300 {
		return "", fmt.Errorf("Google Cloud DNS update failed [%d]: %s", patchStatus, string(patchBody))
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &GCloudProvider{
			projectID: os.Getenv("DNS_ID"),
			secret:    os.Getenv("DNS_SECRET"),
			zoneName:  os.Getenv("DNS_ZONE"),
		}
		if provider.projectID == "" || provider.secret == "" || provider.zoneName == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID (Project ID), DNS_SECRET (Bearer Token or SA JSON), and DNS_ZONE (Managed Zone) must be set")
		}
		return provider, nil
	})
}

