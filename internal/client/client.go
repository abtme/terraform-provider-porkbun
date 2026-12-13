// Package client is a small Porkbun API v3 client used by the Terraform
// provider. Every call authenticates with the X-API-Key/X-Secret-API-Key
// headers (and, on POST, the apikey/secretapikey body fields too, which every
// endpoint accepts).
package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is Porkbun's dual-stack API endpoint.
const DefaultBaseURL = "https://api.porkbun.com/api/json/v3"

// Client talks to the Porkbun API.
type Client struct {
	BaseURL      string
	APIKey       string
	SecretAPIKey string
	HTTPClient   *http.Client
	// MaxRetries is how many times a 429 (rate limited) call is retried,
	// waiting for the server's Retry-After each time.
	MaxRetries int
	// UserAgent is sent with every request.
	UserAgent string
	// AllowPurchases lets resources that spend money create things.
	AllowPurchases bool
}

// New returns a client for the given base URL and key pair.
func New(baseURL, apiKey, secretAPIKey string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		APIKey:       apiKey,
		SecretAPIKey: secretAPIKey,
		HTTPClient:   &http.Client{Timeout: 60 * time.Second},
		MaxRetries:   5,
		UserAgent:    "terraform-provider-porkbun",
	}
}

// APIError is an error answer from Porkbun ("status": "ERROR").
type APIError struct {
	HTTPStatus int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString("Porkbun API error")
	if e.HTTPStatus != 0 {
		fmt.Fprintf(&b, " (HTTP %d)", e.HTTPStatus)
	}
	if e.Code != "" {
		fmt.Fprintf(&b, " %s", e.Code)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

// IsNotFound reports whether err means the object does not exist.
func IsNotFound(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	if ae.HTTPStatus == http.StatusNotFound || strings.Contains(ae.Code, "NOT_FOUND") {
		return true
	}
	m := strings.ToLower(ae.Message)
	return strings.Contains(m, "not found") || strings.Contains(m, "does not exist") ||
		strings.Contains(m, "invalid record id") || strings.Contains(m, "no record")
}

type envelope struct {
	Status  string   `json:"status"`
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Warn    []string `json:"warnings"`
}

func debugHTTP() bool { return os.Getenv("PORKBUN_DEBUG_HTTP") != "" }

func (c *Client) redact(s string) string {
	for _, k := range []string{c.APIKey, c.SecretAPIKey} {
		if k != "" {
			s = strings.ReplaceAll(s, k, "[redacted]")
		}
	}
	return s
}

// Escape path-escapes one segment of an endpoint path.
func Escape(s string) string { return url.PathEscape(s) }

// Get calls a read endpoint with GET.
func (c *Client) Get(endpoint string, query url.Values, out interface{}) ([]string, error) {
	return c.Do(http.MethodGet, endpoint, query, nil, out)
}

// Post calls an endpoint with POST and a JSON body (may be nil).
func (c *Client) Post(endpoint string, body map[string]interface{}, out interface{}) ([]string, error) {
	return c.Do(http.MethodPost, endpoint, nil, body, out)
}

// Do performs one API call and decodes the JSON answer into out (if non-nil).
// It returns any "warnings" Porkbun sent with a successful answer.
func (c *Client) Do(method, endpoint string, query url.Values, body map[string]interface{}, out interface{}) ([]string, error) {
	return c.do(method, endpoint, query, body, out, "")
}

// PostIdempotent is Post with an Idempotency-Key header: Porkbun replays the
// first answer for 24 hours, so a retried purchase cannot charge twice.
func (c *Client) PostIdempotent(endpoint, key string, body map[string]interface{}, out interface{}) ([]string, error) {
	return c.do(http.MethodPost, endpoint, nil, body, out, key)
}

func (c *Client) do(method, endpoint string, query url.Values, body map[string]interface{}, out interface{}, idemKey string) ([]string, error) {
	reqURL := c.BaseURL + "/" + strings.TrimLeft(endpoint, "/")
	if len(query) > 0 {
		reqURL += "?" + query.Encode()
	}

	var payload []byte
	if method != http.MethodGet {
		b := map[string]interface{}{}
		for k, v := range body {
			b[k] = v
		}
		b["apikey"] = c.APIKey
		b["secretapikey"] = c.SecretAPIKey
		var err error
		if payload, err = json.Marshal(b); err != nil {
			return nil, fmt.Errorf("encoding request body: %w", err)
		}
	}

	for attempt := 0; ; attempt++ {
		respBody, status, retryAfter, err := c.once(method, reqURL, payload, idemKey)
		if err != nil {
			return nil, err
		}
		if status == http.StatusTooManyRequests && attempt < c.MaxRetries {
			time.Sleep(retryAfter)
			continue
		}
		return c.decode(status, respBody, out)
	}
}

func (c *Client) once(method, reqURL string, payload []byte, idemKey string) ([]byte, int, time.Duration, error) {
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	if debugHTTP() {
		fmt.Fprintf(os.Stderr, "PORKBUN_DEBUG_HTTP: %s %s body=%s\n", method, reqURL, c.redact(string(payload)))
	}
	req, err := http.NewRequest(method, reqURL, rdr)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-API-Key", c.APIKey)
	req.Header.Set("X-Secret-API-Key", c.SecretAPIKey)
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("request to %s failed: %w", reqURL, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("reading response: %w", err)
	}
	if debugHTTP() {
		fmt.Fprintf(os.Stderr, "PORKBUN_DEBUG_HTTP: %s body=%s\n", resp.Status, c.redact(string(b)))
	}
	wait := 2 * time.Second
	if s := resp.Header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n < 300 {
			wait = time.Duration(n)*time.Second + 250*time.Millisecond
		}
	}
	return b, resp.StatusCode, wait, nil
}

func (c *Client) decode(status int, body []byte, out interface{}) ([]string, error) {
	var env envelope
	jsonErr := json.Unmarshal(body, &env)
	if status < 200 || status > 299 || strings.EqualFold(env.Status, "ERROR") {
		ae := &APIError{HTTPStatus: status, Code: env.Code, Message: env.Message}
		if jsonErr != nil || (ae.Code == "" && ae.Message == "") {
			ae.Message = strings.TrimSpace(string(body))
			if len(ae.Message) > 500 {
				ae.Message = ae.Message[:500] + "..."
			}
		}
		return nil, ae
	}
	if jsonErr != nil {
		return nil, fmt.Errorf("parsing JSON response: %w (body: %.300s)", jsonErr, string(body))
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return nil, fmt.Errorf("parsing JSON response: %w (body: %.300s)", err, string(body))
		}
	}
	return env.Warn, nil
}

// FlexString decodes any JSON scalar (string, number, bool, null) as a
// string. Porkbun returns ids, TTLs and priorities as strings in some answers
// and numbers in others.
type FlexString string

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = FlexString(v)
		return nil
	}
	*f = FlexString(s)
	return nil
}

// Int64 converts the value to an int64, 0 when empty or not a number.
func (f FlexString) Int64() int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(string(f)), 10, 64)
	return n
}

// FlexBool decodes true/false, 1/0, "yes"/"no", "on"/"off" and "1"/"0".
type FlexBool bool

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexBool) UnmarshalJSON(b []byte) error {
	var fs FlexString
	if err := fs.UnmarshalJSON(b); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(string(fs))) {
	case "1", "true", "yes", "on", "y":
		*f = true
	default:
		*f = false
	}
	return nil
}
