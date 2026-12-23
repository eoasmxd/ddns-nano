package main

import (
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

// NameSiloProvider implements core.DNSProvider using NameSilo XML API.
// NameSiloProvider 封装 NameSilo XML API 的 A/AAAA 记录幂等更新操作。
type NameSiloProvider struct {
	apiKey string
	domain string
}

type nameSiloRecord struct {
	RecordID string `xml:"record_id"`
	Type     string `xml:"type"`
	Host     string `xml:"host"`
	Value    string `xml:"value"`
	TTL      string `xml:"ttl"`
}

type nameSiloReply struct {
	Code    int              `xml:"reply>code"`
	Detail  string           `xml:"reply>detail"`
	Records []nameSiloRecord `xml:"reply>resource_record"`
}

func (n *NameSiloProvider) doRequest(operation string, params url.Values) (*nameSiloReply, error) {
	params.Set("version", "1")
	params.Set("type", "xml")
	params.Set("key", n.apiKey)

	resp, err := httpClient.Get("https://www.namesilo.com/api/" + operation + "?" + params.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var parsed nameSiloReply
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse NameSilo XML: %s", string(body))
	}
	if parsed.Code != 300 {
		return nil, fmt.Errorf("NameSilo API error [%d]: %s", parsed.Code, parsed.Detail)
	}
	return &parsed, nil
}

// UpsertRecord queries, creates, or updates a single A/AAAA record in NameSilo.
// UpsertRecord 查询、创建或原地更新 NameSilo 域名下的单条 A/AAAA 记录。
func (n *NameSiloProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, n.domain, "")
	if err != nil {
		return "", err
	}
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	reply, err := n.doRequest("dnsListRecords", url.Values{
		"domain": {cleanZone},
	})
	if err != nil {
		return "", err
	}

	var matched []nameSiloRecord
	for _, rec := range reply.Records {
		if strings.EqualFold(rec.Host, cleanFQDN) && strings.EqualFold(rec.Type, recordType) {
			matched = append(matched, rec)
		}
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, cleanFQDN, len(matched))
	}
	if len(matched) == 0 {
		if _, err := n.doRequest("dnsAddRecord", url.Values{
			"domain":  {cleanZone},
			"rrtype":  {recordType},
			"rrhost":  {sub},
			"rrvalue": {ip},
			"rrttl":   {"3600"},
		}); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	existing := matched[0]
	if core.EqualIP(existing.Value, ip) {
		return core.StatusUnchanged, nil
	}
	ttl := existing.TTL
	if ttl == "" {
		ttl = "3600"
	}
	if _, err := n.doRequest("dnsUpdateRecord", url.Values{
		"domain":  {cleanZone},
		"rrid":    {existing.RecordID},
		"rrhost":  {sub},
		"rrvalue": {ip},
		"rrttl":   {ttl},
	}); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		provider := &NameSiloProvider{
			apiKey: os.Getenv("DNS_SECRET"),
			domain: os.Getenv("DNS_ZONE"),
		}
		if provider.apiKey == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_SECRET and DNS_ZONE must be set")
		}
		return provider, nil
	})
}

