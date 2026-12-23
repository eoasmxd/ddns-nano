package main

import (
	"encoding/xml"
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

// NamecheapProvider implements core.DNSProvider using Namecheap XML API.
// NamecheapProvider 封装 Namecheap XML API 的 A/AAAA 记录幂等更新操作。
type NamecheapProvider struct {
	apiUser  string
	clientIP string
	apiKey   string
	domain   string
}

type ncHost struct {
	Name    string `xml:"Name,attr"`
	Type    string `xml:"Type,attr"`
	Address string `xml:"Address,attr"`
	MXPref  string `xml:"MXPref,attr"`
	TTL     string `xml:"TTL,attr"`
}

type ncResponse struct {
	Status string `xml:"Status,attr"`
	Errors []struct {
		Message string `xml:",chardata"`
	} `xml:"Errors>Error"`
	HostsResult *struct {
		EmailType     string   `xml:"EmailType,attr"`
		IsUsingOurDNS string   `xml:"IsUsingOurDNS,attr"`
		Hosts         []ncHost `xml:"host"`
	} `xml:"CommandResponse>DomainDNSGetHostsResult"`
}

func (n *NamecheapProvider) splitDomain(fqdn string) (sld, tld, sub string, err error) {
	cleanZone, sub, err := core.SplitSubDomain(fqdn, n.domain, "@")
	if err != nil {
		return "", "", "", err
	}
	var ok bool
	sld, tld, ok = strings.Cut(cleanZone, ".")
	if !ok || sld == "" || tld == "" {
		return "", "", "", fmt.Errorf("invalid Namecheap zone %s", cleanZone)
	}
	return sld, tld, sub, nil
}

func (n *NamecheapProvider) postCommand(command string, extra url.Values) (*ncResponse, error) {
	vals := url.Values{}
	vals.Set("ApiUser", n.apiUser)
	vals.Set("ApiKey", n.apiKey)
	vals.Set("UserName", n.apiUser)
	vals.Set("ClientIp", n.clientIP)
	vals.Set("Command", command)
	for k, v := range extra {
		vals[k] = v
	}

	resp, err := httpClient.PostForm("https://api.namecheap.com/xml.response", vals)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var parsed ncResponse
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse Namecheap XML response: %s", string(body))
	}
	if parsed.Status != "OK" {
		if len(parsed.Errors) > 0 {
			return nil, fmt.Errorf("Namecheap API error: %s", parsed.Errors[0].Message)
		}
		return nil, fmt.Errorf("Namecheap API error: %s", string(body))
	}
	return &parsed, nil
}

func (n *NamecheapProvider) setHosts(sld, tld, emailType string, hosts []ncHost) error {
	params := url.Values{}
	params.Set("SLD", sld)
	params.Set("TLD", tld)
	if emailType != "" {
		params.Set("EmailType", emailType)
	}
	for i, h := range hosts {
		idx := strconv.Itoa(i + 1)
		params.Set("HostName"+idx, h.Name)
		params.Set("RecordType"+idx, h.Type)
		params.Set("Address"+idx, h.Address)
		if h.MXPref != "" {
			params.Set("MXPref"+idx, h.MXPref)
		}
		if h.TTL != "" {
			params.Set("TTL"+idx, h.TTL)
		}
	}
	_, err := n.postCommand("namecheap.domains.dns.setHosts", params)
	return err
}

// UpsertRecord queries all host records and creates or updates a single A/AAAA record in Namecheap.
// UpsertRecord 查询现有主机记录并创建或原地更新 Namecheap 的单条 A/AAAA 记录。
func (n *NamecheapProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	sld, tld, sub, err := n.splitDomain(fqdn)
	if err != nil {
		return "", err
	}
	res, err := n.postCommand("namecheap.domains.dns.getHosts", url.Values{"SLD": {sld}, "TLD": {tld}})
	if err != nil {
		return "", err
	}
	if res.HostsResult == nil {
		return "", fmt.Errorf("Namecheap getHosts returned empty result block")
	}
	if strings.EqualFold(res.HostsResult.IsUsingOurDNS, "false") {
		return "", fmt.Errorf("domain %s.%s is not using Namecheap DNS servers", sld, tld)
	}

	hosts := res.HostsResult.Hosts
	var matchedIdx []int
	for i, h := range hosts {
		if strings.EqualFold(h.Type, recordType) && strings.EqualFold(h.Name, sub) {
			matchedIdx = append(matchedIdx, i)
		}
	}
	if len(matchedIdx) > 1 {
		return "", fmt.Errorf("multiple %s records found for %s (%d); skipping", recordType, fqdn, len(matchedIdx))
	}
	if len(matchedIdx) == 0 {
		hosts = append(hosts, ncHost{
			Name:    sub,
			Type:    recordType,
			Address: ip,
			TTL:     "300",
		})
		if err := n.setHosts(sld, tld, res.HostsResult.EmailType, hosts); err != nil {
			return "", err
		}
		return core.StatusCreated, nil
	}

	idx := matchedIdx[0]
	if core.EqualIP(hosts[idx].Address, ip) {
		return core.StatusUnchanged, nil
	}
	hosts[idx].Address = ip
	if err := n.setHosts(sld, tld, res.HostsResult.EmailType, hosts); err != nil {
		return "", err
	}
	return core.StatusUpdated, nil
}

func main() {
	core.RunWithFactory(func() (core.DNSProvider, error) {
		user, clientIP, _ := strings.Cut(os.Getenv("DNS_ID"), ":")
		if clientIP == "" {
			clientIP = "127.0.0.1"
		}
		provider := &NamecheapProvider{
			apiUser:  user,
			clientIP: clientIP,
			apiKey:   os.Getenv("DNS_SECRET"),
			domain:   os.Getenv("DNS_ZONE"),
		}
		if provider.apiUser == "" || provider.apiKey == "" || provider.domain == "" {
			return nil, fmt.Errorf("Error: environment variables DNS_ID (ApiUser:ClientIp), DNS_SECRET (ApiKey), and DNS_ZONE must be set")
		}
		return provider, nil
	})
}
