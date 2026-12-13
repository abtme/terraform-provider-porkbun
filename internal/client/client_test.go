package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFlexString(t *testing.T) {
	var v struct {
		A FlexString `json:"a"`
		B FlexString `json:"b"`
		C FlexString `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":"600","b":10,"c":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A.Int64() != 600 || v.B.Int64() != 10 || v.C != "" || v.C.Int64() != 0 {
		t.Fatalf("got %+v", v)
	}
}

func TestFlexBool(t *testing.T) {
	for in, want := range map[string]bool{`1`: true, `0`: false, `"yes"`: true, `"no"`: false, `true`: true, `"on"`: true, `null`: false} {
		var b FlexBool
		if err := json.Unmarshal([]byte(in), &b); err != nil {
			t.Fatal(err)
		}
		if bool(b) != want {
			t.Errorf("%s: got %v", in, b)
		}
	}
}

func TestSubdomain(t *testing.T) {
	cases := map[[2]string]string{
		{"example.com", "example.com"}:      "",
		{"www.example.com", "example.com"}:  "www",
		{"a.b.Example.com", "example.com"}:  "a.b",
		{"*.example.com", "example.com"}:    "*",
		{"www.example.com.", "example.com"}: "www",
	}
	for in, want := range cases {
		if got := Subdomain(in[0], in[1]); got != want {
			t.Errorf("Subdomain(%q,%q)=%q want %q", in[0], in[1], got, want)
		}
	}
}

func TestErrorAndAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "pk1_x" || r.Header.Get("X-Secret-API-Key") != "sk1_y" {
			t.Errorf("missing auth headers")
		}
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["apikey"] != "pk1_x" || body["secretapikey"] != "sk1_y" {
			t.Errorf("missing body credentials: %v", body)
		}
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"status":"ERROR","code":"INVALID_DOMAIN","message":"Invalid domain."}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "pk1_x", "sk1_y")
	_, err := c.GetNameservers("nope.com")
	if err == nil || !strings.Contains(err.Error(), "INVALID_DOMAIN") || !strings.Contains(err.Error(), "Invalid domain.") {
		t.Fatalf("got %v", err)
	}
}

func TestStatusErrorOn200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ERROR","message":"Domain is not opted in to API access."}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "a", "b").GetNameservers("x.com")
	if err == nil || !strings.Contains(err.Error(), "opted in") {
		t.Fatalf("got %v", err)
	}
}

func TestRetryOn429(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"status":"ERROR","code":"RATE_LIMIT_EXCEEDED"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"SUCCESS","ns":["a.ns.com","b.ns.com"]}`))
	}))
	defer srv.Close()
	ns, err := New(srv.URL, "a", "b").GetNameservers("x.com")
	if err != nil || len(ns) != 2 || n != 3 {
		t.Fatalf("ns=%v err=%v calls=%d", ns, err, n)
	}
}

func TestDNSSECRecordsShapes(t *testing.T) {
	for _, body := range []string{
		`{"status":"SUCCESS","records":{"2371":{"keyTag":"2371","alg":"13","digestType":"2","digest":"AB"}}}`,
		`{"status":"SUCCESS","records":[{"keyTag":"2371","alg":"13","digestType":"2","digest":"AB"}]}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		recs, err := New(srv.URL, "a", "b").ListDNSSECRecords("x.com")
		srv.Close()
		if err != nil || recs["2371"].Digest != "AB" {
			t.Fatalf("%s: %v %v", body, recs, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"SUCCESS","records":[]}`))
	}))
	defer srv.Close()
	recs, err := New(srv.URL, "a", "b").ListDNSSECRecords("x.com")
	if err != nil || len(recs) != 0 {
		t.Fatalf("%v %v", recs, err)
	}
}
