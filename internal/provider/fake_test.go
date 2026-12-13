package provider

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakePorkbun is an in-memory stand-in for the Porkbun API v3. It answers in
// the same shapes (and with the same quirks) as the real API: retrieve gives
// full names and string TTL/prio/ids, create gives a numeric id, URL forward
// creation returns no id, and so on.
type fakePorkbun struct {
	mu       sync.Mutex
	nextID   int
	records  map[string][]map[string]interface{} // domain -> records
	ns       map[string][]string
	forwards map[string][]map[string]interface{}
	glue     map[string]map[string][]string // domain -> host -> ips
	dnssec   map[string]map[string]map[string]string
	autoRen  map[string]int
	contacts map[string]map[string]map[string]string
	emailFwd map[string][]map[string]string
	webhooks map[int]map[string]interface{}
	lib      map[string]map[string]interface{}
	files    map[string]map[string][]byte
	hosting  map[string]map[string]interface{}
	calls    []string
	x        *fakeExtra
}

func newFake() *fakePorkbun {
	return &fakePorkbun{
		nextID: 1000, records: map[string][]map[string]interface{}{}, ns: map[string][]string{},
		forwards: map[string][]map[string]interface{}{}, glue: map[string]map[string][]string{},
		dnssec: map[string]map[string]map[string]string{}, autoRen: map[string]int{},
		contacts: map[string]map[string]map[string]string{}, emailFwd: map[string][]map[string]string{},
		webhooks: map[int]map[string]interface{}{}, lib: map[string]map[string]interface{}{},
		files: map[string]map[string][]byte{}, hosting: map[string]map[string]interface{}{},
		x: newFakeExtra(),
	}
}

func (f *fakePorkbun) id() int { f.nextID++; return f.nextID }

func (f *fakePorkbun) start(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return srv.URL
}

func ok(w http.ResponseWriter, v map[string]interface{}) {
	if v == nil {
		v = map[string]interface{}{}
	}
	v["status"] = "SUCCESS"
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, c, msg string) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ERROR", "code": c, "message": msg})
}

func str(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return fmt.Sprintf("%d", int64(x))
	default:
		return fmt.Sprint(x)
	}
}

