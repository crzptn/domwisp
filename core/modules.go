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
	p.modules = make(map[string]*moduleFile)
	p.moduleURLs = make(map[sobek.ModuleRecord]*url.URL)
	p.vm.SetImportModuleDynamically(p.dynamicImport)
	p.vm.SetGetImportMetaProperties(func(m sobek.ModuleRecord) []sobek.MetaProperty {
		return []sobek.MetaProperty{{Key: "url", Value: p.vm.ToValue(p.moduleURLs[m].String())}}
	})
}

func (p *page) parseModule(src *url.URL, code string) (record sobek.ModuleRecord, err error) {
	// Sobek panics while collecting some destructured exports.
	defer func() {
		if recover() != nil {
			record, err = nil, errors.New("unsupported module syntax")
		}
	}()
	m, err := sobek.ParseModule(src.String(), code, p.resolveModule, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, errors.New("module parsing failed")
	}
	p.moduleURLs[m] = src
	return m, nil
}

func linkModule(record sobek.ModuleRecord) error {
	if err := record.Link(); err != nil {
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
		file.record, file.err = p.parseModule(resp.url, resp.body)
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
	if !strings.HasPrefix(name, "./") && !strings.HasPrefix(name, "../") && !strings.HasPrefix(name, "/") {
		if u, err := url.Parse(name); err != nil || !u.IsAbs() {
			return nil, errors.New("unmapped module specifier")
		}
	}
	address, err := browserURLs.ParseRef(p.moduleBase(ref).String(), name)
	if err != nil {
		return nil, errors.New("invalid module URL")
	}
	src, err := url.Parse(address.String())
	if err != nil || (src.Scheme != "http" && src.Scheme != "https") {
		return nil, errors.New("invalid module URL")
	}
	return src, nil
}

func (p *page) resolveModule(ref any, name string) (sobek.ModuleRecord, error) {
	src, err := p.moduleURL(ref, name)
	var record sobek.ModuleRecord
	if err == nil {
		record, err = p.loadModule(src, "")
	}
	if err != nil {
		p.warn(err.Error())
	}
	return record, err
}

func (p *page) dynamicImport(ref any, name sobek.Value, capability any) {
	src, err := p.moduleURL(ref, name.String())
	if err != nil {
		p.vm.FinishLoadingImportModule(ref, name, capability, nil, p.vm.NewTypeError(err.Error()))
		return
	}
	key := src.String()
	file := p.modules[key]
	finish := func() {
		if file.err != nil {
			p.vm.FinishLoadingImportModule(ref, name, capability, nil, p.vm.NewTypeError(file.err.Error()))
		} else {
			p.vm.FinishLoadingImportModule(ref, name, capability, file.record, nil)
		}
	}
	if file != nil {
		if file.ready == nil {
			finish()
		} else {
			file.waiters = append(file.waiters, finish)
		}
		return
	}

	file = &moduleFile{ready: make(chan networkResult, 1), waiters: []func(){finish}}
	p.modules[key] = file
	r := &request{target: src, method: "GET", script: true, moduleReady: file.ready}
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
	if p.startAsync(r, done) == 0 {
		done(nil, ErrOrigin)
	}
}
