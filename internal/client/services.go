package client

import (
	"encoding/base64"
	"net/url"
	"strconv"
)

// ---------------------------------------------------------------------------
// Email forwarding and mailboxes
// ---------------------------------------------------------------------------

// EmailForward is one address forward on a domain.
type EmailForward struct {
	Address   string `json:"address"`
	ForwardTo string `json:"forwardTo"`
	Created   string `json:"created"`
}

// ListEmailForwards returns the domain's email forwards.
func (c *Client) ListEmailForwards(domain string) ([]EmailForward, error) {
	var r struct {
		Forwards []EmailForward `json:"forwards"`
	}
	_, err := c.Post("email/getForwards/"+Escape(domain), nil, &r)
	return r.Forwards, err
}

// AddEmailForward forwards address (local part or full address) to forwardTo.
// confirmDNS lets Porkbun change the MX/SPF records it needs.
func (c *Client) AddEmailForward(domain, address, forwardTo string, confirmDNS bool) ([]string, error) {
	return c.Post("email/addForward/"+Escape(domain), map[string]interface{}{
		"address": address, "forwardTo": forwardTo, "confirmDnsChanges": confirmDNS,
	}, nil)
}

// DeleteEmailForward removes one address -> destination forward.
func (c *Client) DeleteEmailForward(domain, address, forwardTo string) error {
	_, err := c.Post("email/deleteForward/"+Escape(domain), map[string]interface{}{
		"address": address, "forwardTo": forwardTo,
	}, nil)
	return err
}

// Mailbox is a hosted mailbox.
type Mailbox struct {
	ID           FlexString `json:"id"`
	Address      string     `json:"address"`
	Status       string     `json:"status"`
	Trial        FlexBool   `json:"trial"`
	Expires      string     `json:"expires"`
	Quota        string     `json:"quota"`
	AutoRenews   FlexBool   `json:"autoRenews"`
	RenewalPrice FlexString `json:"renewalPrice"`
}

// ListMailboxes returns the domain's hosted mailboxes.
func (c *Client) ListMailboxes(domain string) ([]Mailbox, error) {
	var r struct {
		Mailboxes []Mailbox `json:"mailboxes"`
	}
	_, err := c.Post("email/getMailboxes/"+Escape(domain), nil, &r)
	return r.Mailboxes, err
}

// ---------------------------------------------------------------------------
// Webhooks
// ---------------------------------------------------------------------------

// Webhook is a webhook endpoint.
type Webhook struct {
	ID                  FlexString `json:"id"`
	URL                 string     `json:"url"`
	Secret              string     `json:"secret"`
	Events              []string   `json:"events"`
	Status              string     `json:"status"`
	ConsecutiveFailures FlexString `json:"consecutiveFailures"`
	LastSuccessDate     string     `json:"lastSuccessDate"`
	LastFailureDate     string     `json:"lastFailureDate"`
	LastError           string     `json:"lastError"`
	CreateDate          string     `json:"createDate"`
}

type webhookResp struct {
	Endpoint Webhook `json:"endpoint"`
}

// CreateWebhook registers an endpoint. An empty events list means all events.
func (c *Client) CreateWebhook(urlStr string, events []string) (*Webhook, error) {
	b := map[string]interface{}{"url": urlStr}
	if len(events) > 0 {
		b["events"] = events
	}
	var r webhookResp
	if _, err := c.Post("webhook/create", b, &r); err != nil {
		return nil, err
	}
	return &r.Endpoint, nil
}

// GetWebhook returns one endpoint.
func (c *Client) GetWebhook(id string) (*Webhook, error) {
	var r webhookResp
	if _, err := c.Get("webhook/get/"+Escape(id), nil, &r); err != nil {
		return nil, err
	}
	return &r.Endpoint, nil
}

