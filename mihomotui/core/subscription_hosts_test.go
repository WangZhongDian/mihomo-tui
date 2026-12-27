package core

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSubscriptionCacheAppliesObfsServerAlias(t *testing.T) {
	useTestConfigDir(t)
	for _, target := range []string{"edge.example.org", "new.example.org"} {
		// 导入和刷新都应使用本次订阅自己的映射。
		content := "hosts:\n  entry.example.org: " + target + `
  unrelated.example.org: [192.0.2.1, 192.0.2.2]
proxies:
  - {name: one, type: ss, plugin: obfs, server: entry.example.org, password: "001", plugin-opts: {host: entry.example.org}}
  - {name: two, type: trojan, server: entry.example.org}
  - {name: three, type: ss, plugin: obfs, server: other.example.org}
`
		path, _, err := writeSubscriptionCache("sub", []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// 混淆域名、密码类型、其他节点和 hosts 本身都应保持原样。
		want := strings.Replace(content, "server: entry.example.org", "server: "+target, 1)
		var doc, expected map[string]any
		if err := yaml.Unmarshal([]byte(want), &expected); err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(doc, expected) {
			t.Errorf("unexpected provider for %s:\n%s", target, data)
		}
	}
}

func TestSubscriptionCacheResolvesObfsChains(t *testing.T) {
	const input = `hosts:
  a.example.org: b.example.org
  b.example.org: c.example.org
  c.example.org: edge.example.org
  loop.example.org: loop.example.org
proxies:
  - {type: " SS ", plugin: "ObFs ", server: a.example.org, plugin-opts: {host: a.example.org}}
  - {type: ss, plugin: obfs, server: b.example.org}
  - {type: ss, plugin: obfs, server: loop.example.org}
  - {type: " SS ", plugin: "ObFs ", server: loop.example.org}
  - {type: ss, plugin: v2ray-plugin, server: a.example.org}
  - {type: " SS ", plugin: "ObFs ", server: other.example.org}
proxy-providers:
  nested:
    payload: [{type: ss, plugin: obfs, server: a.example.org}]
`
	want := strings.Replace(input, `type: " SS ", plugin: "ObFs ", server: a.example.org`,
		`type: "ss", plugin: "obfs", server: edge.example.org`, 1)
	want = strings.Replace(want, "server: b.example.org", "server: edge.example.org", 1)
	if got := string(applyObfsServerAliases([]byte(input))); got != want {
		t.Errorf("unexpected cache:\nwant:\n%s\ngot:\n%s", want, got)
	}
}

func TestSubscriptionCacheLeavesUnsupportedHostsIntact(t *testing.T) {
	useTestConfigDir(t)
	const hosts = "hosts: {a.example.org: b.example.org}\n"
	const nodes = "proxies: [{type: ss, plugin: obfs, server: a.example.org}]\n"
	for _, content := range []string{
		"ss://example",
		nodes,
		"hosts: [broken\n" + nodes,
		hosts + "proxy-providers: {nested: {type: file, path: other.yaml}}\n",
		hosts + "proxies: [{type: ss, server: a.example.org}]\n",
		hosts + "proxies: [{type: ss, plugin: [obfs], server: a.example.org}]\n",
		hosts + "proxies: [{type: ss, plugin: obfs, server: &shared a.example.org, password: *shared}]\n",
		hosts + "proxies: [{type: &kind ' SS ', plugin: obfs, server: a.example.org, password: *kind}]\n",
		hosts + "proxies: [&node {type: ss, plugin: obfs, server: a.example.org}, {<<: *node, type: trojan}]\n",
		hosts + nodes + "---\nother: document\n",
		"hosts: {a.example.org: a.example.org}\n" + nodes,
		"hosts: {a.example.org: b.example.org, b.example.org: a.example.org}\n" + nodes,
		"hosts: {a.example.org: b.example.org, b.example.org: c.example.org, c.example.org: b.example.org}\n" + nodes,
		"hosts: {a.example.org: b.example.org, b.example.org: A.example.org}\n" + nodes,
		"hosts: {a.example.org: b.example.org, b.example.org: 192.0.2.1}\n" + nodes,
		"hosts: {a.example.org: b.example.org, b.example.org: bad..example.org}\n" + nodes,
		"hosts: {a.example.org: b.example.org, b.example.org: [c.example.org]}\n" + nodes,
		"hosts: {a.example.org: 192.0.2.1}\n" + nodes,
		"hosts: {'*.example.org': b.example.org}\n" + nodes,
		"hosts: {a.example.org: [b.example.org]}\n" + nodes,
	} {
		path, _, err := writeSubscriptionCache("sub", []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != content {
			t.Errorf("expected unmodified cache for %q, err=%v", content, err)
		}
	}
}

func TestSubscriptionCacheImportAndRefreshHandlers(t *testing.T) {
	useTestConfigDir(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `hosts:
  entry.example.org: relay.example.org
  relay.example.org: edge%d.example.org
proxies:
  - {name: demo, type: ss, plugin: obfs, server: entry.example.org}
`, requests.Add(1))
	}))
	defer server.Close()

	d := &Daemon{}
	const path = "/api/v1/subscriptions"
	body := fmt.Sprintf(`{"name":"demo","url":%q}`, server.URL)
	check := func(w *httptest.ResponseRecorder, want string) SubscriptionMeta {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		subs := GlobalConfig().Subscriptions
		if len(subs) != 1 {
			t.Fatalf("subscriptions=%d, want 1", len(subs))
		}
		data, err := os.ReadFile(subs[0].CacheFile)
		if err != nil {
			t.Fatal(err)
		}
		var provider struct {
			Proxies []struct{ Server string }
		}
		if err := yaml.Unmarshal(data, &provider); err != nil {
			t.Fatal(err)
		}
		if len(provider.Proxies) != 1 || provider.Proxies[0].Server != want {
			t.Fatalf("expected server %s in cache:\n%s", want, data)
		}
		return subs[0]
	}

	w := httptest.NewRecorder()
	d.handleSubscriptions(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	sub := check(w, "edge1.example.org")

	w = httptest.NewRecorder()
	d.handleSubscriptionDetail(w, httptest.NewRequest(http.MethodPut, path+"/"+sub.ID, nil))
	updated := check(w, "edge2.example.org")
	if updated.ID != sub.ID || updated.CacheFile != sub.CacheFile || updated.ContentSHA256 == sub.ContentSHA256 {
		t.Error("refresh should update the digest without replacing the subscription")
	}
}
