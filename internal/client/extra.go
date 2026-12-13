package client

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// Loose JSON helpers (for answers Porkbun does not document the shape of)
// ---------------------------------------------------------------------------

// Obj is a decoded JSON object.
type Obj = map[string]interface{}

// Str returns m[key] as a string ("" if missing).
func Str(m Obj, key string) string {
	switch v := m[key].(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return fmt.Sprint(v)
	}
}

// Bool returns m[key] as a bool.
func Bool(m Obj, key string) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}

// Int returns m[key] as an int64.
func Int(m Obj, key string) int64 {
	n, _ := strconv.ParseInt(Str(m, key), 10, 64)
	return n
}

// Sub returns the first of m[keys...] that is an object.
func Sub(m Obj, keys ...string) Obj {
	for _, k := range keys {
		if o, ok := m[k].(map[string]interface{}); ok {
			return o
		}
	}
	return nil
}

// List returns the first of m[keys...] that is an array of objects.
func List(m Obj, keys ...string) []Obj {
	for _, k := range keys {
		if a, ok := m[k].([]interface{}); ok {
			out := make([]Obj, 0, len(a))
			for _, x := range a {
				if o, ok := x.(map[string]interface{}); ok {
					out = append(out, o)
				}
			}
			return out
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Cloudflare (domains Porkbun moved to the customer's Cloudflare account)
// ---------------------------------------------------------------------------

// CFRecord is a record in the domain's Cloudflare zone.
type CFRecord struct {
	ID        string
	Type      string
	Name      string
	Content   string
	TTL       int64
	Priority  int64
	Proxied   bool
	Proxiable bool
	Comment   string
	Data      Obj
}

func cfRecordFrom(o Obj) CFRecord {
	return CFRecord{
		ID: Str(o, "id"), Type: Str(o, "type"), Name: Str(o, "name"), Content: Str(o, "content"),
		TTL: Int(o, "ttl"), Priority: Int(o, "priority"), Proxied: Bool(o, "proxied"),
		Proxiable: Bool(o, "proxiable"), Comment: Str(o, "comment"), Data: Sub(o, "data"),
	}
}

// ListCFRecords returns the live records in the domain's Cloudflare zone.
func (c *Client) ListCFRecords(domain string) ([]CFRecord, error) {
	r, err := c.Raw("POST", "cloudflare/getRecords/"+Escape(domain), nil, nil)
	if err != nil {
		return nil, err
	}
	list := List(r, "records", "result", "dnsRecords")
	if list == nil {
		if z := Sub(r, "zone", "result"); z != nil {
			list = List(z, "records")
		}
	}
	out := make([]CFRecord, 0, len(list))
	for _, o := range list {
		out = append(out, cfRecordFrom(o))
	}
	return out, nil
}

// CFRecordInput is the body of createRecord/editRecord.
type CFRecordInput struct {
	Type     string
	Name     string
	Content  string
	TTL      int64
	Priority *int64
	Proxied  *bool
	Comment  string
	Data     Obj
}

func (in CFRecordInput) body() Obj {
	b := Obj{"type": in.Type, "name": in.Name, "comment": in.Comment}
	if in.Content != "" {
		b["content"] = in.Content
	}
	if in.TTL > 0 {
		b["ttl"] = in.TTL
	}
	if in.Priority != nil {
		b["priority"] = *in.Priority
	}
	if in.Proxied != nil {
		b["proxied"] = *in.Proxied
	}
	if in.Data != nil {
		b["data"] = in.Data
	}
	return b
}

func recordFromAnswer(r Obj) (CFRecord, bool) {
	if o := Sub(r, "record", "result", "created", "updated"); o != nil && Str(o, "id") != "" {
		return cfRecordFrom(o), true
	}
	if Str(r, "id") != "" {
		return cfRecordFrom(r), true
	}
	return CFRecord{}, false
}

// CreateCFRecord creates a record and returns it (ID may be empty if the
// answer did not carry it; callers then look it up).
func (c *Client) CreateCFRecord(domain string, in CFRecordInput) (CFRecord, []string, error) {
	var r Obj
	warn, err := c.Post("cloudflare/createRecord/"+Escape(domain), in.body(), &r)
	if err != nil {
		return CFRecord{}, nil, err
	}
	rec, _ := recordFromAnswer(r)
	return rec, warn, nil
}

// EditCFRecord updates a record.
func (c *Client) EditCFRecord(domain, id string, in CFRecordInput) ([]string, error) {
	return c.Post("cloudflare/editRecord/"+Escape(domain)+"/"+Escape(id), in.body(), nil)
}

// DeleteCFRecord deletes a record.
func (c *Client) DeleteCFRecord(domain, id string) error {
	_, err := c.Post("cloudflare/deleteRecord/"+Escape(domain)+"/"+Escape(id), nil, nil)
	return err
}

// SetCFProxy turns the orange cloud on or off for the given names (all
// proxiable records when names is empty).
func (c *Client) SetCFProxy(domain string, enabled bool, names []string) ([]string, error) {
	b := Obj{"enabled": enabled}
	if len(names) > 0 {
		b["records"] = names
	}
	return c.Post("cloudflare/setProxy/"+Escape(domain), b, nil)
}

// CFZoneSettingNames are the settings Porkbun lets you change.
var CFZoneSettingNames = []string{"ssl", "always_use_https", "automatic_https_rewrites", "min_tls_version", "development_mode", "cache_level"}

// GetCFZoneSettings returns the allowlisted zone settings.
func (c *Client) GetCFZoneSettings(domain string) (map[string]string, error) {
	r, err := c.Raw("POST", "cloudflare/getZoneSettings/"+Escape(domain), nil, nil)
	if err != nil {
		return nil, err
	}
	src := Sub(r, "settings", "zoneSettings", "result")
	if src == nil {
		src = r
	}
	out := map[string]string{}
	for _, k := range CFZoneSettingNames {
		v := src[k]
		if o, ok := v.(map[string]interface{}); ok { // {"value": "..."} form
			v = o["value"]
		}
		if v != nil {
			out[k] = Str(Obj{"v": v}, "v")
		}
	}
	return out, nil
}

// SetCFZoneSettings changes zone settings.
func (c *Client) SetCFZoneSettings(domain string, settings map[string]string) ([]string, error) {
	b := Obj{}
	for k, v := range settings {
		b[k] = v
	}
	return c.Post("cloudflare/setZoneSettings/"+Escape(domain), b, nil)
}

// ---------------------------------------------------------------------------
// Webhooks, Link in Bio order, email password
// ---------------------------------------------------------------------------

// RotateWebhookSecret makes a new signing secret.
func (c *Client) RotateWebhookSecret(id string) (*Webhook, error) {
	n, _ := strconv.ParseInt(id, 10, 64)
	var r webhookResp
	if _, err := c.Post("webhook/rotateSecret", Obj{"id": n}, &r); err != nil {
		return nil, err
	}
	return &r.Endpoint, nil
}

// ReorderLinkInBioLinks sets the order of every link on the page.
func (c *Client) ReorderLinkInBioLinks(domain string, ids []int64) error {
	_, err := c.Post("linkinbio/reorderLinks/"+Escape(domain), Obj{"ids": ids}, nil)
	return err
}

// SetEmailPassword sets an email hosting mailbox's password.
func (c *Client) SetEmailPassword(address, password string) ([]string, error) {
	return c.Post("email/setPassword", Obj{"emailAddress": address, "password": password}, nil)
}

// ---------------------------------------------------------------------------
// Hosting: staging, backups, directories
// ---------------------------------------------------------------------------

// Staging is a WordPress staging site.
type Staging struct {
	URL                string `json:"url"`
	Status             string `json:"status"`
	Operation          string `json:"operation"`
	OperationState     string `json:"operationState"`
	Environment        string `json:"environment"`
	CreatedAt          string `json:"createdAt"`
	PasswordProtection struct {
		Enabled  FlexBool `json:"enabled"`
		Password string   `json:"password"`
	} `json:"passwordProtection"`
	Outbound struct {
		BlockEmail       FlexBool `json:"blockEmail"`
		BlockAPIRequests FlexBool `json:"blockApiRequests"`
	} `json:"outbound"`
}

// GetStaging returns the staging site.
func (c *Client) GetStaging(domain string) (*Staging, error) {
	var r struct {
		Staging *Staging `json:"staging"`
	}
	if _, err := c.Post("hosting/getStaging/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	if r.Staging == nil {
		return nil, &APIError{Code: "STAGING_NOT_FOUND", Message: "no staging site"}
	}
	return r.Staging, nil
}

// CreateStaging builds a staging copy (from a backup pair when given).
func (c *Client) CreateStaging(domain, fsID, dbID string) (*Staging, error) {
	b := Obj{}
	if fsID != "" {
		b["fsId"] = fsID
	}
	if dbID != "" {
		b["dbId"] = dbID
	}
	var r struct {
		Staging Staging `json:"staging"`
	}
	if _, err := c.Post("hosting/createStaging/"+Escape(domain), b, &r); err != nil {
		return nil, err
	}
	return &r.Staging, nil
}

// HostingPost posts to any hosting/<op>/<domain> endpoint.
func (c *Client) HostingPost(domain, op string, body Obj) error {
	_, err := c.Post("hosting/"+op+"/"+Escape(domain), body, nil)
	return err
}

// Backup is one hosting backup.
type Backup struct {
	ID        string     `json:"id"`
	Type      string     `json:"type"`
	OnDemand  FlexBool   `json:"onDemand"`
	CreatedAt string     `json:"createdAt"`
	Bytes     FlexString `json:"bytes"`
}

// ListBackups returns the site's (or staging site's) backups, newest first.
func (c *Client) ListBackups(domain string, staging bool) ([]Backup, error) {
	var r struct {
		Backups []Backup `json:"backups"`
	}
	_, err := c.Post("hosting/backups/"+Escape(domain), Obj{"staging": staging, "limit": 1000}, &r)
	return r.Backups, err
}

// ListHostingFiles lists names under path in static hosting.
func (c *Client) ListHostingFiles(domain, path string) ([]string, error) {
	var r struct {
		Files []string `json:"files"`
	}
	_, err := c.Post("hosting/files/"+Escape(domain), Obj{"path": path}, &r)
	return r.Files, err
}

// ---------------------------------------------------------------------------
// Site shares, ANS agents
// ---------------------------------------------------------------------------

// Share is a site share.
type Share struct {
	ID          FlexString `json:"id"`
	Domain      string     `json:"domain"`
	SharedWith  string     `json:"sharedWith"`
	Status      string     `json:"status"`
	Expires     string     `json:"expires"`
	ShareURL    string     `json:"shareUrl"`
	ShareCode   string     `json:"shareCode"`
	AccessHours FlexString `json:"accessHours"`
	AccessUntil string     `json:"accessUntil"`
}

// CreateShare starts sharing a domain's site; the owner approves at approveUrl.
func (c *Client) CreateShare(domain, with string, claimHours, accessHours int64) (id, approveURL string, err error) {
	b := Obj{"domain": domain, "sharedWith": with}
	if claimHours > 0 {
		b["claimHours"] = claimHours
	}
	if accessHours > 0 {
		b["accessHours"] = accessHours
	}
	var r struct {
		ShareID    FlexString `json:"shareId"`
		ApproveURL string     `json:"approveUrl"`
	}
	_, err = c.Post("apikey/share", b, &r)
	return string(r.ShareID), r.ApproveURL, err
}

// ListShares returns every site share.
func (c *Client) ListShares() ([]Share, error) {
	var r struct {
		Shares []Share `json:"shares"`
	}
	_, err := c.Post("apikey/shares", nil, &r)
	return r.Shares, err
}

// RevokeShare ends a site share.
func (c *Client) RevokeShare(id string) error {
	n, _ := strconv.ParseInt(id, 10, 64)
	_, err := c.Post("apikey/revokeShare", Obj{"id": n}, nil)
	return err
}

// Agent is an ANS agent.
type Agent struct {
	AgentID     string `json:"agentId"`
	ANSName     string `json:"ansName"`
	Host        string `json:"host"`
	Version     string `json:"version"`
	Status      string `json:"status"`
	CertExpires string `json:"certExpires"`
}

// RegisterAgent registers an AI agent name. It is public and permanent.
func (c *Client) RegisterAgent(body Obj) (agentID, status, ansName string, err error) {
	var r struct {
		AgentID     string `json:"agentId"`
		AgentStatus string `json:"agentStatus"`
		ANSName     string `json:"ansName"`
	}
	_, err = c.Post("ans/register", body, &r)
	return r.AgentID, r.AgentStatus, r.ANSName, err
}

// AdvanceAgent runs one validation round and returns the new status.
func (c *Client) AdvanceAgent(id string) (string, error) {
	var r struct {
		AgentStatus string `json:"agentStatus"`
	}
	_, err := c.Post("ans/advance/"+Escape(id), nil, &r)
	return r.AgentStatus, err
}

// GetAgent returns an agent.
func (c *Client) GetAgent(id string) (*Agent, error) {
	var r struct {
		Agent Agent `json:"agent"`
	}
	if _, err := c.Post("ans/get/"+Escape(id), nil, &r); err != nil {
		return nil, err
	}
	return &r.Agent, nil
}

// EnableAgentDNSSEC turns on DNSSEC for the agent's domain.
func (c *Client) EnableAgentDNSSEC(id string) error {
	_, err := c.Post("ans/enableDnssec/"+Escape(id), nil, nil)
	return err
}

// RevokeAgent revokes an agent.
func (c *Client) RevokeAgent(id, reason string) error {
	b := Obj{"confirm": "revoke"}
	if reason != "" {
		b["reason"] = reason
	}
	_, err := c.Post("ans/revoke/"+Escape(id), b, nil)
	return err
}

// ---------------------------------------------------------------------------
// Purchases. Each takes an idempotency key; see PostIdempotent.
// ---------------------------------------------------------------------------

// DryRun is the answer of a purchase call with dryRun: true.
type DryRun struct {
	WouldSucceed    FlexBool   `json:"wouldSucceed"`
	Cost            FlexString `json:"cost"`
	CostDisplay     string     `json:"costDisplay"`
	SufficientFunds FlexBool   `json:"sufficientFunds"`
	Message         string     `json:"message"`
}

// Purchase holds the fields any purchase answer may carry.
type Purchase struct {
	OrderID        FlexString `json:"orderId"`
	TransferID     FlexString `json:"transferId"`
	Cost           FlexString `json:"cost"`
	Charged        FlexString `json:"charged"`
	ExpirationDate string     `json:"expirationDate"`
	Message        string     `json:"message"`
	Password       string     `json:"password"`
	Mailbox        *Mailbox   `json:"mailbox"`
}

// Buy posts a purchase endpoint. With dryRun it returns only the preview.
func (c *Client) Buy(endpoint, idemKey string, body Obj, dryRun bool) (*DryRun, *Purchase, []string, error) {
	b := Obj{}
	for k, v := range body {
		b[k] = v
	}
	if dryRun {
		b["dryRun"] = true
		var d DryRun
		_, err := c.Post(endpoint, b, &d)
		return &d, nil, nil, err
	}
	var p Purchase
	warn, err := c.PostIdempotent(endpoint, idemKey, b, &p)
	return nil, &p, warn, err
}

// HostingPlan is a hosting plan on sale.
type HostingPlan struct {
	Product        string     `json:"product"`
	Plan           string     `json:"plan"`
	SKU            string     `json:"sku"`
	Interval       string     `json:"interval"`
	Price          FlexString `json:"price"`
	PriceFormatted string     `json:"priceFormatted"`
	TrialDays      FlexString `json:"trialDays"`
	Name           string     `json:"name"`
	DisplayName    string     `json:"displayName"`
}

// ListHostingPlans returns the hosting plans on sale.
func (c *Client) ListHostingPlans() ([]HostingPlan, error) {
	var r struct {
		Plans []HostingPlan `json:"plans"`
	}
	_, err := c.Get("hosting/plans", nil, &r)
	return r.Plans, err
}

// AutoTopup is the account's auto top-up setting (amounts in US cents).
type AutoTopup struct {
	Enabled             FlexBool   `json:"enabled"`
	Threshold           FlexString `json:"threshold"`
	Amount              FlexString `json:"amount"`
	EffectiveAmount     FlexString `json:"effectiveAmount"`
	PaymentMethodOnFile FlexBool   `json:"paymentMethodOnFile"`
}

// GetAutoTopup reads the auto top-up setting.
func (c *Client) GetAutoTopup() (*AutoTopup, error) {
	var r AutoTopup
	if _, err := c.Get("account/autoTopup", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SetAutoTopup changes the auto top-up setting.
func (c *Client) SetAutoTopup(enabled bool, threshold, amount int64) (*AutoTopup, []string, error) {
	b := Obj{"enabled": enabled}
	if threshold > 0 {
		b["threshold"] = threshold
	}
	if amount > 0 {
		b["amount"] = amount
	}
	var r AutoTopup
	warn, err := c.Post("account/autoTopup", b, &r)
	return &r, warn, err
}

// TransferSetup is the state of a held inbound transfer.
type TransferSetup struct {
	Held      FlexBool `json:"held"`
	ZoneReady FlexBool `json:"zoneReady"`
}

// GetTransferSetup returns a held transfer's setup state.
func (c *Client) GetTransferSetup(domain string) (*TransferSetup, error) {
	var r TransferSetup
	if _, err := c.Get("domain/getTransferSetup/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// DomainPost posts to domain/<op>/<domain>.
func (c *Client) DomainPost(domain, op string, body Obj) error {
	_, err := c.Post("domain/"+op+"/"+Escape(domain), body, nil)
	return err
}

// RegistrationRequirements is what a TLD needs to be registered over the API.
type RegistrationRequirements struct {
	TLD                       string     `json:"tld"`
	APIRegisterable           FlexBool   `json:"apiRegisterable"`
	RegistrationDurationYears FlexString `json:"registrationDurationYears"`
	MaxRegistrationYears      FlexString `json:"maxRegistrationYears"`
	WhoisPrivacySupported     FlexBool   `json:"whoisPrivacySupported"`
	RequiresValidatedAddress  FlexBool   `json:"requiresValidatedAddress"`
	RegistrantOnly            FlexBool   `json:"registrantOnly"`
	NotAPIRegisterableReason  string     `json:"notApiRegisterableReason"`
}

// GetRegistrationRequirements returns a TLD's requirements.
func (c *Client) GetRegistrationRequirements(tld string) (*RegistrationRequirements, Obj, error) {
	raw, err := c.Raw("GET", "domain/getRegistrationRequirements/"+Escape(strings.TrimPrefix(tld, ".")), url.Values{}, nil)
	if err != nil {
		return nil, nil, err
	}
	var r RegistrationRequirements
	if err := remarshal(raw, &r); err != nil {
		return nil, nil, err
	}
	return &r, raw, nil
}
