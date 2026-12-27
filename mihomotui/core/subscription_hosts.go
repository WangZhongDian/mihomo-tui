package core

import (
	"bytes"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// file provider 不会应用订阅顶层的 hosts。仅解析本订阅顶层 proxies 中
// SS + obfs 节点的精确域名别名，不展开 proxy-providers，也不修改全局 DNS。
func applyObfsServerAliases(content []byte) []byte {
	if !bytes.Contains(content, []byte("hosts")) {
		return content
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) == 0 {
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
		kind, plugin := fields["type"], fields["plugin"]
		if proxy.Anchor != "" || !matchesObfsField(kind, "ss") || !matchesObfsField(plugin, "obfs") {
			continue
		}
		server := fields["server"]
		if !isAliasDomain(server) || server.Anchor != "" {
			continue
		}
		target := resolveObfsAlias(hosts, server.Value)
		if target == server.Value {
			continue
		}
		// 内核精确匹配这两个字段，仅在别名解析成功时一并规范化。
		kind.Value, plugin.Value, server.Value = "ss", "obfs", target
		changed = true
	}
	// 只写回单文档订阅，避免重编码时丢弃后续文档。
	if !changed || decoder.Decode(&yaml.Node{}) != io.EOF {
		return content
	}
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if encoder.Encode(&doc) != nil || encoder.Close() != nil {
		return content
	}
	return buf.Bytes()
}

func matchesObfsField(node *yaml.Node, want string) bool {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return false
	}
	// 已规范的值无需改写；否则不能影响引用此锚点的其他字段。
	return node.Value == want || (node.Anchor == "" && strings.ToLower(strings.TrimSpace(node.Value)) == want)
}

// 任一跳无效或出现循环时保留原入口，不使用中间域名。
func resolveObfsAlias(hosts map[string]*yaml.Node, server string) string {
	seen := map[string]bool{strings.ToLower(server): true}
	current := server
	for {
		target, ok := hosts[current]
		if !ok {
			return current
		}
		if !isAliasDomain(target) {
			return server
		}
		key := strings.ToLower(target.Value)
		if seen[key] {
			return server
		}
		seen[key] = true
		current = target.Value
	}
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
