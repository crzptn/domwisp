package core

import (
	"strings"

	whatwg "github.com/nationallibraryofnorway/whatwg-url/url"
)

var browserURLs = whatwg.NewParser(whatwg.WithReportValidationErrors(false))

func parseURL(raw, base string) any {
	var u *whatwg.Url
	var err error
	if base == "" {
		u, err = browserURLs.Parse(raw)
	} else {
		u, err = browserURLs.ParseRef(base, raw)
	}
	if err != nil {
		return nil
	}
	return map[string]any{
		"href":     u.String,
		"protocol": u.Protocol, "setprotocol": u.SetProtocol,
		"username": u.Username, "setusername": u.SetUsername,
		"password": u.Password, "setpassword": u.SetPassword,
		"host": u.Host, "sethost": u.SetHost,
		"hostname": u.Hostname, "sethostname": u.SetHostname,
		"port": u.Port, "setport": u.SetPort,
		"pathname": u.Pathname, "setpathname": u.SetPathname,
		"search": u.Search, "setsearch": u.SetSearch,
		"hash": u.Hash, "sethash": u.SetHash,
	}
}

func decodeForm(value string) string {
	return whatwg.PercentDecode(strings.ReplaceAll(value, "+", " "))
}

func encodeForm(value string) string {
	return strings.ReplaceAll(whatwg.PercentEncode(value, whatwg.FormPercentEncodeSet), "%20", "+")
}
