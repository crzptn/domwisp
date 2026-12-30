package core

import (
	"errors"
	"net/url"
	"strings"

	"github.com/grafana/sobek"
	"github.com/grafana/sobek/parser"
)

type moduleFile struct {
	record  sobek.ModuleRecord
	source  string
	err     error
	ready   chan networkResult
	waiters []func()
}

func (p *page) initModules() {
	p.imports = make(importMap)
	p.modules = make(map[string]*moduleFile)
	p.moduleURLs = make(map[sobek.ModuleRecord]*url.URL)
	p.importsStarted = make(map[sobek.ModuleRecord]bool)
	p.vm.SetImportModuleDynamically(p.dynamicImport)
	p.vm.SetGetImportMetaProperties(func(m sobek.ModuleRecord) []sobek.MetaProperty {
		return []sobek.MetaProperty{{Key: "url", Value: p.vm.ToValue(p.moduleURLs[m].String())}}
	})
}

func (p *page) parseModule(src *url.URL, code string, key scriptKey) (record sobek.ModuleRecord, err error) {
	// Sobek panics while collecting some destructured exports.
	defer func() {
		if recover() != nil {
			record, err = nil, errors.New("unsupported module syntax")
		}
	}()
	source := code
	if entry, ok := p.s.cache.lookup(key); ok {
		source = entry.transformed
	} else {
		source = lowerScript(code)
		if source != code {
			p.s.cache.store(compiledScript{key: key, transformed: source, size: len(source)})
		}
	}
	m, err := sobek.ParseModule(src.String(), source, p.resolveModule, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, errors.New("module parsing failed")
	}
	p.moduleURLs[m] = src
	return m, nil
}

type moduleResolutionError struct{ error }

func linkModule(record sobek.ModuleRecord) error {
	if err := record.Link(); err != nil {
		if resolution, ok := err.(moduleResolutionError); ok {
			return resolution.error
		}
		// Compiler errors can include source code or URLs with credentials.
		var syntax *sobek.CompilerSyntaxError
		if errors.As(err, &syntax) {
			switch {
			case strings.Contains(syntax.Message, "Async generators"):
				return errors.New("module uses unsupported async generators")
			case strings.Contains(syntax.Message, "does not provide an export"):
				return errors.New("module import has no matching export")
			default:
				return errors.New("module compilation failed")
			}
		}
		return errors.New("module linking failed")
	}
	return nil
}

func (p *page) storeModule(file *moduleFile, resp *response, err error) {
	if err != nil {
		file.err = err
	} else {
		file.source = resp.body
		file.record, file.err = p.parseModule(resp.url, resp.body, p.cacheKey(resp, true))
	}
	file.ready = nil
}

// The request URL identifies the module, but imports use its final response URL.
func (p *page) loadModule(src *url.URL, integrity string) (sobek.ModuleRecord, error) {
	key := src.String()
	file := p.modules[key]
	if file == nil {
		file = &moduleFile{}
		p.modules[key] = file
		resp, err := p.fetchScript(src, true)
		p.storeModule(file, resp, err)
	} else if file.ready != nil {
		// Static linking can encounter an import() already in flight.
		// Wait for its bytes without entering JavaScript recursively.
		select {
		case result := <-file.ready:
			resp, err := p.checkScript(src, true, result.response, result.err)
			p.storeModule(file, resp, err)
		case <-p.turn.ctx.Done():
			return nil, p.turn.ctx.Err()
		}
	}
	if file.err != nil {
		return nil, file.err
	}
	if !scriptIntegrity(file.source, integrity) {
		return nil, errors.New("script integrity mismatch")
	}
	return file.record, nil
}

func (p *page) moduleBase(ref any) *url.URL {
	if m, ok := ref.(sobek.ModuleRecord); ok {
		return p.moduleURLs[m]
	}
	// Classic scripts have no module record. The script URL stays on the
	// executing frame even when import() runs from an event handler later.
	for _, frame := range p.vm.CaptureCallStack(3, nil) {
		if u, err := url.Parse(frame.SrcName()); err == nil && u.IsAbs() {
			return u
		}
	}
	return p.scriptBase()
}

func (p *page) moduleURL(ref any, name string) (*url.URL, error) {
	address, err := p.imports.resolve(p.moduleBase(ref).String(), name)
	if err != nil {
		return nil, err
	}
	src, err := url.Parse(address)
	if err != nil || (src.Scheme != "http" && src.Scheme != "https") {
		return nil, errors.New("invalid module URL")
	}
	return src, nil
}

func (p *page) resolveModule(ref any, name string) (sobek.ModuleRecord, error) {
	// Start sibling downloads together. Sobek still links and evaluates in import order.
	if m, ok := ref.(sobek.CyclicModuleRecord); ok && !p.importsStarted[m] {
		p.importsStarted[m] = true
		for _, dep := range m.RequestedModules() {
			if p.turn.scripts.requests >= p.s.scripts.maxRequests {
				break
			}
			src, err := p.moduleURL(m, dep)
			if err != nil {
				break
			}
			if p.modules[src.String()] == nil {
				p.startModule(src)
			}
		}
	}
	src, err := p.moduleURL(ref, name)
	var record sobek.ModuleRecord
	if err == nil {
		record, err = p.loadModule(src, "")
	}
	if err != nil {
		p.warn(err.Error())
		return nil, moduleResolutionError{err}
	}
	return record, nil
}

func (p *page) dynamicImport(ref any, name sobek.Value, capability any) {
	src, err := p.moduleURL(ref, name.String())
	if err != nil {
		p.vm.FinishLoadingImportModule(ref, name, capability, nil, p.vm.NewTypeError(err.Error()))
		return
	}
	file := p.modules[src.String()]
	if file == nil {
		file = p.startModule(src)
	}
	finish := func() {
		if file.err != nil {
			p.vm.FinishLoadingImportModule(ref, name, capability, nil, p.vm.NewTypeError(file.err.Error()))
		} else {
			p.vm.FinishLoadingImportModule(ref, name, capability, file.record, nil)
		}
	}
	if file.ready == nil {
		finish()
	} else {
		file.waiters = append(file.waiters, finish)
	}
}

func (p *page) startModule(src *url.URL) *moduleFile {
	file := &moduleFile{ready: make(chan networkResult, 1)}
	p.modules[src.String()] = file
	r := &request{target: src, method: "GET", script: &p.turn.scripts, scriptReady: file.ready}
	done := func(resp *response, err error) error {
		if file.ready != nil {
			resp, err = p.checkScript(src, true, resp, err)
			p.storeModule(file, resp, err)
		}
		for _, notify := range file.waiters {
			notify()
		}
		file.waiters = nil
		return nil
	}
	if _, err := p.queueRequest(r, pendingRequest{callback: done, moduleURL: src.String()}); err != nil {
		done(nil, err)
	}
	return file
}