// ListWebhooks returns every endpoint.
func (c *Client) ListWebhooks() ([]Webhook, error) {
	var r struct {
		Endpoints []Webhook `json:"endpoints"`
	}
	_, err := c.Get("webhook/list", nil, &r)
	return r.Endpoints, err
}

// UpdateWebhook changes an endpoint's url, events and status.
func (c *Client) UpdateWebhook(id, urlStr string, events []string, status string) (*Webhook, error) {
	n, _ := strconv.ParseInt(id, 10, 64)
	b := map[string]interface{}{"id": n, "url": urlStr, "events": events}
	if status != "" {
		b["status"] = status
	}
	var r webhookResp
	if _, err := c.Post("webhook/update", b, &r); err != nil {
		return nil, err
	}
	return &r.Endpoint, nil
}

// DeleteWebhook removes an endpoint.
func (c *Client) DeleteWebhook(id string) error {
	n, _ := strconv.ParseInt(id, 10, 64)
	_, err := c.Post("webhook/delete", map[string]interface{}{"id": n}, nil)
	return err
}

// ListWebhookEventTypes returns the event names an endpoint can subscribe to.
func (c *Client) ListWebhookEventTypes() ([]string, error) {
	var r struct {
		EventTypes []string `json:"eventTypes"`
	}
	_, err := c.Get("webhook/eventTypes", nil, &r)
	return r.EventTypes, err
}

// ---------------------------------------------------------------------------
// Link in Bio
// ---------------------------------------------------------------------------

// LinkInBioLink is one link on a Link in Bio page.
type LinkInBioLink struct {
	ID         FlexString           `json:"id"`
	Type       string               `json:"type"`
	Title      string               `json:"title"`
	URL        string               `json:"url"`
	Enabled    FlexBool             `json:"enabled"`
	Position   FlexString           `json:"position"`
	StartDate  string               `json:"startDate"`
	EndDate    string               `json:"endDate"`
	Animation  string               `json:"animation"`
	Protection *LinkInBioProtection `json:"protection"`
	ImageURL   string               `json:"imageUrl"`
}

// LinkInBioProtection gates a link behind a code, birthday or warning.
type LinkInBioProtection struct {
	Type        string `json:"type"`
	Value       string `json:"value"`
	Explanation string `json:"explanation"`
}

// LinkInBio is a Link in Bio page.
type LinkInBio struct {
	Domain   string `json:"domain"`
	URL      string `json:"url"`
	Delivery string `json:"delivery"`
	Status   string `json:"status"`
	Plan     struct {
		Name string   `json:"name"`
		Free FlexBool `json:"free"`
	} `json:"plan"`
	Profile struct {
		Title     string `json:"title"`
		Bio       string `json:"bio"`
		AvatarURL string `json:"avatarUrl"`
	} `json:"profile"`
	Links      []LinkInBioLink   `json:"links"`
	Socials    map[string]string `json:"socials"`
	Appearance struct {
		Preset               string     `json:"preset"`
		FontFamily           string     `json:"fontFamily"`
		ButtonStyle          string     `json:"buttonStyle"`
		Radius               FlexString `json:"radius"`
		PageBackgroundMode   string     `json:"pageBackgroundMode"`
		TextAlign            string     `json:"textAlign"`
		PageBackgroundColor  string     `json:"pageBackgroundColor"`
		PageBackgroundColor2 string     `json:"pageBackgroundColor2"`
		PageColor            string     `json:"pageColor"`
		BoxBackgroundColor   string     `json:"boxBackgroundColor"`
		BorderColor          string     `json:"borderColor"`
	} `json:"appearance"`
	Settings struct {
		SensitiveContent FlexString        `json:"sensitiveContent"`
		Analytics        map[string]string `json:"analytics"`
	} `json:"settings"`
}

type linkInBioResp struct {
	LinkInBio LinkInBio     `json:"linkInBio"`
	Link      LinkInBioLink `json:"link"`
}

