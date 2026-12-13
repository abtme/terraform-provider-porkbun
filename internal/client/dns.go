package client

import (
	"strings"
)

// DNSRecord is one record as /dns/retrieve returns it. Name is the full
// name (e.g. "www.example.com"); use Subdomain to get the label part.
type DNSRecord struct {
	ID      FlexString `json:"id"`
	Name    string     `json:"name"`
	Type    string     `json:"type"`
	Content string     `json:"content"`
	TTL     FlexString `json:"ttl"`
	Prio    FlexString `json:"prio"`
	Notes   FlexString `json:"notes"`
}

// Subdomain returns the record's name relative to domain ("" for the apex).
func Subdomain(fqdn, domain string) string {
	n := strings.TrimSuffix(strings.ToLower(fqdn), ".")
	d := strings.TrimSuffix(strings.ToLower(domain), ".")
	if n == d {
		return ""
	}
	if strings.HasSuffix(n, "."+d) {
		return fqdn[:len(n)-len(d)-1]
	}
	return fqdn
}

// DNSRecordInput is the body for /dns/create and /dns/edit.
type DNSRecordInput struct {
	Name    string
	Type    string
	Content string
	TTL     int64 // 0 = account default
	Prio    int64
	Notes   string
}

func (in DNSRecordInput) body() map[string]interface{} {
	b := map[string]interface{}{
		"name":    in.Name,
		"type":    in.Type,
		"content": in.Content,
		"prio":    in.Prio,
		"notes":   in.Notes,
	}
	if in.TTL > 0 {
		b["ttl"] = in.TTL
	}
	return b
}

type dnsRetrieveResp struct {
	Cloudflare string      `json:"cloudflare"`
	Records    []DNSRecord `json:"records"`
}

// ListDNSRecords returns every record in the domain's zone.
func (c *Client) ListDNSRecords(domain string) ([]DNSRecord, error) {
	var r dnsRetrieveResp
	_, err := c.Post("dns/retrieve/"+Escape(domain), nil, &r)
	return r.Records, err
}

// ListDNSRecordsByNameType returns records matching a type and subdomain
// ("" for the apex).
func (c *Client) ListDNSRecordsByNameType(domain, rtype, subdomain string) ([]DNSRecord, error) {
	var r dnsRetrieveResp
	p := "dns/retrieveByNameType/" + Escape(domain) + "/" + Escape(rtype)
	if subdomain != "" {
		p += "/" + Escape(subdomain)
	}
	_, err := c.Post(p, nil, &r)
	return r.Records, err
}

// GetDNSRecord returns one record, or nil if it no longer exists.
func (c *Client) GetDNSRecord(domain, id string) (*DNSRecord, error) {
	var r dnsRetrieveResp
	_, err := c.Post("dns/retrieve/"+Escape(domain)+"/"+Escape(id), nil, &r)
	if err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	for i := range r.Records {
		if string(r.Records[i].ID) == id {
			return &r.Records[i], nil
		}
	}
	return nil, nil
}

// CreateDNSRecord creates a record and returns its id.
func (c *Client) CreateDNSRecord(domain string, in DNSRecordInput) (string, []string, error) {
	var r struct {
		ID FlexString `json:"id"`
	}
	warn, err := c.Post("dns/create/"+Escape(domain), in.body(), &r)
	return string(r.ID), warn, err
}

// EditDNSRecord replaces a record's fields.
func (c *Client) EditDNSRecord(domain, id string, in DNSRecordInput) ([]string, error) {
	return c.Post("dns/edit/"+Escape(domain)+"/"+Escape(id), in.body(), nil)
}

// DeleteDNSRecord deletes a record by id.
func (c *Client) DeleteDNSRecord(domain, id string) error {
	_, err := c.Post("dns/delete/"+Escape(domain)+"/"+Escape(id), nil, nil)
	return err
}

// DNSSECRecord is a DS record held at the registry.
type DNSSECRecord struct {
	KeyTag          FlexString `json:"keyTag"`
	Alg             FlexString `json:"alg"`
	DigestType      FlexString `json:"digestType"`
	Digest          string     `json:"digest"`
	MaxSigLife      FlexString `json:"maxSigLife,omitempty"`
	KeyDataFlags    FlexString `json:"keyDataFlags,omitempty"`
	KeyDataProtocol FlexString `json:"keyDataProtocol,omitempty"`
	KeyDataAlgo     FlexString `json:"keyDataAlgo,omitempty"`
	KeyDataPubKey   string     `json:"keyDataPubKey,omitempty"`
	PubKey          string     `json:"pubKey,omitempty"`
}

// ListDNSSECRecords returns the DS records keyed by key tag. Porkbun answers
// with an object keyed by key tag, or an empty array when there are none.
func (c *Client) ListDNSSECRecords(domain string) (map[string]DNSSECRecord, error) {
	var r struct {
		Records interface{} `json:"records"`
	}
	if _, err := c.Post("dns/getDnssecRecords/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	out := map[string]DNSSECRecord{}
	if err := remarshal(r.Records, &out); err != nil {
		var list []DNSSECRecord
		if err2 := remarshal(r.Records, &list); err2 != nil {
			return nil, err
		}
		for _, rec := range list {
			out[string(rec.KeyTag)] = rec
		}
	}
	for k, rec := range out {
		if rec.KeyTag == "" {
			rec.KeyTag = FlexString(k)
			out[k] = rec
		}
	}
	return out, nil
}

// CreateDNSSECRecord adds a DS record at the registry.
func (c *Client) CreateDNSSECRecord(domain string, rec DNSSECRecord) ([]string, error) {
	b := map[string]interface{}{
		"keyTag":     string(rec.KeyTag),
		"alg":        string(rec.Alg),
		"digestType": string(rec.DigestType),
		"digest":     rec.Digest,
	}
	for k, v := range map[string]string{
		"maxSigLife":      string(rec.MaxSigLife),
		"keyDataFlags":    string(rec.KeyDataFlags),
		"keyDataProtocol": string(rec.KeyDataProtocol),
		"keyDataAlgo":     string(rec.KeyDataAlgo),
		"keyDataPubKey":   rec.KeyDataPubKey,
	} {
		if v != "" {
			b[k] = v
		}
	}
	return c.Post("dns/createDnssecRecord/"+Escape(domain), b, nil)
}

// DeleteDNSSECRecord removes a DS record by key tag.
func (c *Client) DeleteDNSSECRecord(domain, keyTag string) error {
	_, err := c.Post("dns/deleteDnssecRecord/"+Escape(domain)+"/"+Escape(keyTag), nil, nil)
	return err
}
