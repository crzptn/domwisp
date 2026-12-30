package core

import (
	"crypto/sha256"
	"net/url"
	"slices"
	"strings"

	"github.com/grafana/sobek"
	"github.com/grafana/sobek/parser"
)

// Cache only immutable programs. A module record holds its page's resolver
// and evaluation state, so only its transformed source can be reused.
type scriptCache struct {
	entries []compiledScript
	bytes   int
}

type scriptKey struct {
	origin, url string
	digest      [sha256.Size]byte
	module      bool
}

type compiledScript struct {
	key         scriptKey
	program     *sobek.Program
	transformed string
	size        int
}

const (
	cacheBytes   = 8 << 20
	cacheEntries = 64
)

func (p *page) cacheKey(resp *response, module bool) scriptKey {
	if len(resp.body) > cacheBytes/2 {
		return scriptKey{}
	}
	for _, value := range resp.headers.Values("Cache-Control") {
		for directive := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(directive), "no-store") {
				return scriptKey{}
			}
		}
	}
	return scriptKey{origin: p.url.Scheme + "://" + p.url.Host, url: resp.url.String(), digest: sha256.Sum256([]byte(resp.body)), module: module}
}

func (c *scriptCache) lookup(key scriptKey) (compiledScript, bool) {
	if key.url != "" {
		for i, e := range c.entries {
			if e.key == key {
				copy(c.entries[i:], c.entries[i+1:])
				c.entries[len(c.entries)-1] = e
				return e, true
			}
		}
	}
	return compiledScript{}, false
}

func (c *scriptCache) store(e compiledScript) {
	if e.key.url == "" || e.size > cacheBytes {
		return
	}
	for i, old := range c.entries {
		if old.key.url == e.key.url && old.key.origin == e.key.origin && old.key.module == e.key.module {
			c.bytes -= old.size
			c.entries = slices.Delete(c.entries, i, i+1)
			break
		}
	}
	for len(c.entries) >= cacheEntries || c.bytes+e.size > cacheBytes {
		c.bytes -= c.entries[0].size
		c.entries = slices.Delete(c.entries, 0, 1)
	}
	c.entries = append(c.entries, e)
	c.bytes += e.size
}

func (p *page) runClassic(src *url.URL, code string, key scriptKey) error {
	if entry, ok := p.s.cache.lookup(key); ok {
		_, err := p.vm.RunProgram(entry.program)
		return err
	}
	source := lowerScript(code)
	ast, err := sobek.Parse(src.String(), source, parser.WithDisableSourceMaps)
	if err != nil {
		return err
	}
	program, err := sobek.CompileAST(ast, false)
	if err != nil {
		return err
	}
	p.s.cache.store(compiledScript{key: key, program: program, size: len(source)})
	_, err = p.vm.RunProgram(program)
	return err
}
