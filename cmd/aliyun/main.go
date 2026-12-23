package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eoasmxd/ddns-nano/core"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// AliyunProvider implements core.DNSProvider using Aliyun Alidns OpenAPI (2015-01-09).
// AliyunProvider 封装阿里云云解析 DNS (Alidns 2015-01-09) 的 A/AAAA 记录幂等更新操作。
type AliyunProvider struct {
	accessKeyID     string
	accessKeySecret string
	domain          string
}

type aliyunRecord struct {
	RecordID string `json:"RecordId"`
	RR       string `json:"RR"`
	Type     string `json:"Type"`
	Value    string `json:"Value"`
	TTL      int    `json:"TTL"`
	Line     string `json:"Line"`
}

func percentEncode(s string) string {
	r := url.QueryEscape(s)
	r = strings.ReplaceAll(r, "+", "%20")
	r = strings.ReplaceAll(r, "*", "%2A")
	return strings.ReplaceAll(r, "%7E", "~")
}

func (a *AliyunProvider) doRequest(params map[string]string) ([]byte, error) {
	var nonce [8]byte
	_, _ = rand.Read(nonce[:])

	vals := url.Values{}
	vals.Set("Format", "JSON")
	vals.Set("Version", "2015-01-09")
	vals.Set("AccessKeyId", a.accessKeyID)
	vals.Set("SignatureMethod", "HMAC-SHA1")
	vals.Set("Timestamp", time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	vals.Set("SignatureVersion", "1.0")
	vals.Set("SignatureNonce", hex.EncodeToString(nonce[:]))
	for k, v := range params {
		vals.Set(k, v)
	}

	canonical := strings.NewReplacer("+", "%20", "*", "%2A", "%7E", "~").Replace(vals.Encode())
	stringToSign := "POST&%2F&" + percentEncode(canonical)

	mac := hmac.New(sha1.New, []byte(a.accessKeySecret+"&"))
	mac.Write([]byte(stringToSign))
	vals.Set("Signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))

	resp, err := httpClient.PostForm("https://alidns.aliyuncs.com/", vals)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Aliyun DNS API error [%d]: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in the Aliyun domain zone.
// UpsertRecord 查询、创建或原地更新阿里云域名下的单条 A/AAAA 记录。
func (a *AliyunProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, rr, err := core.SplitSubDomain(fqdn, a.domain, "@")
	if err != nil {
		return "", err
	}
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	listBody, err := a.doRequest(map[string]string{
		"Action":     "DescribeSubDomainRecords",
		"DomainName": cleanZone,
		"SubDomain":  cleanFQDN,
		"Type":       recordType,
		"PageSize":   "500",
	})
	if err != nil {
		return "", err
	}
	var listRes struct {
		DomainRecords struct {
			Record []aliyunRecord `json:"Record"`
		} `json:"DomainRecords"`
	}
	if err := json.Unmarshal(listBody, &listRes); err != nil {
		return "", fmt.Errorf("failed to parse Aliyun DNS records: %s", string(listBody))
	}

	var matched []aliyunRecord
	for _, rec := range listRes.DomainRecords.Record {
		if strings.EqualFold(rec.RR, rr) && strings.EqualFold(rec.Type, recordType) {
			matched = append(matched, rec)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(matched))
	}
	if len(matched) == 0 {
		if _, err := a.doRequest(map[string]string{
			"Action":     "AddDomainRecord",
			"DomainName": cleanZone,
			"RR":         rr,
			"Type":       recordType,
			"Value":      ip,
			"TTL":        "600",
		}); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := matched[0]
	if core.EqualIP(existing.Value, ip) {
		return core.StatusUnchanged, nil
	}
	params := map[string]string{
		"Action":   "UpdateDomainRecord",
		"RecordId": existing.RecordID,
		"RR":       rr,
		"Type":     recordType,
		"Value":    ip,
	}
	if existing.TTL > 0 {
		params["TTL"] = strconv.Itoa(existing.TTL)
	}
	if existing.Line != "" {
		params["Line"] = existing.Line
	}
	if _, err := a.doRequest(params); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &AliyunProvider{
			accessKeyID:     os.Getenv("DNS_ID"),
			accessKeySecret: os.Getenv("DNS_SECRET"),
			domain:          os.Getenv("DNS_ZONE"),
		}
		if provider.accessKeyID == "" || provider.accessKeySecret == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID, DNS_SECRET, and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