func (f *fakePorkbun) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("X-API-Key") != "pk1_test" || r.Header.Get("X-Secret-API-Key") != "sk1_test" {
		fail(w, 403, "INVALID_API_KEYS", "Invalid API key.")
		return
	}
	body := map[string]interface{}{}
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	f.calls = append(f.calls, r.Method+" "+p)
	seg := strings.Split(p, "/")
	at := func(i int) string {
		if i < len(seg) {
			return seg[i]
		}
		return ""
	}
	group, op, dom := at(0), at(1), at(2)

	switch group + "/" + op {
	case "ping/":
		ok(w, map[string]interface{}{"yourIp": "192.0.2.1", "credentialsValid": true, "account": "tester", "scopes": []string{"read", "dns"}})

	// ---- DNS ----
	case "dns/create":
		id := f.id()
		name := str(body["name"])
		fq := dom
		if name != "" {
			fq = name + "." + dom
		}
		ttl := str(body["ttl"])
		if ttl == "" || ttl == "0" {
			ttl = "600"
		}
		f.records[dom] = append(f.records[dom], map[string]interface{}{
			"id": fmt.Sprint(id), "name": fq, "type": str(body["type"]), "content": str(body["content"]),
			"ttl": ttl, "prio": str(body["prio"]), "notes": str(body["notes"]),
		})
		ok(w, map[string]interface{}{"id": id})
	case "dns/retrieve":
		var out []map[string]interface{}
		for _, rec := range f.records[dom] {
			if at(3) == "" || rec["id"] == at(3) {
				out = append(out, rec)
			}
		}
		if out == nil {
			out = []map[string]interface{}{}
		}
		ok(w, map[string]interface{}{"records": out, "cloudflare": "disabled"})
	case "dns/edit":
		for _, rec := range f.records[dom] {
			if rec["id"] == at(3) {
				name := str(body["name"])
				fq := dom
				if name != "" {
					fq = name + "." + dom
				}
				rec["name"], rec["type"], rec["content"] = fq, str(body["type"]), str(body["content"])
				if t := str(body["ttl"]); t != "" {
					rec["ttl"] = t
				}
				rec["prio"], rec["notes"] = str(body["prio"]), str(body["notes"])
				ok(w, nil)
				return
			}
		}
		fail(w, 400, "INVALID_INPUT", "Invalid record id.")
	case "dns/delete":
		recs := f.records[dom]
		for i, rec := range recs {
			if rec["id"] == at(3) {
				f.records[dom] = append(recs[:i], recs[i+1:]...)
				ok(w, nil)
				return
			}
		}
		fail(w, 400, "INVALID_INPUT", "Invalid record id.")
	case "dns/createDnssecRecord":
		if f.dnssec[dom] == nil {
			f.dnssec[dom] = map[string]map[string]string{}
		}
		kt := str(body["keyTag"])
		f.dnssec[dom][kt] = map[string]string{"keyTag": kt, "alg": str(body["alg"]), "digestType": str(body["digestType"]), "digest": strings.ToUpper(str(body["digest"]))}
		ok(w, nil)
	case "dns/getDnssecRecords":
		if len(f.dnssec[dom]) == 0 {
			ok(w, map[string]interface{}{"records": []interface{}{}})
			return
		}
		ok(w, map[string]interface{}{"records": f.dnssec[dom]})
	case "dns/deleteDnssecRecord":
		delete(f.dnssec[dom], at(3))
		ok(w, nil)

	// ---- domain ----
	case "domain/getNs":
		ns := f.ns[dom]
		if ns == nil {
			ns = []string{"curitiba.ns.porkbun.com", "fortaleza.ns.porkbun.com"}
		}
		ok(w, map[string]interface{}{"ns": ns})
	case "domain/updateNs":
		var ns []string
		for _, n := range body["ns"].([]interface{}) {
			ns = append(ns, strings.ToLower(str(n))) // server lower-cases
		}
		f.ns[dom] = ns
		ok(w, nil)
	case "domain/get":
		ok(w, map[string]interface{}{"domain": map[string]interface{}{
			"domain": dom, "status": "ACTIVE", "tld": "com", "createDate": "2024-01-01 00:00:00",
			"expireDate": "2027-01-01 00:00:00", "securityLock": 1, "whoisPrivacy": 1, "autoRenew": f.autoRen[dom], "apiAccess": 1, "notLocal": 0,
		}})
	case "domain/listAll":
		var out []map[string]interface{}
		for _, d := range []string{"example.com", "example.net"} {
			if c := str(body["nameContains"]); c != "" && !strings.Contains(d, c) {
				continue
			}
			out = append(out, map[string]interface{}{"domain": d, "status": "ACTIVE", "tld": d[strings.LastIndex(d, ".")+1:],
				"autoRenew": "1", "securityLock": "1", "whoisPrivacy": "0", "apiAccess": "1", "notLocal": 0,
				"labels": []map[string]interface{}{{"id": "1", "title": "prod", "color": "#fff"}}})
		}
		ok(w, map[string]interface{}{"domains": out, "count": len(out)})
	case "domain/updateAutoRenew":
		f.autoRen[dom] = map[string]int{"on": 1, "off": 0}[str(body["status"])]
		ok(w, map[string]interface{}{"results": map[string]interface{}{dom: map[string]string{"status": "SUCCESS", "message": ""}}})
	case "domain/getGlue":
		var out []map[string]interface{}
		for host, ips := range f.glue[dom] {
			v4, v6 := []string{}, []string{}
			for _, ip := range ips {
				if strings.Contains(ip, ":") {
					v6 = append(v6, ip)
				} else {
					v4 = append(v4, ip)
				}
			}
			out = append(out, map[string]interface{}{"host": host, "v4": v4, "v6": v6})
		}
		if out == nil {
			out = []map[string]interface{}{}
		}
		ok(w, map[string]interface{}{"glue": out, "hosts": []interface{}{}})
	case "domain/createGlue", "domain/updateGlue":
		if f.glue[dom] == nil {
			f.glue[dom] = map[string][]string{}
		}
		var ips []string
		for _, ip := range body["ips"].([]interface{}) {
			ips = append(ips, str(ip))
		}
		f.glue[dom][at(3)+"."+dom] = ips
		ok(w, nil)
	case "domain/deleteGlue":
		delete(f.glue[dom], at(3)+"."+dom)
		ok(w, nil)
	case "domain/getUrlForwarding":
		out := f.forwards[dom]
		if out == nil {
			out = []map[string]interface{}{}
		}
		ok(w, map[string]interface{}{"forwards": out})
	case "domain/addUrlForward":
		rt := str(body["redirectType"])
		if rt == "" {
			rt = map[string]string{"temporary": "302", "permanent": "301", "masked": "masked"}[str(body["type"])]
		}
		f.forwards[dom] = append(f.forwards[dom], map[string]interface{}{
			"id": fmt.Sprint(f.id()), "subdomain": str(body["subdomain"]), "location": str(body["location"]),
			"type": str(body["type"]), "redirectType": rt, "includePath": str(body["includePath"]), "wildcard": str(body["wildcard"]),
		})
		ok(w, nil)
	case "domain/deleteUrlForward":
		fw := f.forwards[dom]
		for i, x := range fw {
			if x["id"] == at(3) {
				f.forwards[dom] = append(fw[:i], fw[i+1:]...)
			}
		}
		ok(w, nil)
	case "domain/getContacts":
		ct := f.contacts[dom]
		if ct == nil {
			base := map[string]string{"firstName": "Old", "lastName": "Owner", "address1": "1 Road", "city": "Town", "postalCode": "AB1 2CD", "country": "GB", "phone": "1234567", "phoneCountryCode": "44", "email": "old@example.org"}
			ct = map[string]map[string]string{"registrant": base, "admin": base, "tech": base, "billing": base}
			f.contacts[dom] = ct
		}
		ok(w, map[string]interface{}{"contacts": ct})
	case "domain/updateContacts":
		cts := map[string]map[string]string{}
		b, _ := json.Marshal(body["contacts"])
		_ = json.Unmarshal(b, &cts)
		for role, c := range cts {
			c["city"] = strings.ToUpper(c["city"]) // server normalises case
			cts[role] = c
		}
		f.contacts[dom] = cts
		ok(w, nil)

	// ---- email ----
	case "email/getForwards":
		out := f.emailFwd[dom]
		if out == nil {
			out = []map[string]string{}
		}
		ok(w, map[string]interface{}{"forwards": out, "domain": dom})
	case "email/addForward":
		f.emailFwd[dom] = append(f.emailFwd[dom], map[string]string{"address": str(body["address"]) + "@" + dom, "forwardTo": str(body["forwardTo"]), "created": "2026-12-13 00:00:00"})
		ok(w, nil)
	case "email/deleteForward":
		fw := f.emailFwd[dom]
		for i, x := range fw {
			if x["address"] == str(body["address"])+"@"+dom && x["forwardTo"] == str(body["forwardTo"]) {
				f.emailFwd[dom] = append(fw[:i], fw[i+1:]...)
			}
		}
		ok(w, nil)

	// ---- webhooks ----
	case "webhook/create":
		id := f.id()
		ev := body["events"]
		if ev == nil {
			ev = []interface{}{"domain.renewed", "dns.record.created"}
		}
		f.webhooks[id] = map[string]interface{}{"id": id, "url": body["url"], "events": ev, "status": "ACTIVE", "secret": "whsec_abc", "createDate": "2026-12-13 00:00:00"}
		ok(w, map[string]interface{}{"endpoint": f.webhooks[id]})
	case "webhook/get":
		var id int
		fmt.Sscan(dom, &id)
		h, found := f.webhooks[id]
		if !found {
			fail(w, 404, "WEBHOOK_NOT_FOUND", "No such endpoint.")
			return
		}
		out := map[string]interface{}{}
		for k, v := range h {
			if k != "secret" {
				out[k] = v
			}
		}
		ok(w, map[string]interface{}{"endpoint": out})
	case "webhook/list":
		var out []interface{}
		for _, h := range f.webhooks {
			out = append(out, h)
		}
		ok(w, map[string]interface{}{"endpoints": out})
	case "webhook/update":
		id := int(body["id"].(float64))
		h := f.webhooks[id]
		h["url"], h["events"] = body["url"], body["events"]
		if s := str(body["status"]); s != "" {
			h["status"] = s
		}
		out := map[string]interface{}{}
		for k, v := range h {
			if k != "secret" {
				out[k] = v
			}
		}
		ok(w, map[string]interface{}{"endpoint": out})
	case "webhook/delete":
		delete(f.webhooks, int(body["id"].(float64)))
		ok(w, nil)
	case "webhook/eventTypes":
		ok(w, map[string]interface{}{"eventTypes": []string{"domain.renewed", "dns.record.created"}})

	// ---- link in bio ----
	case "linkinbio/get":
		page, found := f.lib[dom]
		if !found {
			fail(w, 404, "LINKINBIO_NOT_FOUND", "No Link in Bio page on this domain.")
			return
		}
		ok(w, map[string]interface{}{"linkInBio": page})
	case "linkinbio/create":
		f.lib[dom] = map[string]interface{}{
			"domain": dom, "url": "https://" + dom, "status": "ACTIVE", "plan": map[string]interface{}{"name": "Free", "free": true},
			"profile":    map[string]interface{}{"title": "Placeholder", "bio": "Placeholder bio", "avatarUrl": ""},
			"links":      []interface{}{map[string]interface{}{"id": f.id(), "type": "link", "title": "Example", "url": "https://porkbun.com", "enabled": true, "position": 1}},
			"socials":    map[string]interface{}{"location": "top"},
			"appearance": map[string]interface{}{"preset": "classic", "fontFamily": "inter", "buttonStyle": "classic", "radius": 8, "pageBackgroundMode": "solid", "textAlign": "center", "pageBackgroundColor": "#FFFFFF", "pageBackgroundColor2": "", "pageColor": "#000000", "boxBackgroundColor": "#EEEEEE", "borderColor": "#000000"},
			"settings":   map[string]interface{}{"sensitiveContent": "generic", "analytics": map[string]interface{}{}},
		}
		ok(w, map[string]interface{}{"linkInBio": f.lib[dom]})
	case "linkinbio/updateProfile":
		pr := f.lib[dom]["profile"].(map[string]interface{})
		for _, k := range []string{"title", "bio"} {
			if v, has := body[k]; has {
				pr[k] = v
			}
		}
		ok(w, nil)
	case "linkinbio/updateSocials":
		s := f.lib[dom]["socials"].(map[string]interface{})
		if v, has := body["location"]; has {
			s["location"] = v
		}
		if m, has := body["socials"].(map[string]interface{}); has {
			for k, v := range m {
				if str(v) == "" {
					delete(s, k)
				} else {
					s[k] = v
				}
			}
		}
		ok(w, nil)
	case "linkinbio/updateAppearance":
		a := f.lib[dom]["appearance"].(map[string]interface{})
		for k, v := range body {
			if k != "apikey" && k != "secretapikey" {
				if s, isStr := v.(string); isStr && strings.HasPrefix(s, "#") {
					v = strings.ToUpper(s) // server upper-cases colours
				}
				a[k] = v
			}
		}
		ok(w, nil)
	case "linkinbio/updateSettings":
		s := f.lib[dom]["settings"].(map[string]interface{})
		if v, has := body["sensitiveContent"]; has {
			s["sensitiveContent"] = v
		}
		ok(w, nil)
	case "linkinbio/addLink", "linkinbio/editLink":
		page := f.lib[dom]
		links := page["links"].([]interface{})
		var link map[string]interface{}
		if op == "addLink" {
			link = map[string]interface{}{"id": f.id(), "position": len(links) + 1}
			links = append(links, link)
		} else {
			for _, l := range links {
				if str(l.(map[string]interface{})["id"]) == str(body["id"]) {
					link = l.(map[string]interface{})
				}
			}
		}
		for _, k := range []string{"type", "title", "url", "enabled", "startDate", "endDate", "animation", "protection"} {
			if v, has := body[k]; has {
				link[k] = v
			}
		}
		if link["type"] == nil || link["type"] == "" {
			link["type"] = "link"
		}
		page["links"] = links
		ok(w, map[string]interface{}{"link": link, "linkInBio": page})
	case "linkinbio/deleteLink":
		page := f.lib[dom]
		var keep []interface{}
		for _, l := range page["links"].([]interface{}) {
			if str(l.(map[string]interface{})["id"]) != str(body["id"]) {
				keep = append(keep, l)
			}
		}
		page["links"] = keep
		ok(w, nil)

	// ---- hosting ----
	case "hosting/get":
		h, found := f.hosting[dom]
		if !found {
			fail(w, 404, "HOSTING_NOT_FOUND", "No hosting on this domain.")
			return
		}
		ok(w, map[string]interface{}{"hosting": h})
	case "hosting/updateAutoRenew":
		f.hosting[dom]["autoRenew"] = body["autoRenew"]
		ok(w, nil)
	case "hosting/setPhpVersion":
		f.hosting[dom]["wordpress"].(map[string]interface{})["site"].(map[string]interface{})["phpVersion"] = body["version"]
		ok(w, nil)
	case "hosting/setSearchVisibility":
		f.hosting[dom]["wordpress"].(map[string]interface{})["site"].(map[string]interface{})["searchVisibility"] = map[string]interface{}{"visible": body["visible"]}
		ok(w, nil)
	case "hosting/deploy":
		if f.files[dom] == nil {
			f.files[dom] = map[string][]byte{}
		}
		for _, x := range body["files"].([]interface{}) {
			fx := x.(map[string]interface{})
			b, _ := base64.StdEncoding.DecodeString(str(fx["content"]))
			f.files[dom][str(fx["path"])] = b
		}
		ok(w, map[string]interface{}{"deployed": []string{}, "skipped": []interface{}{}})
	case "hosting/getFile":
		pth := str(body["path"])
		b, found := f.files[dom][pth]
		if !found {
			ok(w, map[string]interface{}{"files": []interface{}{map[string]interface{}{"path": pth, "error": "not found"}}})
			return
		}
		fx := map[string]interface{}{"path": pth, "size": len(b)}
		if strings.HasSuffix(pth, ".png") {
			fx["content"] = base64.StdEncoding.EncodeToString(b)
		} else {
			fx["text"] = string(b)
		}
		ok(w, map[string]interface{}{"files": []interface{}{fx}})
	case "hosting/deleteFile":
		delete(f.files[dom], str(body["path"]))
		ok(w, map[string]interface{}{"deleted": str(body["path"])})

	default:
		if !f.handleExtra(w, r, group, op, dom, at(3), body) {
			fail(w, 404, "NOT_FOUND", "fake has no "+p)
		}
	}
}
