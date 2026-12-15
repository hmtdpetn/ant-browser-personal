package backend

import (
	"ant-chrome/backend/internal/browser"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManualSetsAndOptIn(t *testing.T) {
	a := backupFixture(t)
	for i, id := range []string{"west", "east", "outside"} {
		p := BrowserProxy{ProxyId: id, ProxyName: id, ProxyConfig: fmt.Sprintf("http://127.0.0.1:%d", 8050+i)}
		if err := a.browserMgr.ProxyDAO.Upsert(p); err != nil {
			t.Fatal(err)
		}
		if err := a.browserMgr.ProxyDAO.UpdateSpeedResult(id, true, int64(40-i*10), "2026-12-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.BrowserProfileSwitchProxy("a", "outside", "", false); err != nil {
		t.Fatal(err)
	}
	s, err := a.PersonalSaveProxySet(ProxySet{Name: "美国节点", Members: []string{"west", "east"}})
	if err != nil {
		t.Fatal(err)
	}
	launch := func(want string) {
		t.Helper()
		got, _, _, e := a.resolveGatewayProxySelection(browserStartInput{ProfileID: "a"}, a.browserMgr.Profiles["a"])
		if got != want || e != nil {
			t.Fatal("route", want, got, e)
		}
	}
	launch("outside")
	policy := ProxyPolicy{ProfileID: "a", SetID: s.ID, Mode: "latency"}
	if err = a.PersonalSaveProxyPolicy(policy); err != nil {
		t.Fatal(err)
	}
	launch("east")
	if err = a.PersonalDeleteProxySet(s.ID); err == nil {
		t.Fatal("deleted used set")
	}
	policy.Mode = "roundRobin"
	if err = a.PersonalSaveProxyPolicy(policy); err != nil {
		t.Fatal(err)
	}
	launch("west")
	launch("east")
	launch("west")
	policy.Mode = "preferred"
	policy.PreferredID = "east"
	policy.Failover = true
	if err = a.PersonalSaveProxyPolicy(policy); err != nil {
		t.Fatal(err)
	}
	launch("east")
	if err = a.browserMgr.ProxyDAO.UpdateSpeedResult("east", false, -1, "now"); err != nil {
		t.Fatal(err)
	}
	launch("east")
	options, err := a.PersonalProxyChoices()
	if err != nil {
		t.Fatal(err)
	}
	alternatives := findFailoverMembers(options, policy, "east")
	if len(alternatives) != 1 || alternatives[0] != "west" {
		t.Fatal(alternatives)
	}
	options.Missing = []string{"west"}
	if len(findFailoverMembers(options, policy, "east")) > 0 {
		t.Fatal("missing candidate used")
	}
	s.Members = []string{"west"}
	if _, err = a.PersonalSaveProxySet(s); err == nil {
		t.Fatal("preferred member removed")
	}
	if a.browserMgr.Profiles["a"].ProxyId != "outside" {
		t.Fatal("fixed binding modified")
	}
	if _, err = a.BrowserProfileSwitchProxy("a", "west", "", false); err != nil {
		t.Fatal(err)
	}
	launch("west")
	c, err := a.PersonalProxyChoices()
	if err != nil || len(c.Policies) != 0 {
		t.Fatal(c, err)
	}
	if err = a.PersonalDeleteProxySet(s.ID); err != nil {
		t.Fatal(err)
	}
	if len(a.BrowserProxyList()) < 3 {
		t.Fatal("deleting group deleted nodes")
	}
}
func TestFailoverCounter(t *testing.T) {
	var s failoverState
	now := time.Now()
	if !s.due("one", now) || s.failedThreeTimes(false) || s.failedThreeTimes(false) || s.failedThreeTimes(true) || s.failedThreeTimes(false) || s.failedThreeTimes(false) || !s.failedThreeTimes(false) {
		t.Fatal("three consecutive failures required")
	}
	s.cooldown = now.Add(10 * time.Minute)
	if s.due("one", now) || !s.due("two", now) || s.failures != 0 {
		t.Fatal("cooldown invalid")
	}
	if n, err := pickSetNode("roundRobin", "", "", []string{"d"}, []BrowserProxy{{ProxyId: "d", ProxyConfig: "direct://"}}, nil); n.ProxyId != "" || err == nil {
		t.Fatal("direct fallback")
	}
}
func TestSubscriptionOnlyMissingCanBeCleaned(t *testing.T) {
	a := backupFixture(t)
	body := "proxies:\n- {name: One, type: vmess, server: example.invalid, port: 443, uuid: sample-value, alterId: 1}\n"
	response := body
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(response)) }))
	defer source.Close()
	dao := a.browserMgr.ProxyDAO.(*browser.SQLiteProxyDAO)
	for i, name := range []string{"One", "Missing", "Saved", "Trash"} {
		p := BrowserProxy{ProxyId: "id-" + name, ProxyName: name, ProxyConfig: fmt.Sprintf("http://127.0.0.1:%d", 8080+i), SourceID: "test", SourceURL: source.URL}
		if err := dao.Upsert(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.PersonalSaveProxySet(ProxySet{Name: "收藏", Members: []string{"id-Saved"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BrowserProfileSwitchProxy("b", "id-Trash", "", false); err != nil {
		t.Fatal(err)
	}
	if err := a.browserMgr.Delete("b"); err != nil {
		t.Fatal(err)
	}
	_, err := a.PersonalRefreshSource("test", nil, false, 60)
	if err != nil {
		t.Fatal(err)
	}
	if err = dao.UpdateSpeedResult("id-One", false, -1, "now"); err != nil {
		t.Fatal(err)
	}
	preview, err := a.PersonalMissingNodes()
	if err != nil || len(preview) != 3 {
		t.Fatal(preview, err)
	}
	if all, err := dao.List(); err != nil || len(all) != 4 {
		t.Fatal("nodes automatically deleted", err)
	}
	var clean MissingNode
	for _, n := range preview {
		if n.Name == "One" {
			t.Fatal("timed out node marked")
		}
		if n.Protected == "" {
			if n.Name != "Missing" {
				t.Fatal(n)
			}
			clean = n
		}
	}
	if _, err = a.PersonalCleanMissing(preview); err == nil {
		t.Fatal("deleted protected rows")
	}
	response = "proxies: []"
	if _, err = a.PersonalRefreshSource("test", nil, false, 60); err == nil {
		t.Fatal("empty source accepted")
	}
	if list, err := a.PersonalMissingNodes(); err != nil || len(list) != 3 {
		t.Fatal(err)
	}
	response = body + "- {name: Missing, type: vmess, server: example.invalid, port: 444, uuid: sample-value, alterId: 1}\n"
	if _, err = a.PersonalRefreshSource("test", nil, false, 60); err != nil {
		t.Fatal(err)
	}
	if _, err = a.PersonalCleanMissing([]MissingNode{clean}); err == nil {
		t.Fatal("cleaned returned node")
	}
	response = body
	if _, err = a.PersonalRefreshSource("test", nil, false, 60); err != nil {
		t.Fatal(err)
	}
	list, _ := a.PersonalMissingNodes()
	for _, n := range list {
		if n.ID == clean.ID {
			clean = n
		}
	}
	if count, err := a.PersonalCleanMissing([]MissingNode{clean}); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if list, _ := dao.List(); len(list) != 3 {
		t.Fatal("unexpected removals")
	}
}
