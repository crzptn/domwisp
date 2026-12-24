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
	action, method := attr(form, "action"), attr(form, "method")
	if button != nil {
		if has(button, "formaction") {
			action = attr(button, "formaction")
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
	if enc := attr(form, "enctype"); enc != "" && !strings.EqualFold(enc, "application/x-www-form-urlencoded") {
		return errors.New("unsupported form encoding")
	}
	values := url.Values{}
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
				return errors.New("file inputs unsupported")
			case "password":
				if method == "GET" {
					return errors.New("refusing password in GET form")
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
			var first *html.Node
			selected := false
			for option := range n.Descendants() {
				if option.Data != "option" || disabled(option) {
					continue
				}
				if first == nil {
					first = option
				}
				if has(option, "selected") {
					values.Add(name, optionValue(option))
					selected = true
				}
			}
			if !selected && first != nil && !has(n, "multiple") {
				values.Add(name, optionValue(first))
			}
			continue
		default:
			continue
		}
		values.Add(name, value)
	}
	if method == "POST" {
		p.next = &request{target: u, method: method, body: values.Encode(), contentType: "application/x-www-form-urlencoded"}
	} else {
		u.RawQuery = values.Encode()
		p.next = get(u)
	}
	return nil
}

func optionValue(n *html.Node) string {
	if has(n, "value") {
		return attr(n, "value")
	}
	return textContent(n)
}
