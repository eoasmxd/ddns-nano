package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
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

// AWSProvider implements core.DNSProvider using Amazon Route 53 API (2013-04-01).
// AWSProvider 封装 Amazon Route 53 API (2013-04-01) 的 A/AAAA 记录幂等更新操作。
type AWSProvider struct {
	accessKeyID     string
	secretAccessKey string
	zoneID          string
}

type route53RRSet struct {
	Name            string    `xml:"Name"`
	Type            string    `xml:"Type"`
	SetIdentifier   string    `xml:"SetIdentifier"`
	TTL             int64     `xml:"TTL"`
	AliasTarget     *struct{} `xml:"AliasTarget"`
	ResourceRecords []struct {
		Value string `xml:"Value"`
	} `xml:"ResourceRecords>ResourceRecord"`
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (a *AWSProvider) doRequest(method, uri string, query url.Values, body []byte) ([]byte, error) {
	host := "route53.amazonaws.com"
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	canonicalQuery := ""
	fullURL := "https://" + host + uri
	if len(query) > 0 {
		canonicalQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
		fullURL += "?" + canonicalQuery
	}

	payloadHash := sha256Hex(body)
	canonicalHeaders := "host:" + host + "\nx-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-date"
	canonicalRequest := method + "\n" + uri + "\n" + canonicalQuery + "\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHash

	scope := dateStamp + "/us-east-1/route53/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))

	kDate := hmacSHA256([]byte("AWS4"+a.secretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, "us-east-1")
	kService := hmacSHA256(kRegion, "route53")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, fullURL, reader)
	if err != nil {
		return nil, err
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/xml")
	}
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		a.accessKeyID, scope, signedHeaders, signature,
	))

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
		return nil, fmt.Errorf("AWS Route53 API error [%d]: %s", resp.StatusCode, string(respBody))
	}
	return respBody, nil
}

func (a *AWSProvider) upsertRRSet(cleanZoneID, cleanFQDN, recordType, ip string, ttl int64) error {
	type resourceRecord struct {
		Value string `xml:"Value"`
	}
	type resourceRecordSet struct {
		Name            string           `xml:"Name"`
		Type            string           `xml:"Type"`
		TTL             int64            `xml:"TTL"`
		ResourceRecords []resourceRecord `xml:"ResourceRecords>ResourceRecord"`
	}
	type change struct {
		Action            string            `xml:"Action"`
		ResourceRecordSet resourceRecordSet `xml:"ResourceRecordSet"`
	}
	type changeResourceRecordSetsRequest struct {
		XMLName xml.Name `xml:"https://route53.amazonaws.com/doc/2013-04-01/ ChangeResourceRecordSetsRequest"`
		Changes []change `xml:"ChangeBatch>Changes>Change"`
	}

	reqPayload, err := xml.Marshal(changeResourceRecordSetsRequest{
		Changes: []change{{
			Action: "UPSERT",
			ResourceRecordSet: resourceRecordSet{
				Name:            cleanFQDN,
				Type:            recordType,
				TTL:             ttl,
				ResourceRecords: []resourceRecord{{Value: ip}},
			},
		}},
	})
	if err != nil {
		return err
	}
	_, err = a.doRequest(http.MethodPost, "/2013-04-01/hostedzone/"+cleanZoneID+"/rrset/", nil, reqPayload)
	return err
}

// UpsertRecord queries, creates, or updates a single A/AAAA record set in AWS Route 53.
// UpsertRecord 查询、创建或原地更新 AWS Route 53 中的单条 A/AAAA 记录集。
func (a *AWSProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZoneID := strings.TrimPrefix(strings.TrimSpace(a.zoneID), "/hostedzone/")
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), ".")) + "."
	uri := "/2013-04-01/hostedzone/" + cleanZoneID + "/rrset"

	query := url.Values{
		"name":     {cleanFQDN},
		"type":     {recordType},
		"maxitems": {"2"},
	}
	listBody, err := a.doRequest(http.MethodGet, uri, query, nil)
	if err != nil {
		return "", err
	}
	var listRes struct {
		RecordSets []route53RRSet `xml:"ResourceRecordSets>ResourceRecordSet"`
	}
	if err := xml.Unmarshal(listBody, &listRes); err != nil {
		return "", fmt.Errorf("failed to parse AWS Route53 XML response: %s", string(listBody))
	}

	var matched []*route53RRSet
	for i := range listRes.RecordSets {
		rs := &listRes.RecordSets[i]
		name := strings.ReplaceAll(strings.ToLower(rs.Name), `\052.`, `*.`)
		if strings.EqualFold(name, cleanFQDN) && strings.EqualFold(rs.Type, recordType) {
			matched = append(matched, rs)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s record sets found for %s (%d); skipping", recordType, cleanFQDN, len(matched))
	}
	if len(matched) == 0 {
		if err := a.upsertRRSet(cleanZoneID, cleanFQDN, recordType, ip, 300); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}
	existing := matched[0]
	if existing.SetIdentifier != "" {
		return "", fmt.Errorf("existing %s record for %s uses a routing policy (SetIdentifier=%s); skipping", recordType, cleanFQDN, existing.SetIdentifier)
	}
	if existing.AliasTarget != nil {
		return "", fmt.Errorf("existing %s record for %s is an Alias record; skipping", recordType, cleanFQDN)
	}
	if len(existing.ResourceRecords) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(existing.ResourceRecords))
	}
	if len(existing.ResourceRecords) == 1 && core.EqualIP(existing.ResourceRecords[0].Value, ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.TTL
	if ttl <= 0 {
		ttl = 300
	}
	if err := a.upsertRRSet(cleanZoneID, cleanFQDN, recordType, ip, ttl); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &AWSProvider{
			accessKeyID:     os.Getenv("DNS_ID"),
			secretAccessKey: os.Getenv("DNS_SECRET"),
			zoneID:          os.Getenv("DNS_ZONE"),
		}
		if provider.accessKeyID == "" || provider.secretAccessKey == "" || provider.zoneID == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID, DNS_SECRET, and DNS_ZONE must be set")
		}
		return provider, nil
	})
}
