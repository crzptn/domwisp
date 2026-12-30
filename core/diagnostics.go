package core

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"

	"github.com/grafana/sobek"
)

const maxWarnings = 32

type diagnostics struct {
	names      map[*sobek.Object]string
	descriptor sobek.Callable
	unhandled  map[*sobek.Promise]bool
	rejections []rejection
}

type rejection struct {
	promise *sobek.Promise
	handled bool
}

func (d *diagnostics) track(promise *sobek.Promise, op sobek.PromiseRejectionOperation) {
	handled := op == sobek.PromiseRejectionHandle
	if handled && d.unhandled[promise] {
		delete(d.unhandled, promise)
		return
	}
	if !handled {
		d.unhandled[promise] = true
	}
	d.rejections = append(d.rejections, rejection{promise, handled})
}

// notifyRejections runs after Sobek drains promise jobs. A catch registered
// during the same checkpoint suppresses the unhandled event.
func (p *page) notifyRejections() error {
	d := &p.diagnostics
	batch := d.rejections
	d.rejections = nil
	for _, item := range batch {
		promise := item.promise
		op := "unhandledrejection"
		if item.handled {
			op = "rejectionhandled"
		} else if !d.unhandled[promise] {
			continue
		}
		delete(d.unhandled, promise)
		reason := promise.Result()
		if obj, ok := reason.(*sobek.Object); ok && obj.ExportType() == reflect.TypeFor[*sobek.Exception]() {
			reason = obj.Export().(*sobek.Exception).Value()
		}
		v, err := p.dispatch(sobek.Undefined(), p.vm.ToValue(op), p.vm.ToValue(promise), reason)
		if err != nil {
			return p.scriptError("rejection handler failed", err)
		}
		if !item.handled && v.ToBoolean() {
			p.warn(p.describeJS("unhandled promise rejection", reason))
		}
	}
	return nil
}

func (p *page) reportException(label string, err error) {
	var ex *sobek.Exception
	if p.dispatch != nil && errors.As(err, &ex) {
		var name string
		var line, column int
		for _, frame := range ex.Stack() {
			if pos := frame.Position(); pos.Line > 0 && frame.SrcName() != "platform.js" {
				name, line, column = frame.SrcName(), pos.Line, pos.Column
				break
			}
		}
		v, dispatchErr := p.dispatch(sobek.Undefined(), p.vm.ToValue("exception"), ex.Value(),
			p.vm.ToValue(name), p.vm.ToValue(line), p.vm.ToValue(column))
		if dispatchErr == nil && !v.ToBoolean() {
			return
		}
	}
	p.warn(p.scriptError(label, err).Error())
}

func newDiagnostics(vm *sobek.Runtime) diagnostics {
	d := diagnostics{names: make(map[*sobek.Object]string)}
	for _, name := range []string{"Error", "TypeError", "ReferenceError", "RangeError", "SyntaxError", "URIError", "EvalError", "AggregateError"} {
		if ctor, ok := vm.Get(name).(*sobek.Object); ok {
			d.names[ctor.Get("prototype").ToObject(vm)] = name
		}
	}
	d.descriptor, _ = sobek.AssertFunction(vm.Get("Object").ToObject(vm).Get("getOwnPropertyDescriptor"))
	return d
}

var (
	missingMember = regexp.MustCompile(`^Object has no member '([a-zA-Z_$][a-zA-Z0-9_$]{0,63})'$`)
	missingGlobal = regexp.MustCompile(`^([a-zA-Z_$][a-zA-Z0-9_$]{0,63}) is not defined$`)
	missingOwner  = regexp.MustCompile(`^Cannot read property '([a-zA-Z_$][a-zA-Z0-9_$]{0,63})' of (undefined or null|undefined|null)$`)
)

// describeJS never stringifies a thrown value or invokes its message getter.
func (p *page) describeJS(label string, value sobek.Value) string {
	obj, ok := value.(*sobek.Object)
	if !ok {
		return label
	}
	// Sobek wraps module evaluation failures as Go exceptions.
	if obj.ExportType() == reflect.TypeFor[*sobek.Exception]() {
		return p.scriptError(label, obj.Export().(*sobek.Exception)).Error()
	}
	var kind string
	// A revoked Proxy can throw even when checking its class.
	p.vm.Try(func() {
		if obj.ClassName() == "Error" {
			kind = p.diagnostics.names[obj.Prototype()]
		}
	})
	if kind == "" {
		return label
	}
	if kind == "TypeError" || kind == "ReferenceError" {
		kind += p.missingAPI(obj)
	}
	return label + " (" + kind + ")"
}

func (p *page) missingAPI(obj *sobek.Object) string {
	desc, _ := p.diagnostics.descriptor(sobek.Undefined(), obj, p.vm.ToValue("message"))
	d, ok := desc.(*sobek.Object)
	if !ok || !slices.Contains(d.GetOwnPropertyNames(), "value") {
		return ""
	}
	message, ok := d.Get("value").(sobek.String)
	if !ok || message.Length() >= 128 {
		return ""
	}
	msg := message.String()
	if m := missingMember.FindStringSubmatch(msg); m != nil {
		return ", missing method " + m[1]
	}
	if m := missingGlobal.FindStringSubmatch(msg); m != nil {
		return ", " + m[1] + " is not defined"
	}
	if m := missingOwner.FindStringSubmatch(msg); m != nil {
		return ", cannot read " + m[1] + " from " + m[2]
	}
	return ""
}

func (p *page) scriptError(label string, err error) error {
	var syntax *sobek.CompilerSyntaxError
	if errors.As(err, &syntax) {
		if syntax.File != nil {
			pos := syntax.File.Position(syntax.Offset)
			return fmt.Errorf("%s (SyntaxError) at line %d, column %d", label, pos.Line, pos.Column)
		}
		return errors.New(label + " (SyntaxError)")
	}
	var ex *sobek.Exception
	if errors.As(err, &ex) {
		label = p.describeJS(label, ex.Value())
		for _, frame := range ex.Stack() {
			if pos := frame.Position(); pos.Line > 0 && frame.SrcName() != "platform.js" {
				return fmt.Errorf("%s at line %d, column %d", label, pos.Line, pos.Column)
			}
		}
	}
	return errors.New(label)
}
