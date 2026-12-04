package privacy

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"strings"
	"unicode/utf8"
)

const redactedMask = "[REDACTED]"

var (
	// ErrSensitiveSerialization is returned whenever Sensitive[T] is marshaled
	// to JSON or text, preventing accidental secret/PII disclosure.
	ErrSensitiveSerialization = errors.New("privacy: sensitive value cannot be serialized")

	// ErrInvalidSensitiveInput is returned without echoing the raw input value.
	ErrInvalidSensitiveInput = errors.New("privacy: invalid sensitive string input")

	// ErrInvalidEmail is returned when email validation fails, without echoing the raw value.
	ErrInvalidEmail = errors.New("privacy: invalid email format")
)

// Sensitive wraps a string-backed PII or secret value and prevents accidental
// exposure via fmt, slog, encoding/json, encoding/json/v2, or encoding.TextMarshaler.
//
// The raw value is held only inside a closure, so reflection-based formatters
// (fmt on unexported struct fields) observe a func pointer rather than the value.
// It intentionally does NOT implement Reveal(), driver.Valuer.Value(), or UnsafeExpose().
// The zero value is valid and represents an empty value.
type Sensitive[T ~string] struct {
	get func() T
}

// FromTrustedString constructs a Sensitive[T] from an internal trusted value.
func FromTrustedString[T ~string](v T) Sensitive[T] {
	return Sensitive[T]{get: func() T { return v }}
}

func (s Sensitive[T]) value() T {
	if s.get == nil {
		return ""
	}
	return s.get()
}

// String implements fmt.Stringer and always returns a fixed mask.
func (s Sensitive[T]) String() string { return redactedMask }

// GoString implements fmt.GoStringer and always returns a fixed mask.
func (s Sensitive[T]) GoString() string { return "privacy.Sensitive(" + redactedMask + ")" }

// Format implements fmt.Formatter and always writes a fixed mask.
func (s Sensitive[T]) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redactedMask)
}

// LogValue implements slog.LogValuer and always returns a fixed mask.
func (s Sensitive[T]) LogValue() slog.Value { return slog.StringValue(redactedMask) }

// MarshalJSON implements json.Marshaler (v1) and refuses to serialize the raw value.
func (s Sensitive[T]) MarshalJSON() ([]byte, error) { return nil, ErrSensitiveSerialization }

// MarshalJSONTo implements json/v2.MarshalerTo and refuses to serialize the raw value.
func (s Sensitive[T]) MarshalJSONTo(*jsontext.Encoder) error { return ErrSensitiveSerialization }

// MarshalText implements encoding.TextMarshaler and refuses to serialize the raw value.
func (s Sensitive[T]) MarshalText() ([]byte, error) { return nil, ErrSensitiveSerialization }

// UnmarshalJSON implements json.Unmarshaler (v1). Errors never include the raw input.
func (s *Sensitive[T]) UnmarshalJSON(data []byte) error {
	var str string
	if err := jsonv2.Unmarshal(data, &str); err != nil {
		return ErrInvalidSensitiveInput
	}
	v := T(str)
	s.get = func() T { return v }
	return nil
}

// UnmarshalJSONFrom implements json/v2.UnmarshalerFrom. Errors never include the raw input.
func (s *Sensitive[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	tok, err := dec.ReadToken()
	if err != nil || tok.Kind() != '"' {
		return ErrInvalidSensitiveInput
	}
	str := tok.String()
	if !utf8.ValidString(str) {
		return ErrInvalidSensitiveInput
	}
	v := T(str)
	s.get = func() T { return v }
	return nil
}

// UnmarshalText implements encoding.TextUnmarshaler and stores valid UTF-8 text.
func (s *Sensitive[T]) UnmarshalText(text []byte) error {
	if !utf8.Valid(text) {
		return ErrInvalidSensitiveInput
	}
	v := T(text)
	s.get = func() T { return v }
	return nil
}

// IsEmpty reports whether the wrapped string is empty.
func IsEmpty[T ~string](s Sensitive[T]) bool { return len(s.value()) == 0 }

// RuneLen returns the Unicode code point count without exposing the raw value.
func RuneLen[T ~string](s Sensitive[T]) int { return utf8.RuneCountInString(string(s.value())) }

// ValidateEmail checks syntactic email validity without returning or echoing the raw value.
func ValidateEmail[T ~string](s Sensitive[T]) error {
	v := string(s.value())
	if v == "" || strings.ContainsAny(v, " \t\r\n") {
		return ErrInvalidEmail
	}
	addr, err := mail.ParseAddress(v)
	if err != nil || addr.Address != v {
		return ErrInvalidEmail
	}
	at := strings.LastIndexByte(v, '@')
	if at <= 0 || at >= len(v)-1 {
		return ErrInvalidEmail
	}
	domain := v[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return ErrInvalidEmail
	}
	return nil
}
