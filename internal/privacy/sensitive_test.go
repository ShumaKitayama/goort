package privacy

import (
	"bytes"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

func TestSensitiveNoPublicEscapeHatches(t *testing.T) {
	typ := reflect.TypeFor[Sensitive[string]]()
	ptrTyp := reflect.TypeFor[*Sensitive[string]]()
	forbidden := []string{"Reveal", "Value", "UnsafeExpose"}
	for _, name := range forbidden {
		if _, ok := typ.MethodByName(name); ok {
			t.Fatalf("Sensitive[string] must not expose %s()", name)
		}
		if _, ok := ptrTyp.MethodByName(name); ok {
			t.Fatalf("*Sensitive[string] must not expose %s()", name)
		}
	}
}

func TestSensitiveMaskingAndSerialization(t *testing.T) {
	const sentinel = "sentinel.secret.999@example.test"
	s := FromTrustedString(sentinel)

	if got := fmt.Sprintf("%v", s); strings.Contains(got, sentinel) || got != "[REDACTED]" {
		t.Fatalf("%%v leaked or unexpected: %q", got)
	}
	if got := fmt.Sprintf("%#v", s); strings.Contains(got, sentinel) {
		t.Fatalf("%%#v leaked: %q", got)
	}
	if got := fmt.Sprintf("%+v", s); strings.Contains(got, sentinel) {
		t.Fatalf("%%+v leaked: %q", got)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("test", slog.Any("email", s))
	if strings.Contains(buf.String(), sentinel) {
		t.Fatalf("slog.Any leaked: %s", buf.String())
	}

	if b, err := jsonv1.Marshal(s); err == nil || strings.Contains(string(b), sentinel) {
		t.Fatalf("json v1 Marshal should fail without leak, got b=%q err=%v", string(b), err)
	}
	if b, err := jsonv2.Marshal(s); err == nil || strings.Contains(string(b), sentinel) {
		t.Fatalf("json v2 Marshal should fail without leak, got b=%q err=%v", string(b), err)
	}
	if b, err := s.MarshalText(); err == nil || strings.Contains(string(b), sentinel) {
		t.Fatalf("MarshalText should fail without leak, got b=%q err=%v", string(b), err)
	}
}
