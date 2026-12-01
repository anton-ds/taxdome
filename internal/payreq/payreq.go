// Package payreq parses and validates the body of a bulk payment request. It
// is pure logic: no HTTP, no database. Callers tell the two failure kinds
// apart with errors.Is(err, ErrMalformed) and errors.Is(err, ErrUnprocessable).
package payreq

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	// MaxPayments is the largest number of payments in one request.
	MaxPayments = 1000
	// MaxDescriptionRunes is the longest description, in Unicode code points.
	MaxDescriptionRunes = 500
)

var (
	// ErrMalformed marks a request that is not well formed (a later task maps
	// it to 400).
	ErrMalformed = errors.New("malformed request")
	// ErrUnprocessable marks a well-formed request that breaks a business
	// rule (a later task maps it to 422).
	ErrUnprocessable = errors.New("unprocessable request")
)

// Error is a validation failure. Its message names the field and is safe to
// show to a client; it never contains the description.
type Error struct {
	kind error
	msg  string
}

func (e *Error) Error() string { return e.msg }

// Is makes errors.Is(err, ErrMalformed) and errors.Is(err, ErrUnprocessable)
// work.
func (e *Error) Is(target error) bool { return target == e.kind }

func malformed(format string, args ...any) error {
	return &Error{kind: ErrMalformed, msg: fmt.Sprintf(format, args...)}
}

// Request is a validated bulk payment request.
type Request struct {
	PayerUUID  string // lower case
	Payments   []Payment
	TotalCents int64
}

// Payment is one validated payment, in request order.
type Payment struct {
	PayeeUUID   string // lower case
	AmountCents int64
	Description string // unchanged
}

// Parse validates the raw JSON body. Malformed input is reported before
// unprocessable input, so a self-payment is reported only for a request that
// is otherwise well formed.
func Parse(body []byte) (*Request, error) {
	// encoding/json would replace invalid bytes with U+FFFD, silently changing
	// what the client sent.
	if !utf8.Valid(body) {
		return nil, malformed("body must be valid UTF-8")
	}
	// Valid rejects bad JSON and anything after the first value.
	if !json.Valid(body) {
		return nil, malformed("body must be a single JSON object")
	}
	top, err := object(bytes.TrimSpace(body), "body")
	if err != nil {
		return nil, err
	}
	payer, err := uuidField(top, "payer_firm_uuid", "payer_firm_uuid")
	if err != nil {
		return nil, err
	}
	rawList, err := field(top, "payments", "payments")
	if err != nil {
		return nil, err
	}
	if rawList[0] != '[' {
		return nil, malformed("payments must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawList, &items); err != nil {
		return nil, malformed("payments must be an array")
	}
	if len(items) == 0 {
		return nil, malformed("payments must not be empty")
	}
	if len(items) > MaxPayments {
		return nil, malformed("payments must have at most %d items", MaxPayments)
	}

	req := &Request{PayerUUID: payer, Payments: make([]Payment, len(items))}
	selfIdx := -1
	for i, item := range items {
		p, err := parsePayment(item, i)
		if err != nil {
			return nil, err
		}
		if req.TotalCents > math.MaxInt64-p.AmountCents {
			return nil, malformed("total of payments does not fit the allowed range (at payments[%d].amount)", i)
		}
		req.TotalCents += p.AmountCents
		req.Payments[i] = p
		if selfIdx < 0 && p.PayeeUUID == payer {
			selfIdx = i
		}
	}
	if selfIdx >= 0 {
		return nil, &Error{kind: ErrUnprocessable,
			msg: fmt.Sprintf("payments[%d].payee_firm_uuid must differ from payer_firm_uuid", selfIdx)}
	}
	return req, nil
}

func parsePayment(raw json.RawMessage, i int) (Payment, error) {
	name := fmt.Sprintf("payments[%d]", i)
	obj, err := object(raw, name)
	if err != nil {
		return Payment{}, err
	}
	amountStr, err := stringField(obj, "amount", name+".amount")
	if err != nil {
		return Payment{}, err
	}
	cents, err := parseAmount(amountStr, name+".amount")
	if err != nil {
		return Payment{}, err
	}
	payee, err := uuidField(obj, "payee_firm_uuid", name+".payee_firm_uuid")
	if err != nil {
		return Payment{}, err
	}
	desc, err := stringField(obj, "description", name+".description")
	if err != nil {
		return Payment{}, err
	}
	if utf8.RuneCountInString(desc) > MaxDescriptionRunes {
		return Payment{}, malformed("%s.description must be at most %d characters", name, MaxDescriptionRunes)
	}
	if strings.ContainsRune(desc, 0) {
		return Payment{}, malformed("%s.description must not contain the NUL character", name)
	}
	return Payment{PayeeUUID: payee, AmountCents: cents, Description: desc}, nil
}

// object decodes raw, which must be a JSON object, into its raw members.
func object(raw []byte, name string) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || raw[0] != '{' {
		return nil, malformed("%s must be a JSON object", name)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, malformed("%s must be a JSON object", name)
	}
	return m, nil
}

