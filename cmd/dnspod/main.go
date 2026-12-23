package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eoasmxd/ddns-nano/core"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// DNSPodProvider implements core.DNSProvider using Tencent Cloud DNSPod API v3 (2021-03-23).
// DNSPodProvider 封装腾讯云 DNSPod API v3 (2021-03-23) 的 A/AAAA 记录幂等更新操作。
type DNSPodProvider struct {
	secretID  string
	secretKey string
	domain    string
}

type dnspodRecord struct {
	RecordID uint64 `json:"RecordId"`
	Value    string `json:"Value"`
	Line     string `json:"Line"`
	TTL      uint64 `json:"TTL"`
}

func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return mac.Sum(nil)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (d *DNSPodProvider) doRequest(action string, params map[string]any) ([]byte, error) {
	payload, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	ts := time.Now().Unix()
	date := time.Unix(ts, 0).UTC().Format("2006-01-02")

	canonicalRequest := "POST\n/\n\ncontent-type:application/json\nhost:dnspod.tencentcloudapi.com\nx-tc-action:" +
		strings.ToLower(action) + "\n\ncontent-type;host;x-tc-action\n" + sha256Hex(payload)
	scope := date + "/dnspod/tc3_request"
	stringToSign := fmt.Sprintf("TC3-HMAC-SHA256\n%d\n%s\n%s", ts, scope, sha256Hex([]byte(canonicalRequest)))

	secretDate := hmacSHA256([]byte("TC3"+d.secretKey), date)
	secretService := hmacSHA256(secretDate, "dnspod")
	secretSigning := hmacSHA256(secretService, "tc3_request")
	signature := hex.EncodeToString(hmacSHA256(secretSigning, stringToSign))

	req, err := http.NewRequest(http.MethodPost, "https://dnspod.tencentcloudapi.com/", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Host", "dnspod.tencentcloudapi.com")
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", "2021-03-23")
	req.Header.Set("X-TC-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("Authorization", fmt.Sprintf(
		"TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=content-type;host;x-tc-action, Signature=%s",
		d.secretID, scope, signature,
	))

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var errorResp struct {
		Response struct {
			Error *struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
		} `json:"Response"`
	}
	if resp.StatusCode >= 300 || (json.Unmarshal(body, &errorResp) == nil && errorResp.Response.Error != nil) {
		return nil, fmt.Errorf("Tencent Cloud DNSPod API error [%d]: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in Tencent Cloud DNSPod.
// UpsertRecord 查询、创建或原地更新腾讯云 DNSPod 域名下的单条 A/AAAA 记录。
func (d *DNSPodProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, subDomain, err := core.SplitSubDomain(fqdn, d.domain, "@")
	if err != nil {
		return "", err
	}
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	listBody, err := d.doRequest("DescribeRecordList", map[string]any{
		"Domain":     cleanZone,
		"Subdomain":  subDomain,
		"RecordType": recordType,
	})
	var records []dnspodRecord
	if err != nil {
		if !strings.Contains(err.Error(), "ResourceNotFound.NoDataOfRecord") {
			return "", err
		}
	} else {
		var listRes struct {
			Response struct {
				RecordList []dnspodRecord `json:"RecordList"`
			} `json:"Response"`
		}
		if err := json.Unmarshal(listBody, &listRes); err != nil {
			return "", fmt.Errorf("failed to parse Tencent Cloud DNSPod RecordList: %s", string(listBody))
		}
		records = listRes.Response.RecordList
	}

	if len(records) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(records))
	}
	if len(records) == 0 {
		if _, err := d.doRequest("CreateRecord", map[string]any{
			"Domain":     cleanZone,
			"SubDomain":  subDomain,
			"RecordType": recordType,
			"RecordLine": "默认",
			"Value":      ip,
			"TTL":        600,
		}); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := records[0]
	if core.EqualIP(existing.Value, ip) {
		return core.StatusUnchanged, nil
	}
	line := existing.Line
	if line == "" {
		line = "默认"
	}
	modifyParams := map[string]any{
		"Domain":     cleanZone,
		"RecordId":   existing.RecordID,
		"SubDomain":  subDomain,
		"RecordType": recordType,
		"RecordLine": line,
		"Value":      ip,
	}
	if existing.TTL > 0 {
		modifyParams["TTL"] = existing.TTL
	}
	if _, err := d.doRequest("ModifyRecord", modifyParams); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &DNSPodProvider{
			secretID:  os.Getenv("DNS_ID"),
			secretKey: os.Getenv("DNS_SECRET"),
			domain:    os.Getenv("DNS_ZONE"),
		}
		if provider.secretID == "" || provider.secretKey == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID, DNS_SECRET, and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

