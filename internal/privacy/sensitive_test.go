package privacy

import (
	"bytes"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const sentinel = "sentinel.secret.999@example.test"

type publicParent struct {
	Name string
	S    Sensitive[string]
}

type privateParent struct {
	Name string
	s    Sensitive[string]
}

type deepParent struct {
	Inner struct {
		inner privateParent
		Pub   publicParent
	}
}

func mustNotLeak(t *testing.T, label, out string) {
	t.Helper()
	if strings.Contains(out, sentinel) || strings.Contains(out, "sentinel.secret") {
		t.Errorf("LEAK in %s: %s", label, out)
	}
}

func TestSensitiveNoPublicEscapeHatches(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[Sensitive[string]](), reflect.TypeFor[*Sensitive[string]]()} {
		for _, name := range []string{"Reveal", "Value", "UnsafeExpose", "Get", "Raw", "Expose"} {
			if _, ok := typ.MethodByName(name); ok {
				t.Fatalf("%s must not expose %s()", typ, name)
			}
		}
	}
}

func TestSensitiveFmtAllVerbsAndShapes(t *testing.T) {
	s := FromTrustedString(sentinel)
	var iface any = s
	ps := &s
	values := map[string]any{
		"direct":         s,
		"pointer":        ps,
		"interface":      iface,
		"public_field":   publicParent{Name: "a", S: s},
		"private_field":  privateParent{Name: "a", s: s},
		"private_ptr":    &privateParent{Name: "a", s: s},
		"deep_nested":    deepParent{Inner: struct {
			inner privateParent
			Pub   publicParent
		}{inner: privateParent{s: s}, Pub: publicParent{S: s}}},
		"slice":          []Sensitive[string]{s, s},
		"map_value":      map[string]Sensitive[string]{"k": s},
		"slice_private":  []privateParent{{s: s}},
		"map_private":    map[string]privateParent{"k": {s: s}},
	}
	for name, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
			mustNotLeak(t, name+" "+verb, fmt.Sprintf(verb, v))
		}
	}
}

func TestSensitiveSlog(t *testing.T) {
	s := FromTrustedString(sentinel)
	for _, mk := range []struct {
		name string
		h    func(*bytes.Buffer) slog.Handler
	}{
		{"json", func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) }},
		{"text", func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) }},
	} {
		var buf bytes.Buffer
		l := slog.New(mk.h(&buf)).With("w", s)
		l.Info("m", slog.Any("direct", s),
			slog.Any("pub", publicParent{S: s}),
			slog.Any("priv", privateParent{s: s}),
			slog.Group("g", slog.Any("s", s), slog.Any("priv", privateParent{s: s})))
		mustNotLeak(t, "slog "+mk.name, buf.String())
	}
}

func TestSensitiveSerialization(t *testing.T) {
	s := FromTrustedString(sentinel)
	for name, v := range map[string]any{
		"direct": s, "public_parent": publicParent{S: s}, "nested": []publicParent{{S: s}},
	} {
		if b, err := jsonv1.Marshal(v); err == nil {
			t.Errorf("json v1 %s unexpectedly succeeded: %s", name, b)
		} else {
			mustNotLeak(t, "json v1 err "+name, err.Error())
		}
		if b, err := jsonv2.Marshal(v); err == nil {
			t.Errorf("json v2 %s unexpectedly succeeded: %s", name, b)
		} else {
			mustNotLeak(t, "json v2 err "+name, err.Error())
		}
	}
	if b, err := s.MarshalText(); err == nil {
		t.Errorf("MarshalText succeeded: %s", b)
	}
}

func TestSensitiveZeroValueAndDecode(t *testing.T) {
	var z Sensitive[string]
	if !IsEmpty(z) || RuneLen(z) != 0 {
		t.Fatal("zero value must be empty")
	}
	_ = fmt.Sprintf("%v %#v", z, z)
	if err := ValidateEmail(z); err == nil {
		t.Fatal("zero value must fail email validation")
	}

	var s Sensitive[string]
	if err := jsonv2.Unmarshal([]byte(`"`+sentinel+`"`), &s); err != nil {
		t.Fatal(err)
	}
	if IsEmpty(s) || ValidateEmail(s) != nil {
		t.Fatal("decoded value must be valid")
	}
	var bad Sensitive[string]
	err := jsonv2.Unmarshal([]byte(`123`), &bad)
	if err == nil {
		t.Fatal("expected error on non-string")
	}
	mustNotLeak(t, "decode err", err.Error())
	if !IsEmpty(bad) {
		t.Fatal("failed decode must not leave partial value")
	}
}

func TestSensitiveConcurrentRead(t *testing.T) {
	s := FromTrustedString(sentinel)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 200 {
				_ = ValidateEmail(s)
				_ = fmt.Sprintf("%v", s)
				_ = RuneLen(s)
			}
		})
	}
	wg.Wait()
}

// Benchmarks compare the closure design with the P0a direct-holding baseline.
type directSensitive struct{ raw string }

func BenchmarkCreate_Closure(b *testing.B) {
	for b.Loop() {
		_ = FromTrustedString("buyer@example.test")
	}
}

func BenchmarkCreate_Direct(b *testing.B) {
	for b.Loop() {
		_ = directSensitive{raw: "buyer@example.test"}
	}
}

func BenchmarkDecode_Closure(b *testing.B) {
	data := []byte(`"buyer@example.test"`)
	b.ReportAllocs()
	for b.Loop() {
		var s Sensitive[string]
		if err := jsonv2.Unmarshal(data, &s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFormat_Closure(b *testing.B) {
	s := FromTrustedString("buyer@example.test")
	b.ReportAllocs()
	for b.Loop() {
		_ = fmt.Sprintf("%v", s)
	}
}