// field returns the raw value of key, which must be present and not null.
func field(obj map[string]json.RawMessage, key, name string) (json.RawMessage, error) {
	raw, ok := obj[key]
	if !ok || string(raw) == "null" {
		return nil, malformed("%s is required", name)
	}
	return raw, nil
}

func stringField(obj map[string]json.RawMessage, key, name string) (string, error) {
	raw, err := field(obj, key, name)
	if err != nil {
		return "", err
	}
	var s string
	if raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", malformed("%s must be a string", name)
	}
	// Unmarshal turns a lone surrogate escape into U+FFFD; look at the raw
	// text to tell it from a real U+FFFD.
	if hasLoneSurrogate(raw) {
		return "", malformed("%s must not contain an unpaired surrogate escape", name)
	}
	return s, nil
}

// hasLoneSurrogate reports whether the JSON string token raw holds a \uD800 to
// \uDFFF escape that is not part of a high-then-low pair. raw is already
// known to be a valid JSON string, so every backslash starts a valid escape.
func hasLoneSurrogate(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		if raw[i+1] != 'u' {
			i++ // skip the escaped character, so `\\u` is not read as an escape
			continue
		}
		r := hex4(raw[i+2 : i+6])
		i += 5
		switch {
		case r >= 0xD800 && r <= 0xDBFF:
			if i+6 < len(raw) && raw[i+1] == '\\' && raw[i+2] == 'u' {
				if lo := hex4(raw[i+3 : i+7]); lo >= 0xDC00 && lo <= 0xDFFF {
					i += 6
					continue
				}
			}
			return true
		case r >= 0xDC00 && r <= 0xDFFF:
			return true
		}
	}
	return false
}

func hex4(b []byte) int {
	n := 0
	for _, c := range b {
		switch {
		case c >= '0' && c <= '9':
			n = n<<4 | int(c-'0')
		case c >= 'a' && c <= 'f':
			n = n<<4 | int(c-'a'+10)
		default:
			n = n<<4 | int(c-'A'+10)
		}
	}
	return n
}

func uuidField(obj map[string]json.RawMessage, key, name string) (string, error) {
	s, err := stringField(obj, key, name)
	if err != nil {
		return "", err
	}
	u, ok := normalizeUUID(s)
	if !ok {
		return "", malformed("%s must be a UUID in the form 8-4-4-4-12 hex digits", name)
	}
	return u, nil
}

// normalizeUUID accepts only the canonical 36-character form and returns it in
// lower case (P-1).
func normalizeUUID(s string) (string, bool) {
	if len(s) != 36 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return "", false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return "", false
			}
		}
	}
	return strings.ToLower(s), true
}

// parseAmount converts "digits[.d[d]]" to cents by hand (M-2) with overflow
// checks (M-3). Zero is rejected (M-4).
func parseAmount(s, name string) (int64, error) {
	whole, frac, hasDot := strings.Cut(s, ".")
	if !allDigits(whole) || (hasDot && (len(frac) < 1 || len(frac) > 2 || !allDigits(frac))) {
		return 0, malformed("%s must be a positive decimal with at most 2 decimal places", name)
	}
	var cents int64
	for i := 0; i < len(whole); i++ {
		d := int64(whole[i] - '0')
		if cents > (math.MaxInt64/100-d)/10 {
			return 0, malformed("%s is too large", name)
		}
		cents = cents*10 + d
	}
	// cents <= MaxInt64/100 here, so the multiplication cannot overflow.
	cents *= 100
	var f int64
	for i := 0; i < len(frac); i++ {
		f = f*10 + int64(frac[i]-'0')
	}
	if len(frac) == 1 {
		f *= 10
	}
	if cents > math.MaxInt64-f {
		return 0, malformed("%s is too large", name)
	}
	cents += f
	if cents == 0 {
		return 0, malformed("%s must be greater than zero", name)
	}
	return cents, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