// GetLinkInBio returns the domain's Link in Bio page.
func (c *Client) GetLinkInBio(domain string) (*LinkInBio, error) {
	var r linkInBioResp
	if _, err := c.Post("linkinbio/get/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r.LinkInBio, nil
}

// CreateLinkInBio turns on the free Link in Bio page (this points the
// domain at Porkbun's nameservers when agreeNS is true).
func (c *Client) CreateLinkInBio(domain string, agreeNS bool) (*LinkInBio, error) {
	var r linkInBioResp
	if _, err := c.Post("linkinbio/create/"+Escape(domain), map[string]interface{}{"agreeToNameserverChange": agreeNS}, &r); err != nil {
		return nil, err
	}
	return &r.LinkInBio, nil
}

// LinkInBioUpdate posts to one of the linkinbio/update* endpoints
// ("updateProfile", "updateSocials", "updateAppearance", "updateSettings").
func (c *Client) LinkInBioUpdate(domain, op string, body map[string]interface{}) error {
	_, err := c.Post("linkinbio/"+op+"/"+Escape(domain), body, nil)
	return err
}

// AddLinkInBioLink adds a link and returns it.
func (c *Client) AddLinkInBioLink(domain string, body map[string]interface{}) (*LinkInBioLink, error) {
	var r linkInBioResp
	if _, err := c.Post("linkinbio/addLink/"+Escape(domain), body, &r); err != nil {
		return nil, err
	}
	return &r.Link, nil
}

// EditLinkInBioLink changes a link (body must hold "id").
func (c *Client) EditLinkInBioLink(domain string, body map[string]interface{}) (*LinkInBioLink, error) {
	var r linkInBioResp
	if _, err := c.Post("linkinbio/editLink/"+Escape(domain), body, &r); err != nil {
		return nil, err
	}
	return &r.Link, nil
}

// DeleteLinkInBioLink removes a link.
func (c *Client) DeleteLinkInBioLink(domain string, id int64) error {
	_, err := c.Post("linkinbio/deleteLink/"+Escape(domain), map[string]interface{}{"id": id}, nil)
	return err
}

// ---------------------------------------------------------------------------
// Hosting
// ---------------------------------------------------------------------------

// Hosting is the hosting product on a domain.
type Hosting struct {
	Domain     string   `json:"domain"`
	Product    string   `json:"product"`
	Status     string   `json:"status"`
	Plan       string   `json:"plan"`
	Server     string   `json:"server"`
	IsTrial    FlexBool `json:"isTrial"`
	AutoRenew  FlexBool `json:"autoRenew"`
	ExpireDate string   `json:"expireDate"`
	WordPress  *struct {
		RestURL  string `json:"restUrl"`
		AdminURL string `json:"adminUrl"`
		Site     *struct {
			PHPVersion           string   `json:"phpVersion"`
			AvailablePHPVersions []string `json:"availablePhpVersions"`
			WordPressVersion     string   `json:"wordPressVersion"`
			SearchVisibility     *struct {
				Visible *bool `json:"visible"`
			} `json:"searchVisibility"`
		} `json:"site"`
	} `json:"wordpress"`
}

// GetHosting returns the domain's hosting.
func (c *Client) GetHosting(domain string) (*Hosting, error) {
	var r struct {
		Hosting Hosting `json:"hosting"`
	}
	if _, err := c.Get("hosting/get/"+Escape(domain), nil, &r); err != nil {
		return nil, err
	}
	return &r.Hosting, nil
}

// HostingSet posts one hosting setting ("updateAutoRenew", "setPhpVersion",
// "setWordPressVersion", "setSearchVisibility").
func (c *Client) HostingSet(domain, op string, body map[string]interface{}) error {
	_, err := c.Post("hosting/"+op+"/"+Escape(domain), body, nil)
	return err
}

// HostingFile is a file read back from static hosting.
type HostingFile struct {
	Path    string     `json:"path"`
	Size    FlexString `json:"size"`
	Text    *string    `json:"text"`
	Content *string    `json:"content"`
	Error   string     `json:"error"`
}

// Bytes returns the file content.
func (f HostingFile) Bytes() ([]byte, error) {
	if f.Content != nil && *f.Content != "" {
		return base64.StdEncoding.DecodeString(*f.Content)
	}
	if f.Text != nil {
		return []byte(*f.Text), nil
	}
	return nil, nil
}

// DeployHostingFile uploads one file to static hosting.
func (c *Client) DeployHostingFile(domain, path string, content []byte) error {
	var r struct {
		Skipped []struct {
			Path   string `json:"path"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	_, err := c.Post("hosting/deploy/"+Escape(domain), map[string]interface{}{
		"files": []map[string]string{{"path": path, "content": base64.StdEncoding.EncodeToString(content)}},
	}, &r)
	if err != nil {
		return err
	}
	if len(r.Skipped) > 0 {
		return &APIError{Code: "FILE_SKIPPED", Message: r.Skipped[0].Path + ": " + r.Skipped[0].Reason}
	}
	return nil
}

// GetHostingFile reads one file back, or nil if it is not there.
func (c *Client) GetHostingFile(domain, path string) (*HostingFile, error) {
	var r struct {
		Files []HostingFile `json:"files"`
	}
	if _, err := c.Post("hosting/getFile/"+Escape(domain), map[string]interface{}{"path": path}, &r); err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, f := range r.Files {
		if f.Path == path || len(r.Files) == 1 {
			if f.Error != "" {
				return nil, nil
			}
			return &f, nil
		}
	}
	return nil, nil
}

// DeleteHostingFile removes one file.
func (c *Client) DeleteHostingFile(domain, path string) error {
	_, err := c.Post("hosting/deleteFile/"+Escape(domain), map[string]interface{}{"path": path}, nil)
	return err
}

// WPCredentials is a WordPress application password.
type WPCredentials struct {
	Username            string `json:"username"`
	ApplicationPassword string `json:"applicationPassword"`
	Role                string `json:"role"`
	Name                string `json:"name"`
	RestURL             string `json:"restUrl"`
	Authorization       string `json:"authorization"`
	UUID                string `json:"uuid"`
}

// CreateWPCredentials mints a WordPress application password.
func (c *Client) CreateWPCredentials(domain, role, name string) (*WPCredentials, error) {
	b := map[string]interface{}{"role": role}
	if role == "administrator" {
		b["acknowledgeFullAccess"] = true
	}
	if name != "" {
		b["name"] = name
	}
	var r struct {
		Credentials WPCredentials `json:"credentials"`
	}
	if _, err := c.Post("hosting/createWpCredentials/"+Escape(domain), b, &r); err != nil {
		return nil, err
	}
	return &r.Credentials, nil
}

// ListWPCredentials returns the site's application passwords as raw objects.
func (c *Client) ListWPCredentials(domain string) ([]map[string]interface{}, error) {
	var r struct {
		Credentials []map[string]interface{} `json:"credentials"`
	}
	_, err := c.Get("hosting/getWpCredentials/"+Escape(domain), nil, &r)
	return r.Credentials, err
}

// DeleteWPCredentials revokes one application password by uuid.
func (c *Client) DeleteWPCredentials(domain, uuid string) error {
	_, err := c.Post("hosting/deleteWpCredentials/"+Escape(domain), map[string]interface{}{"uuid": uuid}, nil)
	return err
}

// ---------------------------------------------------------------------------
// Raw reads
// ---------------------------------------------------------------------------

// Raw calls any endpoint and returns the decoded JSON answer.
func (c *Client) Raw(method, endpoint string, query url.Values, body map[string]interface{}) (map[string]interface{}, error) {
	var r map[string]interface{}
	_, err := c.Do(method, endpoint, query, body, &r)
	return r, err
}
