package core

import (
	"bytes"
	"strings"

	"gopkg.in/yaml.v3"
)

// file provider 不会应用订阅顶层的 hosts。仅在本订阅内替换 SS + obfs
// 节点的单层域名别名，避免影响全局 DNS 或改写其他协议的 TLS 主机名。
func applyObfsServerAliases(content []byte) []byte {
	if !bytes.Contains(content, []byte("hosts")) {
		return content
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) == 0 {
		return content
	}
	root := yamlFields(doc.Content[0])
	hosts := yamlFields(root["hosts"])
	proxies := root["proxies"]
	if len(hosts) == 0 || proxies == nil || proxies.Kind != yaml.SequenceNode {
		return content
	}

	changed := false
	for _, proxy := range proxies.Content {
		fields := yamlFields(proxy)
		if fields["type"] == nil || fields["type"].Value != "ss" ||
			fields["plugin"] == nil || fields["plugin"].Value != "obfs" {
			continue
		}
		server := fields["server"]
		if !isAliasDomain(server) || server.Anchor != "" {
			continue
		}
		target := hosts[server.Value]
		if !isAliasDomain(target) || hosts[target.Value] != nil || strings.EqualFold(server.Value, target.Value) {
			continue
		}
		server.Value = target.Value
		changed = true
	}
	if !changed {
		return content
	}
	data, err := yaml.Marshal(&doc)
	if err != nil {
		return content
	}
	return data
}

func isAliasDomain(node *yaml.Node) bool {
	return node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!str" &&
		strings.Contains(node.Value, ".") && isValidHostname(node.Value)
}

func yamlFields(node *yaml.Node) map[string]*yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	fields := make(map[string]*yaml.Node, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		fields[node.Content[i].Value] = node.Content[i+1]
	}
	return fields
}
