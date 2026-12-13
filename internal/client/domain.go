package client

import (
	"encoding/json"
	"net/url"
	"strings"
)

func remarshal(in, out interface{}) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Domain is a domain in the account (/domain/get, /domain/listAll).
type Domain struct {
	Domain       string     `json:"domain"`
	Status       string     `json:"status"`
	TLD          string     `json:"tld"`
	CreateDate   string     `json:"createDate"`
	AddedDate    string     `json:"addedDate"`
	ExpireDate   string     `json:"expireDate"`
	SecurityLock FlexBool   `json:"securityLock"`
	WhoisPrivacy FlexBool   `json:"whoisPrivacy"`
	AutoRenew    FlexBool   `json:"autoRenew"`
	APIAccess    FlexBool   `json:"apiAccess"`
	NotLocal     FlexBool   `json:"notLocal"`
	Labels       []DomLabel `json:"labels"`
}

// DomLabel is a label attached to a domain in the Porkbun UI.
type DomLabel struct {
	ID    FlexString `json:"id"`
	Title string     `json:"title"`
	Color string     `json:"color"`
}

// GetDomain returns one domain in the account.
func (c *Client) GetDomain(domain string) (*Domain, error) {
	var r struct {
		Domain Domain `json:"domain"`
	}
	if _, err := c.Get("domain/get/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r.Domain, nil
}

// ListDomainsFilter narrows /domain/listAll. Empty fields are not sent.
type ListDomainsFilter map[string]interface{}

// ListDomains pages through /domain/listAll (1000 per page).
func (c *Client) ListDomains(filter ListDomainsFilter) ([]Domain, error) {
	var all []Domain
	for start := 0; ; {
		body := map[string]interface{}{"start": start, "includeLabels": "yes"}
		for k, v := range filter {
			body[k] = v
		}
		var r struct {
			Domains []Domain `json:"domains"`
		}
		if _, err := c.Post("domain/listAll", body, &r); err != nil {
			return nil, err
		}
		all = append(all, r.Domains...)
		if len(r.Domains) < 1000 {
			return all, nil
		}
		start += len(r.Domains)
	}
}

// GetNameservers returns the domain's nameservers at the registry.
func (c *Client) GetNameservers(domain string) ([]string, error) {
	var r struct {
		NS []string `json:"ns"`
	}
	_, err := c.Post("domain/getNs/"+Escape(domain), nil, &r)
	return r.NS, err
}

// UpdateNameservers sets the domain's nameservers.
func (c *Client) UpdateNameservers(domain string, ns []string) ([]string, error) {
	return c.Post("domain/updateNs/"+Escape(domain), map[string]interface{}{"ns": ns}, nil)
}

// UpdateDomainAutoRenew turns auto-renew on or off for one domain.
func (c *Client) UpdateDomainAutoRenew(domain string, on bool) error {
	st := "off"
	if on {
		st = "on"
	}
	var r struct {
		Results map[string]struct {
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"results"`
	}
	if _, err := c.Post("domain/updateAutoRenew/"+Escape(domain), map[string]interface{}{"status": st}, &r); err != nil {
		return err
	}
	for d, res := range r.Results {
		if strings.EqualFold(d, domain) && strings.EqualFold(res.Status, "ERROR") {
			return &APIError{Code: "AUTO_RENEW_FAILED", Message: res.Message}
		}
	}
	return nil
}

// GlueRecord is one glue host under a domain.
type GlueRecord struct {
	Host string   `json:"host"`
	V4   []string `json:"v4"`
	V6   []string `json:"v6"`
}

// ListGlue returns every glue host registered under the domain.
func (c *Client) ListGlue(domain string) ([]GlueRecord, error) {
	var r struct {
		Glue []GlueRecord `json:"glue"`
	}
	_, err := c.Post("domain/getGlue/"+Escape(domain), nil, &r)
	return r.Glue, err
}

// CreateGlue registers a glue host (subdomain is the label, e.g. "ns1").
func (c *Client) CreateGlue(domain, subdomain string, ips []string) ([]string, error) {
	return c.Post("domain/createGlue/"+Escape(domain)+"/"+Escape(subdomain), map[string]interface{}{"ips": ips}, nil)
}

// UpdateGlue replaces a glue host's addresses.
func (c *Client) UpdateGlue(domain, subdomain string, ips []string) ([]string, error) {
	return c.Post("domain/updateGlue/"+Escape(domain)+"/"+Escape(subdomain), map[string]interface{}{"ips": ips}, nil)
}

// DeleteGlue removes a glue host.
func (c *Client) DeleteGlue(domain, subdomain string) error {
	_, err := c.Post("domain/deleteGlue/"+Escape(domain)+"/"+Escape(subdomain), nil, nil)
	return err
}

// URLForward is one URL forward on a domain.
type URLForward struct {
	ID           FlexString `json:"id"`
	Subdomain    string     `json:"subdomain"`
	Location     string     `json:"location"`
	Type         string     `json:"type"`
	RedirectType FlexString `json:"redirectType"`
	IncludePath  FlexBool   `json:"includePath"`
	Wildcard     FlexBool   `json:"wildcard"`
}

// ListURLForwards returns the domain's URL forwards.
func (c *Client) ListURLForwards(domain string) ([]URLForward, error) {
	var r struct {
		Forwards []URLForward `json:"forwards"`
	}
	_, err := c.Post("domain/getUrlForwarding/"+Escape(domain), nil, &r)
	return r.Forwards, err
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// AddURLForward creates a URL forward. Porkbun does not return the new id;
// the caller finds it with ListURLForwards.
func (c *Client) AddURLForward(domain string, f URLForward) ([]string, error) {
	b := map[string]interface{}{
		"subdomain":   f.Subdomain,
		"location":    f.Location,
		"type":        f.Type,
		"includePath": yesNo(bool(f.IncludePath)),
		"wildcard":    yesNo(bool(f.Wildcard)),
	}
	if f.RedirectType != "" {
		b["redirectType"] = string(f.RedirectType)
	}
	return c.Post("domain/addUrlForward/"+Escape(domain), b, nil)
}

// DeleteURLForward removes a URL forward by id.
func (c *Client) DeleteURLForward(domain, id string) error {
	_, err := c.Post("domain/deleteUrlForward/"+Escape(domain)+"/"+Escape(id), nil, nil)
	return err
}

// Contact is one WHOIS contact.
type Contact struct {
	FirstName        string `json:"firstName"`
	LastName         string `json:"lastName"`
	Organization     string `json:"organization"`
	Address1         string `json:"address1"`
	Address2         string `json:"address2"`
	Address3         string `json:"address3"`
	City             string `json:"city"`
	State            string `json:"state"`
	PostalCode       string `json:"postalCode"`
	Country          string `json:"country"`
	Phone            string `json:"phone"`
	PhoneCountryCode string `json:"phoneCountryCode"`
	Fax              string `json:"fax"`
	Email            string `json:"email"`
}

// Contacts holds the four WHOIS contacts of a domain.
type Contacts struct {
	Registrant Contact `json:"registrant"`
	Admin      Contact `json:"admin"`
	Tech       Contact `json:"tech"`
	Billing    Contact `json:"billing"`
}

// GetContacts returns the domain's WHOIS contacts.
func (c *Client) GetContacts(domain string) (*Contacts, error) {
	var r struct {
		Contacts Contacts `json:"contacts"`
	}
	if _, err := c.Get("domain/getContacts/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r.Contacts, nil
}

// UpdateContacts sets the domain's WHOIS contacts. addressChoice is
// "use_as_entered" or "accept_suggestion" ("" lets Porkbun decide).
func (c *Client) UpdateContacts(domain string, ct Contacts, addressChoice string) ([]string, error) {
	b := map[string]interface{}{"contacts": ct}
	if addressChoice != "" {
		b["addressValidationChoice"] = addressChoice
	}
	return c.Post("domain/updateContacts/"+Escape(domain), b, nil)
}

// Availability is the answer of /domain/checkDomain/{domain}.
type Availability struct {
	Avail          FlexBool   `json:"avail"`
	Type           string     `json:"type"`
	Price          FlexString `json:"price"`
	RegularPrice   FlexString `json:"regularPrice"`
	FirstYearPromo FlexBool   `json:"firstYearPromo"`
	Premium        FlexBool   `json:"premium"`
	MinDuration    FlexString `json:"minDuration"`
	InYourAccount  FlexBool   `json:"inYourAccount"`
	Note           string     `json:"note"`
	Additional     struct {
		Renewal struct {
			Price        FlexString `json:"price"`
			RegularPrice FlexString `json:"regularPrice"`
		} `json:"renewal"`
		Transfer struct {
			Price        FlexString `json:"price"`
			RegularPrice FlexString `json:"regularPrice"`
		} `json:"transfer"`
	} `json:"additional"`
}

// CheckDomain checks whether a domain can be registered and at what price.
func (c *Client) CheckDomain(domain string) (*Availability, error) {
	var r struct {
		Response Availability `json:"response"`
	}
	if _, err := c.Post("domain/checkDomain/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r.Response, nil
}

// TLDPrice is one TLD's price list (USD, as strings like "9.73").
type TLDPrice struct {
	Registration FlexString `json:"registration"`
	Renewal      FlexString `json:"renewal"`
	Transfer     FlexString `json:"transfer"`
	SpecialType  FlexString `json:"specialType"`
}

// GetPricing returns prices for the given TLDs, or every TLD when empty.
func (c *Client) GetPricing(tlds []string) (map[string]TLDPrice, error) {
	q := url.Values{}
	if len(tlds) > 0 {
		q.Set("tlds", strings.Join(tlds, ","))
	}
	var r struct {
		Pricing map[string]TLDPrice `json:"pricing"`
	}
	_, err := c.Get("pricing/get", q, &r)
	return r.Pricing, err
}

// SSLBundle is the free certificate Porkbun issues for a domain.
type SSLBundle struct {
	CertificateChain string `json:"certificatechain"`
	PrivateKey       string `json:"privatekey"`
	PublicKey        string `json:"publickey"`
}

// GetSSLBundle returns the domain's certificate bundle.
func (c *Client) GetSSLBundle(domain string) (*SSLBundle, error) {
	var r SSLBundle
	if _, err := c.Post("ssl/retrieve/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Transfer is the state of an inbound transfer.
type Transfer struct {
	Domain            string     `json:"domain"`
	Status            string     `json:"status"`
	StatusDescription string     `json:"statusDescription"`
	TransferDate      string     `json:"transferDate"`
	OrderID           FlexString `json:"orderId"`
}

// GetTransfer returns an inbound transfer's state.
func (c *Client) GetTransfer(domain string) (*Transfer, error) {
	var r struct {
		Transfer Transfer `json:"transfer"`
	}
	if _, err := c.Get("domain/getTransfer/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r.Transfer, nil
}

// Ping checks the credentials and returns the caller's IP.
type Ping struct {
	YourIP           string   `json:"yourIp"`
	XForwardedFor    string   `json:"xForwardedFor"`
	CredentialsValid FlexBool `json:"credentialsValid"`
	Account          string   `json:"account"`
	Scopes           []string `json:"scopes"`
	Domains          []string `json:"domains"`
}

// Ping calls /ping.
func (c *Client) Ping() (*Ping, error) {
	var r Ping
	if _, err := c.Post("ping", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Balance is the account credit.
type Balance struct {
	Balance FlexString `json:"balance"`
	Display string     `json:"display"`
}

// GetBalance returns the account credit (balance is in cents).
func (c *Client) GetBalance() (*Balance, error) {
	var r Balance
	if _, err := c.Get("account/balance", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
