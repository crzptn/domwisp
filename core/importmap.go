package core

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// importMap belongs to one document. The empty scope holds its global imports.
type importMap map[string]map[string]string

func moduleAddress(base, name string) string {
	if !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "./") && !strings.HasPrefix(name, "../") {
		if u, err := url.Parse(name); err != nil || !u.IsAbs() {
			return ""
		}
	}
	u, err := browserURLs.ParseRef(base, name)
	if err != nil {
		return ""
	}
	return u.String()
}

func (p *page) registerImportMap(node *html.Node) {
	p.startedScripts[node] = true
	if has(node, "src") {
		p.warn("import maps must be inline")
		return
	}
	var data map[string]any
	if json.Unmarshal([]byte(textContent(node)), &data) != nil || data == nil {
		p.warn("invalid import map")
		return
	}
	base := p.scriptBase().String()
	m := make(importMap)
	if raw, ok := data["imports"]; ok {
		if !m.add("", base, raw) {
			p.warn("invalid import map imports")
			return
		}
	}
	if raw, ok := data["scopes"]; ok {
		scopes, ok := raw.(map[string]any)
		if !ok {
			p.warn("invalid import map scopes")
			return
		}
		for prefix, entries := range scopes {
			scope, err := browserURLs.ParseRef(base, prefix)
			if err == nil && !m.add(scope.String(), base, entries) {
				p.warn("invalid import map scope")
				return
			}
		}
	}
	for scope, entries := range m {
		if p.imports[scope] == nil {
			p.imports[scope] = entries
			continue
		}
		for key, target := range entries {
			if _, exists := p.imports[scope][key]; !exists {
				p.imports[scope][key] = target
			}
		}
	}
}

func (m importMap) add(scope, base string, raw any) bool {
	entries, ok := raw.(map[string]any)
	if !ok {
		return false
	}
	table := make(map[string]string)
	for name, value := range entries {
		if name == "" {
			continue
		}
		if address := moduleAddress(base, name); address != "" {
			name = address
		}
		target, _ := value.(string)
		address := moduleAddress(base, target)
		if strings.HasSuffix(name, "/") && !strings.HasSuffix(address, "/") {
			address = ""
		}
		// A null or invalid target blocks resolution, including less specific matches.
		table[name] = address
	}
	m[scope] = table
	return true
}

func (m importMap) resolve(base, name string) (string, error) {
	address := moduleAddress(base, name)
	key := name
	if address != "" {
		key = address
	}
	var bestScope, bestKey, target string
	for scope, entries := range m {
		if scope != "" && scope != base && !(strings.HasSuffix(scope, "/") && strings.HasPrefix(base, scope)) {
			continue
		}
		if len(scope) < len(bestScope) {
			continue
		}
		for candidate, dest := range entries {
			if candidate != key && !(strings.HasSuffix(candidate, "/") && strings.HasPrefix(key, candidate)) {
				continue
			}
			if len(scope) > len(bestScope) || len(candidate) > len(bestKey) {
				bestScope, bestKey, target = scope, candidate, dest
			}
		}
	}
	if bestKey == "" {
		if address == "" {
			return "", errors.New("unmapped module specifier")
		}
		return address, nil
	}
	if target == "" {
		return "", errors.New("module blocked by import map")
	}
	if key == bestKey {
		return target, nil
	}
	u, err := browserURLs.ParseRef(target, key[len(bestKey):])
	if err != nil || !strings.HasPrefix(u.String(), target) {
		return "", errors.New("module path escapes import map prefix")
	}
	return u.String(), nil
}
