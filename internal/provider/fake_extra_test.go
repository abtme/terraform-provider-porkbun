package provider

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// fakeExtra holds the fake API's state for the endpoints added after the
// first set: Cloudflare, staging, backups, shares, ANS and purchases.
type fakeExtra struct {
	cf        map[string][]map[string]interface{}
	cfZone    map[string]map[string]string
	staging   map[string]map[string]interface{}
	backups   map[string][]map[string]interface{}
	emailPw   map[string]string
	shares    map[int]map[string]interface{}
	agents    map[string]map[string]interface{}
	advances  map[string]int
	topup     map[string]interface{}
	mailboxes map[string][]map[string]interface{}
	pending   map[string]int // domain -> waiting (paid/trial) mailboxes
	transfers map[string]map[string]interface{}
	bought    []string // "endpoint domain" of every real (not dry-run) purchase
	idemKeys  []string
}

func newFakeExtra() *fakeExtra {
	return &fakeExtra{
		cf: map[string][]map[string]interface{}{}, cfZone: map[string]map[string]string{},
		staging: map[string]map[string]interface{}{}, backups: map[string][]map[string]interface{}{},
		emailPw: map[string]string{}, shares: map[int]map[string]interface{}{}, agents: map[string]map[string]interface{}{},
		advances: map[string]int{}, topup: map[string]interface{}{"enabled": false, "threshold": 1000, "amount": 2000, "effectiveAmount": 2000, "paymentMethodOnFile": true},
		mailboxes: map[string][]map[string]interface{}{}, pending: map[string]int{}, transfers: map[string]map[string]interface{}{},
	}
}

func cfName(name, dom string) string {
	n := strings.ToLower(strings.TrimSuffix(name, "."))
	switch {
	case n == "" || n == "@" || n == dom:
		return dom
	case strings.HasSuffix(n, "."+dom):
		return n
	}
	return n + "." + dom
}

var fakePrices = map[string]int{
	"domain/create": 1099, "domain/renew": 1099, "domain/transfer": 999, "email/createMailbox": 3600, "closeout/buy": 2500,
}

