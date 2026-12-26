package core

import (
	"errors"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

func (p *page) submit(form, button *html.Node) error {
	if form == nil || form.Data != "form" {
		return errors.New("missing form")
	}
	action, method, enc := attr(form, "action"), attr(form, "method"), attr(form, "enctype")
	if button != nil {
		if has(button, "formaction") {
			action = attr(button, "formaction")
		}
		if has(button, "formenctype") {
			enc = attr(button, "formenctype")
		}
		if has(button, "formmethod") {
			method = attr(button, "formmethod")
		}
	}
	u, err := p.url.Parse(action)
	if err != nil {
		return errors.New("invalid form URL")
	}
	method = strings.ToUpper(method)
	if method == "" {
		method = "GET"
	}
	if method != "GET" && method != "POST" {
		return errors.New("unsupported form method")
	}
	fields, err := p.formFields(form, button, method)
	if err != nil {
		return err
	}
	if method == "POST" && strings.EqualFold(enc, "multipart/form-data") {
		body, contentType, err := multipartBody(fields, p.s.uploads.maxSize)
		if err != nil {
			return err
		}
		p.next = &request{target: u, method: method, body: body, contentType: contentType, multipart: true}
		return nil
	}
	if method == "POST" && enc != "" && !strings.EqualFold(enc, "application/x-www-form-urlencoded") {
		return errors.New("unsupported form encoding")
	}
	values := url.Values{}
	for _, field := range fields {
		if field.File {
			values.Add(field.Name, field.Filename)
		} else {
			values.Add(field.Name, field.Value)
		}
	}
	if method == "POST" {
		p.next = &request{target: u, method: method, body: values.Encode(), contentType: "application/x-www-form-urlencoded"}
	} else {
		u.RawQuery = values.Encode()
		p.next = get(u)
	}
	return nil
}

type formField struct {
	Name, Value    string
	File           bool
	Input          int
	Filename, Type string
	Data           []byte
}

// formFields keeps duplicate names in document order for multipart forms and FormData.
func (p *page) formFields(form, button *html.Node, method string) ([]formField, error) {
	var fields []formField
	for n := range form.Descendants() {
		name := attr(n, "name")
		if n.Type != html.ElementNode || name == "" || disabled(n) {
			continue
		}
		value := attr(n, "value")
		switch n.Data {
		case "button", "input":
			switch inputType(n) {
			case "submit":
				if n != button {
					continue
				}
			case "button", "reset", "image":
				continue
			case "file":
				if method == "" {
					// FormData reuses the input's JavaScript File objects.
					fields = append(fields, formField{Name: name, File: true, Input: p.id(n)})
				} else if len(p.files[n]) == 0 {
					fields = append(fields, formField{Name: name, File: true, Type: "application/octet-stream"})
				} else {
					for _, f := range p.files[n] {
						f.Name = name
						fields = append(fields, f)
					}
				}
				continue
			case "password":
				if method == "GET" {
					return nil, errors.New("refusing password in GET form")
				}
			case "checkbox", "radio":
				if !has(n, "checked") {
					continue
				}
				if !has(n, "value") {
					value = "on"
				}
			}
		case "textarea":
			value = textContent(n)
		case "select":
			for _, option := range options(n) {
				if option.Selected && !option.Disabled {
					fields = append(fields, formField{Name: name, Value: option.Value})
				}
			}
			continue
		default:
			continue
		}
		fields = append(fields, formField{Name: name, Value: value})
	}
	return fields, nil
}

func optionValue(n *html.Node) string {
	if has(n, "value") {
		return attr(n, "value")
	}
	return strings.Join(strings.Fields(textContent(n)), " ")
}

func options(n *html.Node) []Option {
	var out []Option
	first, selected := -1, -1
	for node := range n.Descendants() {
		if node.Type != html.ElementNode || node.Data != "option" {
			continue
		}
		label := attr(node, "label")
		if label == "" {
			label = visibleText(node, 200)
		}
		o := Option{Label: label, Value: optionValue(node), Disabled: disabled(node), Selected: has(node, "selected")}
		if first < 0 && !o.Disabled {
			first = len(out)
		}
		if o.Selected {
			if selected >= 0 && !has(n, "multiple") {
				out[selected].Selected = false
			}
			selected = len(out)
		}
		out = append(out, o)
	}
	if selected < 0 && first >= 0 && !has(n, "multiple") {
		out[first].Selected = true
	}
	return out
}

func selectOption(n *html.Node, value string) error {
	if n.Data != "select" {
		return ErrTarget
	}
	var choice *html.Node
	for node := range n.Descendants() {
		if node.Type == html.ElementNode && node.Data == "option" && !disabled(node) && optionValue(node) == value {
			choice = node
			break
		}
	}
	if choice == nil {
		return ErrTarget
	}
	for node := range n.Descendants() {
		if node.Data == "option" {
			remove(node, "selected")
		}
	}
	set(choice, "selected", "")
	return nil
}
