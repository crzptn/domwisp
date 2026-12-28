package core

import (
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // Keep named time zones available in minimal containers.
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/collate"
	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// parseLocale distinguishes unsupported subtags from malformed language tags.
func parseLocale(name string) any {
	if strings.Contains(name, "_") || len(name) > 255 {
		return nil
	}
	tag, err := language.Parse(name)
	if _, unknown := err.(language.ValueError); unknown {
		return ""
	}
	if err != nil {
		return nil
	}
	return tag.String()
}

func newCollator(locale, sensitivity, caseFirst string, numeric, ignorePunctuation bool) func(string, string) int {
	var opts []collate.Option
	switch sensitivity {
	case "base":
		opts = append(opts, collate.Loose)
	case "accent":
		opts = append(opts, collate.IgnoreCase)
	case "case":
		opts = append(opts, collate.IgnoreDiacritics)
	}
	if numeric {
		opts = append(opts, collate.Numeric)
	}
	tag, _ := language.Make(locale).SetTypeForKey("kn", "")
	c := collate.New(tag, opts...)
	return func(a, b string) int {
		if ignorePunctuation {
			a, b = strings.Map(skipPunctuation, a), strings.Map(skipPunctuation, b)
		}
		order := c.CompareString(a, b)
		if caseFirst == "false" || order == 0 || !strings.EqualFold(a, b) {
			return order
		}
		for _, r := range a {
			s, size := utf8.DecodeRuneInString(b)
			b = b[size:]
			if unicode.IsUpper(r) != unicode.IsUpper(s) {
				if unicode.IsUpper(r) == (caseFirst == "upper") {
					return -1
				}
				return 1
			}
		}
		return order
	}
}

func skipPunctuation(r rune) rune {
	if unicode.IsPunct(r) || unicode.IsSpace(r) {
		return -1
	}
	return r
}

func numberSymbols(locale, code, display string) map[string]any {
	p := message.NewPrinter(language.Make(locale))
	symbol, scale := code, 2
	if unit, err := currency.ParseISO(code); err == nil {
		scale, _ = currency.Standard.Rounding(unit)
		switch display {
		case "symbol":
			symbol = p.Sprintf("%v", currency.Symbol(unit))
		case "narrowSymbol":
			symbol = p.Sprintf("%v", currency.NarrowSymbol(unit))
		}
	}
	return map[string]any{
		"decimal": p.Sprintf("%v", number.Decimal(123456789.5)),
		"percent": p.Sprintf("%v", number.Percent(1)),
		"symbol":  symbol, "scale": scale,
	}
}

var zoneName = regexp.MustCompile(`^[A-Za-z][A-Za-z_0-9+-]*(/[A-Za-z][A-Za-z_0-9+-]*)*$`)

func timeZone(name string) any {
	var loc *time.Location
	if len(name) == 6 && (name[0] == '+' || name[0] == '-') {
		t, err := time.Parse("-07:00", name)
		if err != nil {
			return nil
		}
		_, offset := t.Zone()
		loc = time.FixedZone(name, offset)
	} else {
		if len(name) > 128 || !zoneName.MatchString(name) || name == "Local" {
			return nil
		}
		var err error
		loc, err = time.LoadLocation(name)
		if err != nil {
			return nil
		}
	}
	return func(ms int64) map[string]any {
		t := time.UnixMilli(ms).In(loc)
		zone, offset := t.Zone()
		return map[string]any{
			"year": t.Year(), "month": int(t.Month()), "day": t.Day(), "weekday": int(t.Weekday()),
			"hour": t.Hour(), "minute": t.Minute(), "second": t.Second(), "ms": t.Nanosecond() / 1e6,
			"zone": zone, "offset": offset / 60,
		}
	}
}
