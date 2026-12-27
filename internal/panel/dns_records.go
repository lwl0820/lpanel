package panel

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type dnsZone struct {
	name, id string
	account  *dnsAccount
}

type dnsRecord struct {
	kind, value string
	disabled    bool
}

func (a *App) dnsZones(ctx context.Context, account dnsAccount) ([]dnsZone, error) {
	var zones []dnsZone
	add := func(name, id string) {
		name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
		zones = append(zones, dnsZone{name, id, &account})
	}
	for page := 1; ; page++ {
		offset := len(zones)
		var total int
		switch account.Provider {
		case "aliyun":
			data, err := a.aliyunDNS(ctx, account, "DescribeDomains", url.Values{
				"PageNumber": {strconv.Itoa(page)}, "PageSize": {"100"},
			})
			if err != nil {
				return nil, err
			}
			for _, item := range data.Domains.Domain {
				add(cmp.Or(item.PunyCode, item.DomainName), "")
			}
			total = data.TotalCount
		case "tencent":
			data, err := a.tencentDNS(ctx, account, "DescribeDomainList", map[string]any{"Offset": offset, "Limit": 100})
			if err != nil {
				return nil, err
			}
			for _, item := range data.DomainList {
				add(cmp.Or(item.Punycode, item.Name), "")
			}
			total = data.DomainCountInfo.DomainTotal
		case "dnspod":
			data, err := a.dnsPod(ctx, account, "Domain.List", url.Values{
				"offset": {strconv.Itoa(offset)}, "length": {"100"},
			})
			if err != nil {
				return nil, err
			}
			for _, item := range data.Domains {
				add(cmp.Or(item.Punycode, item.Name), "")
			}
			total = data.Info.DomainTotal
		case "cloudflare":
			items, pages, err := a.cloudflare[[]cloudflareItem](ctx, account, fmt.Sprintf("?page=%d&per_page=50", page), nil)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				add(item.Name, item.ID)
			}
			if page < pages {
				continue
			}
		}
		if len(zones) >= total || len(zones) == offset {
			return zones, nil
		}
	}
}

// 国内接口使用相对主机记录，Cloudflare 使用完整域名。
func (z dnsZone) host(domain string) string {
	if domain == z.name {
		return "@"
	}
	return strings.TrimSuffix(domain, "."+z.name)
}

func (a *App) dnsRecords(ctx context.Context, zone dnsZone, domain string) ([]dnsRecord, error) {
	account, host := *zone.account, zone.host(domain)
	var records []dnsRecord
	offset := 0
	for page := 1; ; page++ {
		var count, total int
		switch account.Provider {
		case "aliyun":
			data, err := a.aliyunDNS(ctx, account, "DescribeDomainRecords", url.Values{
				"DomainName": {zone.name}, "RRKeyWord": {host}, "SearchMode": {"COMBINATION"},
				"PageNumber": {strconv.Itoa(page)}, "PageSize": {"100"},
			})
			if err != nil {
				return nil, err
			}
			for _, item := range data.DomainRecords.Record {
				if strings.EqualFold(item.RR, host) {
					records = append(records, dnsRecord{item.Type, item.Value, strings.EqualFold(item.Status, "Disable")})
				}
			}
			count, total = len(data.DomainRecords.Record), data.TotalCount
		case "tencent":
			data, err := a.tencentDNS(ctx, account, "DescribeRecordList", map[string]any{
				"Domain": zone.name, "SubDomain": host, "ErrorOnEmpty": "no", "Offset": offset, "Limit": 100,
			})
			if err != nil {
				return nil, err
			}
			for _, item := range data.RecordList {
				if strings.EqualFold(item.Name, host) {
					records = append(records, dnsRecord{item.Type, item.Value, item.Status == "DISABLE"})
				}
			}
			count, total = len(data.RecordList), data.RecordCountInfo.TotalCount
		case "dnspod":
			data, err := a.dnsPod(ctx, account, "Record.List", url.Values{
				"domain": {zone.name}, "sub_domain": {host}, "offset": {strconv.Itoa(offset)}, "length": {"100"},
			})
			if err != nil {
				return nil, err
			}
			for _, item := range data.Records {
				if strings.EqualFold(item.Name, host) {
					records = append(records, dnsRecord{item.Type, item.Value, item.Enabled == "0"})
				}
			}
			count, total = len(data.Records), data.Info.RecordTotal
		case "cloudflare":
			path := fmt.Sprintf("/%s/dns_records?name=%s&page=%d&per_page=100", zone.id, url.QueryEscape(domain), page)
			items, pages, err := a.cloudflare[[]cloudflareItem](ctx, account, path, nil)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				if strings.EqualFold(strings.TrimSuffix(item.Name, "."), domain) {
					records = append(records, dnsRecord{item.Type, item.Content, false})
				}
			}
			if page < pages {
				continue
			}
		}
		offset += count
		if offset >= total || count == 0 {
			return records, nil
		}
	}
}

func (a *App) addDNSRecord(ctx context.Context, zone dnsZone, domain, kind, address string) error {
	account, host := *zone.account, zone.host(domain)
	var created bool
	switch account.Provider {
	case "aliyun":
		data, err := a.aliyunDNS(ctx, account, "AddDomainRecord", url.Values{
			"DomainName": {zone.name}, "RR": {host}, "Type": {kind}, "Value": {address},
		})
		if err != nil {
			return err
		}
		created = data.RecordId != ""
	case "tencent":
		data, err := a.tencentDNS(ctx, account, "CreateRecord", map[string]any{
			"Domain": zone.name, "SubDomain": host, "RecordType": kind, "RecordLine": "默认", "Value": address,
		})
		if err != nil {
			return err
		}
		created = data.RecordId != 0
	case "dnspod":
		data, err := a.dnsPod(ctx, account, "Record.Create", url.Values{
			"domain": {zone.name}, "sub_domain": {host}, "record_type": {kind}, "record_line": {"默认"}, "value": {address},
		})
		if err != nil {
			return err
		}
		created = data.Record.ID != ""
	case "cloudflare":
		body, err := json.Marshal(map[string]any{"name": domain, "type": kind, "content": address, "ttl": 1, "proxied": false})
		if err != nil {
			return err
		}
		item, _, err := a.cloudflare[cloudflareItem](ctx, account, "/"+zone.id+"/dns_records", body)
		if err != nil {
			return err
		}
		created = item.ID != ""
	}
	if !created {
		return errors.New("服务商未返回记录编号，请到服务商核对解析")
	}
	return nil
}
