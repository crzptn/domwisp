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
	var ex *sobek.Exception
	if errors.As(err, &ex) {
		label = p.describeJS(label, ex.Value())
		for _, frame := range ex.Stack() {
			if pos := frame.Position(); pos.Line > 0 {
				return fmt.Errorf("%s at line %d, column %d", label, pos.Line, pos.Column)
			}
		}
	}
	return errors.New(label)
}