func (f *fakePorkbun) handleExtra(w http.ResponseWriter, r *http.Request, group, op, dom, arg string, body map[string]interface{}) bool {
	x := f.x
	ep := group + "/" + op

	// Purchases share one shape: exact cost, dry run, idempotency key.
	if price, paid := fakePrices[ep]; paid || ep == "hosting/create" {
		cost := int(0)
		if v, ok := body["cost"].(float64); ok {
			cost = int(v)
		}
		if ep == "hosting/create" {
			price = 300
			if v, ok := body["acknowledgedCost"].(float64); ok {
				cost = int(v)
			}
			if str(body["sku"]) != "PIXIESECURESTATICM2" {
				fail(w, 400, "INVALID_SKU", "Unknown SKU.")
				return true
			}
		}
		if ep == "domain/create" || ep == "email/createMailbox" || ep == "hosting/create" {
			if str(body["agreeToTerms"]) != "yes" {
				fail(w, 400, "TERMS_NOT_AGREED", "agreeToTerms must be yes.")
				return true
			}
		}
		if body["dryRun"] == true {
			ok(w, map[string]interface{}{"dryRun": true, "wouldSucceed": cost == price, "cost": price, "sufficientFunds": true,
				"message": map[bool]string{true: "would succeed", false: fmt.Sprintf("cost must be %d", price)}[cost == price]})
			return true
		}
		if cost != price {
			fail(w, 400, "COST_MISMATCH", fmt.Sprintf("Cost must be %d.", price))
			return true
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			fail(w, 400, "IDEMPOTENCY_KEY_EXPECTED", "test fake wants an Idempotency-Key on purchases")
			return true
		}
		x.idemKeys = append(x.idemKeys, key)
		x.bought = append(x.bought, ep+" "+dom)
		order := f.id()
		switch ep {
		case "domain/transfer":
			st := "PENDING"
			if body["holdForDnsSetup"] == true {
				st = "PENDINGDNS"
			}
			x.transfers[dom] = map[string]interface{}{"domain": dom, "status": st, "orderId": order, "authCode": body["authCode"]}
			ok(w, map[string]interface{}{"domain": dom, "orderId": order, "transferId": f.id()})
		case "hosting/create":
			f.hosting[dom] = map[string]interface{}{"domain": dom, "product": "Secure Static Hosting", "status": "ACTIVE", "plan": "Monthly",
				"isTrial": true, "autoRenew": true, "expireDate": "2027-01-01"}
			ok(w, map[string]interface{}{"domain": dom, "orderId": order})
		case "email/createMailbox":
			pw := str(body["password"])
			if pw == "" {
				pw = "Gen-Pass-123!"
			}
			addr := strings.ToLower(str(body["address"]))
			if !strings.Contains(addr, "@") {
				addr += "@" + dom
			}
			x.mailboxes[dom] = append(x.mailboxes[dom], map[string]interface{}{"id": f.id(), "address": addr, "status": "ACTIVE", "trial": false, "expires": "2027-12-13", "autoRenews": true})
			ok(w, map[string]interface{}{"domain": dom, "orderId": order, "password": pw, "charged": 3600})
		default:
			ok(w, map[string]interface{}{"domain": dom, "orderId": order, "expirationDate": "2027-12-13"})
		}
		return true
	}

	switch ep {
	// ---- cloudflare ----
	case "cloudflare/getRecords":
		recs := x.cf[dom]
		if recs == nil {
			recs = []map[string]interface{}{}
		}
		ok(w, map[string]interface{}{"records": recs})
	case "cloudflare/createRecord":
		id := fmt.Sprintf("cf%d", f.id())
		rec := map[string]interface{}{"id": id}
		x.cfPut(rec, body, dom)
		x.cf[dom] = append(x.cf[dom], rec)
		ok(w, map[string]interface{}{"record": rec})
	case "cloudflare/editRecord":
		for _, rec := range x.cf[dom] {
			if rec["id"] == arg {
				x.cfPut(rec, body, dom)
				ok(w, nil)
				return true
			}
		}
		fail(w, 404, "RECORD_NOT_FOUND", "No such record.")
	case "cloudflare/deleteRecord":
		var keep []map[string]interface{}
		for _, rec := range x.cf[dom] {
			if rec["id"] != arg {
				keep = append(keep, rec)
			}
		}
		x.cf[dom] = keep
		ok(w, nil)
	case "cloudflare/setProxy":
		want := map[string]bool{}
		if l, isList := body["records"].([]interface{}); isList {
			for _, n := range l {
				want[cfName(str(n), dom)] = true
			}
		}
		for _, rec := range x.cf[dom] {
			t := rec["type"]
			if (t == "A" || t == "AAAA" || t == "CNAME") && (len(want) == 0 || want[str(rec["name"])]) {
				rec["proxied"] = body["enabled"]
			}
		}
		ok(w, nil)
	case "cloudflare/getZoneSettings":
		out := map[string]interface{}{}
		z := x.cfZone[dom]
		for _, k := range []string{"ssl", "always_use_https", "automatic_https_rewrites", "min_tls_version", "development_mode", "cache_level"} {
			v := map[string]string{"ssl": "full", "min_tls_version": "1.0", "cache_level": "aggressive"}[k]
			if v == "" {
				v = "off"
			}
			if z[k] != "" {
				v = z[k]
			}
			out[k] = map[string]interface{}{"value": v}
		}
		ok(w, map[string]interface{}{"settings": out})
	case "cloudflare/setZoneSettings":
		if x.cfZone[dom] == nil {
			x.cfZone[dom] = map[string]string{}
		}
		for k, v := range body {
			if k != "apikey" && k != "secretapikey" {
				x.cfZone[dom][k] = str(v)
			}
		}
		ok(w, nil)

	// ---- webhook secret, link order, email password ----
	case "webhook/rotateSecret":
		id := int(body["id"].(float64))
		h := f.webhooks[id]
		h["secret"] = fmt.Sprintf("whsec_rot%d", f.id())
		ok(w, map[string]interface{}{"endpoint": h})
	case "linkinbio/reorderLinks":
		page := f.lib[dom]
		byID := map[string]interface{}{}
		for _, l := range page["links"].([]interface{}) {
			byID[str(l.(map[string]interface{})["id"])] = l
		}
		var out []interface{}
		for i, id := range body["ids"].([]interface{}) {
			l := byID[str(id)].(map[string]interface{})
			l["position"] = i + 1
			out = append(out, l)
		}
		page["links"] = out
		ok(w, nil)
	case "email/setPassword":
		x.emailPw[str(body["emailAddress"])] = str(body["password"])
		ok(w, nil)
	case "email/getMailboxes":
		mb := x.mailboxes[dom]
		if mb == nil {
			mb = []map[string]interface{}{}
		}
		ok(w, map[string]interface{}{"mailboxes": mb})
	case "email/setupMailbox":
		if x.pending[dom] == 0 {
			fail(w, 400, "NO_PENDING_MAILBOX", "No mailbox waiting to be set up.")
			return true
		}
		x.pending[dom]--
		addr := strings.ToLower(str(body["address"])) + "@" + dom
		x.mailboxes[dom] = append(x.mailboxes[dom], map[string]interface{}{"id": f.id(), "address": addr, "status": "ACTIVE", "trial": true, "expires": "2027-01-01", "autoRenews": false})
		ok(w, map[string]interface{}{"domain": dom, "password": "Trial-Pass-9!"})

	// ---- staging ----
	case "hosting/createStaging":
		x.staging[dom] = map[string]interface{}{
			"url": "https://" + strings.ReplaceAll(dom, ".", "-") + ".stagebun.com", "status": "ACTIVE", "environment": "staging",
			"passwordProtection": map[string]interface{}{"enabled": true, "password": "gen-stage-pw"},
			"outbound":           map[string]interface{}{"blockEmail": true, "blockApiRequests": false},
		}
		ok(w, map[string]interface{}{"staging": x.staging[dom]})
	case "hosting/getStaging":
		s, found := x.staging[dom]
		if !found {
			ok(w, nil)
			return true
		}
		ok(w, map[string]interface{}{"staging": s})
	case "hosting/setStagingGate":
		pp := x.staging[dom]["passwordProtection"].(map[string]interface{})
		if v, set := body["enabled"]; set {
			pp["enabled"] = v
		}
		if v, set := body["password"]; set {
			pp["password"] = v
		}
		ok(w, nil)
	case "hosting/setStagingGuard":
		ob := x.staging[dom]["outbound"].(map[string]interface{})
		for _, k := range []string{"blockEmail", "blockApiRequests"} {
			if v, set := body[k]; set {
				ob[k] = v
			}
		}
		ok(w, nil)
	case "hosting/setStagingEnvironment":
		x.staging[dom]["environment"] = body["type"]
		ok(w, nil)
	case "hosting/deleteStaging":
		delete(x.staging, dom)
		ok(w, nil)

	// ---- backups and directories ----
	case "hosting/createBackup":
		var keep []map[string]interface{}
		for _, b := range x.backups[dom] {
			if b["onDemand"] != true {
				keep = append(keep, b)
			}
		}
		for _, t := range []string{"files", "database"} {
			keep = append(keep, map[string]interface{}{"id": fmt.Sprintf("bk%d", f.id()), "type": t, "onDemand": true, "createdAt": "2026-12-13 10:00:00", "bytes": 1234})
		}
		x.backups[dom] = keep
		ok(w, nil)
	case "hosting/backups":
		b := x.backups[dom]
		if b == nil {
			b = []map[string]interface{}{}
		}
		ok(w, map[string]interface{}{"backups": b})
	case "hosting/deleteBackup":
		var keep []map[string]interface{}
		for _, b := range x.backups[dom] {
			if b["id"] != body["id"] {
				keep = append(keep, b)
			}
		}
		x.backups[dom] = keep
		ok(w, nil)
	case "hosting/makeDir":
		if f.files[dom] == nil {
			f.files[dom] = map[string][]byte{}
		}
		f.files[dom][strings.Trim(str(body["path"]), "/")] = nil
		ok(w, nil)
	case "hosting/files":
		dir := strings.Trim(str(body["path"]), "/")
		seen := map[string]bool{}
		for p := range f.files[dom] {
			rest := p
			if dir != "" {
				if !strings.HasPrefix(p, dir+"/") {
					continue
				}
				rest = strings.TrimPrefix(p, dir+"/")
			}
			seen[strings.SplitN(rest, "/", 2)[0]] = true
		}
		names := []string{}
		for n := range seen {
			names = append(names, n)
		}
		sort.Strings(names)
		ok(w, map[string]interface{}{"files": names})
	case "hosting/delete":
		if str(body["confirm"]) != dom {
			fail(w, 400, "CONFIRMATION_REQUIRED", "Send confirm.")
			return true
		}
		delete(f.hosting, dom)
		ok(w, nil)
	case "hosting/plans":
		ok(w, map[string]interface{}{"plans": []map[string]interface{}{
			{"product": "Secure Static Hosting", "plan": "Monthly", "sku": "PIXIESECURESTATICM2", "interval": "month", "price": 300, "priceFormatted": "$3.00", "trialDays": 15},
		}})

	// ---- shares ----
	case "apikey/share":
		id := f.id()
		x.shares[id] = map[string]interface{}{"id": id, "domain": body["domain"], "sharedWith": body["sharedWith"], "status": "PENDING", "expires": "2026-12-20"}
		ok(w, map[string]interface{}{"shareId": id, "approveUrl": fmt.Sprintf("https://porkbun.com/account/share/approve/%d", id)})
	case "apikey/shares":
		var out []interface{}
		for _, s := range x.shares {
			out = append(out, s)
		}
		ok(w, map[string]interface{}{"shares": out})
	case "apikey/revokeShare":
		x.shares[int(body["id"].(float64))]["status"] = "REVOKED"
		ok(w, nil)

	// ---- ANS ----
	case "ans/register":
		id := fmt.Sprintf("agent-%d", f.id())
		x.agents[id] = map[string]interface{}{"agentId": id, "ansName": "ans://v1.0.0.agent.example.com", "host": "agent.example.com", "status": "PENDING_VALIDATION", "certExpires": ""}
		ok(w, map[string]interface{}{"agentId": id, "agentStatus": "PENDING_VALIDATION", "ansName": "ans://v1.0.0.agent.example.com"})
	case "ans/advance":
		x.advances[dom]++
		if x.advances[dom] == 1 {
			fail(w, 400, "ANS_DNS_PENDING", "DNS records not visible yet.")
			return true
		}
		x.agents[dom]["status"] = "ACTIVE"
		x.agents[dom]["certExpires"] = "2027-12-13"
		ok(w, map[string]interface{}{"agentStatus": "ACTIVE"})
	case "ans/get":
		a, found := x.agents[dom]
		if !found {
			fail(w, 404, "AGENT_NOT_FOUND", "No such agent.")
			return true
		}
		ok(w, map[string]interface{}{"agent": a})
	case "ans/enableDnssec":
		x.agents[dom]["dnssec"] = true
		ok(w, nil)
	case "ans/revoke":
		if str(body["confirm"]) != "revoke" {
			fail(w, 400, "CONFIRMATION_REQUIRED", "confirm must be revoke")
			return true
		}
		x.agents[dom]["status"] = "REVOKED"
		ok(w, nil)

	// ---- transfers ----
	case "domain/getTransfer":
		t, found := x.transfers[dom]
		if !found {
			fail(w, 404, "TRANSFER_NOT_FOUND", "No transfer.")
			return true
		}
		ok(w, map[string]interface{}{"transfer": t})
	case "domain/updateTransferAuthCode":
		x.transfers[dom]["authCode"] = body["authCode"]
		ok(w, nil)
	case "domain/prepareTransfer":
		ok(w, map[string]interface{}{"zoneReady": true})
	case "domain/startTransfer":
		x.transfers[dom]["status"] = "PENDING"
		ok(w, nil)
	case "domain/cancelTransfer":
		x.transfers[dom]["status"] = "CANCELLED"
		ok(w, map[string]interface{}{"cancelled": true})

	// ---- account ----
	case "account/autoTopup":
		if r.Method == http.MethodPost {
			x.topup["enabled"] = body["enabled"]
			for _, k := range []string{"threshold", "amount"} {
				if v, set := body[k]; set {
					x.topup[k] = v
				}
			}
			x.topup["effectiveAmount"] = x.topup["amount"]
		}
		ok(w, x.topup)
	case "domain/getRegistrationRequirements":
		ok(w, map[string]interface{}{"tld": dom, "apiRegisterable": true, "registrationDurationYears": 1, "maxRegistrationYears": 10,
			"whoisPrivacySupported": true, "requiresValidatedAddress": false, "registrantOnly": false})
	default:
		return false
	}
	return true
}

func (x *fakeExtra) cfPut(rec, body map[string]interface{}, dom string) {
	rec["type"] = strings.ToUpper(str(body["type"]))
	rec["name"] = cfName(str(body["name"]), dom)
	rec["content"] = str(body["content"])
	rec["ttl"] = body["ttl"]
	if rec["ttl"] == nil {
		rec["ttl"] = 1
	}
	rec["priority"] = body["priority"]
	rec["proxied"] = body["proxied"] == true
	rec["comment"] = str(body["comment"])
	if d, isObj := body["data"].(map[string]interface{}); isObj {
		rec["data"] = d
	} else {
		delete(rec, "data")
	}
}
