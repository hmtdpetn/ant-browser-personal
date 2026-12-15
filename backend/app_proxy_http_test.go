package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"ant-chrome/backend/internal/browser"
	"ant-chrome/backend/internal/config"
	"ant-chrome/backend/internal/database"
	"ant-chrome/backend/internal/launchcode"
)

func testProxyServer(t *testing.T) (*App, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	db, err := database.NewDB(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = db.Migrate(); err != nil {
		t.Fatal(err)
	}
	app := NewApp(dir)
	app.config = config.DefaultConfig()
	app.db = db
	mgr := browser.NewManager(app.config, dir)
	mgr.ProxyDAO = browser.NewSQLiteProxyDAO(db.GetConn())
	mgr.ProxyGroupDAO = browser.NewSQLiteProxyGroupDAO(db.GetConn())
	mgr.ProfileDAO = browser.NewSQLiteProfileDAO(db.GetConn())
	app.browserMgr = mgr
	s := launchcode.NewLaunchServer(nil, app, mgr, 0)
	s.SetAPIAuthConfig(launchcode.APIAuthConfig{Enabled: true, APIKey: "test-key"})
	s.SetProxyAPI(app.proxyAPIHandler())
	return app, launchcode.NewTestHandler(s)
}

func callCatalog(t *testing.T, h http.Handler, method, path, body string, want int) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:19876/api/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ant-Api-Key", "test-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s got %d, wanted %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	for _, secret := range []string{"\"proxyConfig\":", "\"sourceUrl\":", "private-value", "password@"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("private data in response: %s", secret)
		}
	}
	var reply map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

func TestProxyCatalogAPI(t *testing.T) {
	a, h := testProxyServer(t)
	for _, tc := range []struct {
		key, origin string
		status      int
	}{{"", "", 401}, {"test-key", "https://example.invalid", 403}} {
		r := httptest.NewRequest("GET", "http://127.0.0.1/api/proxies", nil)
		r.Header.Set("X-Ant-Api-Key", tc.key)
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("wrong access status %d", w.Code)
		}
	}
	callCatalog(t, h, "POST", "proxies", "{}", 400)
	callCatalog(t, h, "POST", "proxies", "{\"proxyName\":\"N\",\"proxyConfig\":\"direct://\"}", 400)
	ret := callCatalog(t, h, "POST", "proxies", "{\"proxyName\":\"N\",\"proxyConfig\":\"http://user:password@127.0.0.1:8080\"}", 201)
	id := ret["item"].(map[string]any)["proxyId"].(string)
	callCatalog(t, h, "GET", "proxies", "", 200)
	callCatalog(t, h, "GET", "proxies/"+id, "", 200)
	callCatalog(t, h, "PUT", "proxies/"+id, "{\"proxyName\":\"after\"}", 200)
	callCatalog(t, h, "PUT", "proxies/"+id, "{\"groupId\":\"missing\"}", 404)
	callCatalog(t, h, "POST", "proxies/speed-test", "{\"proxyIds\":[\"missing\"]}", 400)
	db := a.db.GetConn()
	if _, err := db.Exec("INSERT INTO browser_profiles(profile_id,profile_name,proxy_id,created_at,updated_at) VALUES('p','P',?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)", id); err != nil {
		t.Fatal(err)
	}
	callCatalog(t, h, "DELETE", "proxies/"+id, "", 409)
	if _, err := db.Exec("UPDATE browser_profiles SET proxy_id='' WHERE profile_id='p'"); err != nil {
		t.Fatal(err)
	}
	callCatalog(t, h, "DELETE", "proxies/"+id, "", 200)
	callCatalog(t, h, "GET", "proxies/"+id, "", 404)
}

func TestSubscriptionSafeMergeAndCatalogRollback(t *testing.T) {
	a, h := testProxyServer(t)
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxies:\n- {name: One, type: vmess, server: example.invalid, port: 443, uuid: private-value, alterId: 1}\n- {name: New, type: ss, server: example.invalid, port: 8080}\n"))
	}))
	defer sub.Close()
	dao := a.browserMgr.ProxyDAO.(*browser.SQLiteProxyDAO)
	p := browser.Proxy{ProxyId: "first", ProxyName: "prefix-One", ProxyConfig: "http://127.0.0.1:8080", SourceID: "saved", SourceNamePrefix: "prefix", SourceURL: sub.URL + "/private-value", PreferredKernel: "mihomo"}
	if err := dao.Upsert(p); err != nil {
		t.Fatal(err)
	}
	p.ProxyId = "second"
	p.ProxyName = "prefix-Two"
	if err := dao.Upsert(p); err != nil {
		t.Fatal(err)
	}
	callCatalog(t, h, "POST", "proxy-subscriptions/saved/refresh", "{\"url\":\"ignored\"}", 400)
	ret := callCatalog(t, h, "POST", "proxy-subscriptions/saved/refresh", "{}", 200)
	if ret["updated"] != float64(1) || ret["retained"] != float64(1) || ret["notImported"] != float64(1) {
		t.Fatal(ret)
	}
	rows, err := dao.List()
	if err != nil || len(rows) != 2 {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ProxyId == "first" && (r.PreferredKernel != "mihomo" || !strings.Contains(r.ProxyConfig, "alterId: 1")) {
			t.Fatal("binding not preserved")
		}
		if r.ProxyId == "second" && r.ProxyConfig != p.ProxyConfig {
			t.Fatal("unmatched proxy overwritten")
		}
	}
	staged := append([]browser.Proxy(nil), rows...)
	staged[0].ProxyName = "bad-update"
	staged[1].GroupId = "missing"
	if dao.ApplyCatalog(rows, staged, true) == nil {
		t.Fatal("invalid edit succeeded")
	}
	again, err := dao.List()
	if err != nil || len(again) != 2 || again[0] != rows[0] {
		t.Fatal("partial update")
	}
	if err = dao.Upsert(browser.Proxy{ProxyId: "third", ProxyName: "three", ProxyConfig: "http://localhost:9090"}); err != nil {
		t.Fatal(err)
	}
	if dao.ApplyCatalog(rows, rows, true) == nil {
		t.Fatal("concurrent write lost")
	}
}

func TestProxyAPISpeedRetryAndPersistence(t *testing.T) {
	a, h := testProxyServer(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	a.config.ProxyCheck.Targets = []config.ProxyCheckTarget{{ID: "local", Type: "speed", URL: "http://probe.invalid/generate_204", TimeoutMs: 1000, ExpectedStatus: []int{204}}}
	if err := a.browserMgr.ProxyDAO.Upsert(browser.Proxy{ProxyId: "local", ProxyName: "local", ProxyConfig: server.URL}); err != nil {
		t.Fatal(err)
	}
	ret := callCatalog(t, h, "POST", "proxies/speed-test", "{\"proxyIds\":[\"local\"]}", 200)
	if ret["passed"] != float64(1) || calls.Load() < 2 {
		t.Fatalf("probe failed %+v", ret)
	}
	rows, err := a.browserMgr.ProxyDAO.List()
	if err != nil || !rows[0].LastTestOk || rows[0].LastTestedAt == "" {
		t.Fatal("missing measurement", err)
	}
}
