package core

import (
	"os"
	"reflect"
	"strings"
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

func TestSubscriptionCacheLeavesUnsupportedHostsIntact(t *testing.T) {
	useTestConfigDir(t)
	const nodes = "proxies: [{type: ss, plugin: obfs, server: a.example.org}]\n"
	for _, content := range []string{
		"ss://example",
		nodes,
		"hosts: [broken\n" + nodes,
		"hosts: {a.example.org: b.example.org}\nproxies: [{type: ss, plugin: obfs, server: &shared a.example.org, password: *shared}]\n",
		"hosts: {a.example.org: b.example.org, b.example.org: c.example.org}\n" + nodes,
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
