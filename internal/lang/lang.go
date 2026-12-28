// Package lang puts the words of the server into the language of whoever reads them. The program and its database keep one
// form of every text, the German one; this package has the English for each. What only the page says is in web/src/lib/text.
package lang

import (
	"fmt"
	"net/http"
	"strings"
)

// Code is a language of the page and of messages.
type Code string

// The languages.
const (
	DE Code = "de"
	EN Code = "en"
)

// Known says whether there are texts in a language.
func Known(c Code) bool { return c == DE || c == EN }

// Of returns the language of a request. The page names its own in this header; everything else gets English unless it prefers German.
func Of(r *http.Request) Code {
	if v := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language"))); v == "de" || strings.HasPrefix(v, "de-") || strings.HasPrefix(v, "de,") || strings.HasPrefix(v, "de;") {
		return DE
	}
	return EN
}

// T returns a text in a language; args fill it as in fmt.Sprintf. A text nobody has translated stays as it is.
func (c Code) T(text string, args ...any) string {
	if c != DE {
		if t, ok := english[text]; ok {
			text = t
		}
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}

const (
	dnsAt         = "DNS bei "
	unknownDevice = "Unbekanntes Gerät "
)

// DNSAt is the name of a DNS server of which only the operator is known.
func DNSAt(operator string) string { return dnsAt + operator }

// OperatorOfDNS takes DNSAt apart.
func OperatorOfDNS(name string) (string, bool) { return strings.CutPrefix(name, dnsAt) }

// UnknownDevice is the name of a device that has none; rest is the end of its MAC address.
func UnknownDevice(rest string) string { return unknownDevice + rest }

// Dest returns the name of a destination. Names of companies and services are the same in every language and pass through.
func (c Code) Dest(name string) string {
	if op, ok := OperatorOfDNS(name); ok {
		return c.T(dnsAt+"%s", op)
	}
	if t, ok := names[name]; ok && c != DE {
		return t
	}
	return name
}

// Dests is Dest for several, separated by commas.
func (c Code) Dests(list string) string {
	all := strings.Split(list, ", ")
	for i := range all {
		all[i] = c.Dest(all[i])
	}
	return strings.Join(all, ", ")
}

// Device returns the name of a device that has none of its own.
func (c Code) Device(name string) string {
	if rest, ok := strings.CutPrefix(name, unknownDevice); ok {
		return c.T(unknownDevice+"%s", rest)
	}
	return name
}

// Bytes writes an amount.
func (c Code) Bytes(n uint64) string {
	x, unit := float64(n), "B"
	for _, u := range []string{"kB", "MB", "GB", "TB"} {
		if x < 1000 {
			break
		}
		x, unit = x/1000, u
	}
	form := "%.0f %s"
	if x < 10 && unit != "B" {
		form = "%.1f %s"
	}
	s := fmt.Sprintf(form, x, unit)
	if c == DE {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Error is an error a person reads: a sentence that exists in every language, and the words of the program or library behind it.
type Error struct {
	Text  string
	Args  []any
	Cause error
}

// Errorf returns an Error; cause may be nil.
func Errorf(cause error, text string, args ...any) *Error { return &Error{text, args, cause} }

// Error is for the journal, which is in English.
func (e *Error) Error() string { return e.In(EN) }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Cause }

// Sentence is the text without the cause.
func (e *Error) Sentence(c Code) string { return c.T(e.Text, e.Args...) }

// In is the text with the cause.
func (e *Error) In(c Code) string {
	if e.Cause == nil {
		return e.Sentence(c)
	}
	return e.Sentence(c) + ": " + c.Err(e.Cause)
}

// Err returns the text of any error.
func (c Code) Err(err error) string {
	if e, ok := err.(*Error); ok { //nolint:errorlint // one that is wrapped has words around it that would get lost
		return e.In(c)
	}
	return err.Error()
}
