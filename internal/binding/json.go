package binding

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"sync"
	"unicode/utf8"

	"github.com/ShumaKitayama/goort/internal/schema"
)

var readerPool = sync.Pool{
	New: func() any {
		return new(bytes.Reader)
	},
}

func invalidJSONErr(detail string) *BindError {
	return &BindError{
		Status: http.StatusBadRequest,
		Code:   "INVALID_JSON",
		Title:  "Bad Request",
		Detail: detail,
	}
}

func invalidTypeErr(field, detail string) *BindError {
	return &BindError{
		Status: http.StatusBadRequest,
		Code:   "INVALID_TYPE",
		Title:  "Bad Request",
		Detail: detail,
		Field:  field,
	}
}

// DecodeAndValidateJSON performs strict UTF-8, single-object, duplicate-key,
// unknown-member, nullability, required-presence, and int64-string validation
// before unmarshaling via encoding/json/v2.
func DecodeAndValidateJSON(raw []byte, bodyPtr reflect.Value, plan *ObjectPlan) *BindError {
	if !utf8.Valid(raw) {
		return invalidJSONErr("request body contains invalid UTF-8")
	}

	br := readerPool.Get().(*bytes.Reader)
	br.Reset(raw)
	defer readerPool.Put(br)

	dec := jsontext.NewDecoder(br)
	if err := validateJSONObject(dec, plan); err != nil {
		return err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return invalidJSONErr("trailing data after JSON object")
	}

	if err := jsonv2.Unmarshal(raw, bodyPtr.Interface(), jsonv2.RejectUnknownMembers(true)); err != nil {
		return invalidTypeErr("", "invalid JSON value or numeric range")
	}
	return validateObjectValue(bodyPtr.Elem(), plan)
}

func validateJSONObject(dec *jsontext.Decoder, plan *ObjectPlan) *BindError {
	tok, err := dec.ReadToken()
	if err != nil {
		return invalidJSONErr("malformed JSON object")
	}
	if tok.Kind() != '{' {
		return invalidTypeErr("", "expected JSON object")
	}

	var seenMask uint64
	var seenSlice []bool
	if len(plan.Fields) > 64 {
		seenSlice = make([]bool, len(plan.Fields))
	}

	for {
		t, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON object")
		}
		if t.Kind() == '}' {
			break
		}
		if t.Kind() != '"' {
			return invalidJSONErr("expected JSON object key")
		}
		key := t.String()
		idx, ok := plan.ByName[key]
		if !ok {
			return invalidJSONErr("unknown JSON field")
		}
		if len(plan.Fields) <= 64 {
			bit := uint64(1) << uint(idx)
			if seenMask&bit != 0 {
				return invalidJSONErr("duplicate JSON key")
			}
			seenMask |= bit
		} else {
			if seenSlice[idx] {
				return invalidJSONErr("duplicate JSON key")
			}
			seenSlice[idx] = true
		}

		if bErr := validateJSONFieldValue(dec, &plan.Fields[idx]); bErr != nil {
			return bErr
		}
	}

	if len(plan.Fields) <= 64 {
		missing := plan.RequiredMask &^ seenMask
		if missing != 0 {
			for i := range plan.Fields {
				if missing&(1<<uint(i)) != 0 {
					name := plan.Fields[i].Schema.Name
					return validationErr(name, "required", fmt.Sprintf("missing required field %s", name))
				}
			}
		}
	} else {
		for _, idx := range plan.RequiredIdx {
			if !seenSlice[idx] {
				name := plan.Fields[idx].Schema.Name
				return validationErr(name, "required", fmt.Sprintf("missing required field %s", name))
			}
		}
	}
	return nil
}

func validateJSONFieldValue(dec *jsontext.Decoder, fp *BodyFieldPlan) *BindError {
	k := dec.PeekKind()
	if k == 0 {
		return invalidJSONErr("unexpected end of JSON input")
	}
	if k == 'n' {
		if _, err := dec.ReadToken(); err != nil {
			return invalidJSONErr("malformed JSON null")
		}
		if !fp.Schema.InputNullable {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s cannot be null", fp.Schema.Name))
		}
		return nil
	}

	switch fp.Schema.WireFormat {
	case schema.WireString, schema.WireSensitiveString, schema.WireRFC3339:
		tok, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON string")
		}
		if tok.Kind() != '"' {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a JSON string", fp.Schema.Name))
		}
		return nil
	case schema.WireBool:
		tok, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON boolean")
		}
		if tok.Kind() != 't' && tok.Kind() != 'f' {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a JSON boolean", fp.Schema.Name))
		}
		return nil
	case schema.WireInt32:
		tok, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON number")
		}
		if tok.Kind() != '0' {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a JSON integer", fp.Schema.Name))
		}
		return nil
	case schema.WireInt64String:
		tok, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON string")
		}
		if tok.Kind() != '"' {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("int64 field %s must be encoded as a JSON string", fp.Schema.Name))
		}
		if !isStrictInt64String(tok.String()) {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a valid base-10 int64 string", fp.Schema.Name))
		}
		return nil
	case schema.WireFloat64:
		tok, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON number")
		}
		if tok.Kind() != '0' {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a JSON number", fp.Schema.Name))
		}
		return nil
	case schema.WireObject:
		return validateJSONObject(dec, fp.Children)
	case schema.WireArray:
		tok, err := dec.ReadToken()
		if err != nil {
			return invalidJSONErr("malformed JSON array")
		}
		if tok.Kind() != '[' {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a JSON array", fp.Schema.Name))
		}
		for dec.PeekKind() != ']' {
			if dec.PeekKind() == 0 {
				return invalidJSONErr("unterminated JSON array")
			}
			if bErr := validateJSONFieldValue(dec, fp.Elem); bErr != nil {
				return bErr
			}
		}
		if _, err := dec.ReadToken(); err != nil {
			return invalidJSONErr("malformed JSON array")
		}
		return nil
	default:
		return invalidTypeErr(fp.Schema.Name, "unsupported wire format")
	}
}

func isStrictInt64String(s string) bool {
	if s == "" {
		return false
	}
	// Reject leading '+' or whitespace; require canonical integer digits.
	start := 0
	if s[0] == '-' {
		if len(s) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

// ValidateAndMarshalOutput normalizes nil non-omitzero slices to empty slices,
// rejects non-finite float64 values, and encodes into a bounded buffer.
func ValidateAndMarshalOutput(out any, plan *ObjectPlan, maxBytes int64) ([]byte, error) {
	if out == nil {
		return nil, errors.New("nil output")
	}
	v := reflect.ValueOf(out)
	normalized, _, err := prepareOutputValue(v, plan)
	if err != nil {
		return nil, err
	}

	lw := &limitedBuffer{limit: maxBytes}
	if err := jsonv2.MarshalWrite(lw, normalized); err != nil {
		return nil, err
	}
	return lw.buf.Bytes(), nil
}

func prepareOutputValue(v reflect.Value, plan *ObjectPlan) (any, bool, error) {
	if plan == nil {
		return v.Interface(), false, nil
	}
	var copyVal reflect.Value
	cloned := false
	ensureClone := func() {
		if !cloned {
			copyVal = reflect.New(v.Type()).Elem()
			copyVal.Set(v)
			cloned = true
		}
	}

	for i := range plan.Fields {
		fp := &plan.Fields[i]
		fv := v.Field(fp.Index)
		if fp.IsPointer {
			if fv.IsNil() {
				continue
			}
			fv = fv.Elem()
		} else if fp.Schema.OutputOmission == schema.OmitOmitzero && fv.IsZero() {
			continue
		}
		updated, changed, err := validateAndPrepareOutputField(fv, fp)
		if err != nil {
			return nil, false, err
		}
		if changed {
			ensureClone()
			target := copyVal.Field(fp.Index)
			if fp.IsPointer {
				ptrCopy := reflect.New(updated.Type())
				ptrCopy.Elem().Set(updated)
				target.Set(ptrCopy.Convert(target.Type()))
			} else {
				target.Set(updated)
			}
		}
	}

	if cloned {
		return copyVal.Interface(), true, nil
	}
	return v.Interface(), false, nil
}

func validateAndPrepareOutputField(fv reflect.Value, fp *BodyFieldPlan) (reflect.Value, bool, error) {
	fs := fp.Schema
	switch fs.WireFormat {
	case schema.WireString:
		if bErr := validateStringConstraints(fs.Name, fv.String(), fs.Constraints); bErr != nil {
			return reflect.Value{}, false, fmt.Errorf("output.%s contract violation (%s)", fs.Name, bErr.Rule)
		}
		return reflect.Value{}, false, nil
	case schema.WireInt32, schema.WireInt64String:
		if bErr := validateIntConstraints(fs.Name, fv.Int(), fs.Constraints); bErr != nil {
			return reflect.Value{}, false, fmt.Errorf("output.%s contract violation (%s)", fs.Name, bErr.Rule)
		}
		return reflect.Value{}, false, nil
	case schema.WireFloat64:
		f := fv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return reflect.Value{}, false, fmt.Errorf("output.%s contains non-finite float64", fs.Name)
		}
		if bErr := validateFloatConstraints(fs.Name, f, fs.Constraints); bErr != nil {
			return reflect.Value{}, false, fmt.Errorf("output.%s contract violation (%s)", fs.Name, bErr.Rule)
		}
		return reflect.Value{}, false, nil
	case schema.WireArray:
		outSlice := fv
		changed := false
		if fv.IsNil() && fs.OutputOmission != schema.OmitOmitzero {
			outSlice = reflect.MakeSlice(fv.Type(), 0, 0)
			changed = true
		}
		if fp.Elem != nil {
			for j := range outSlice.Len() {
				elem := outSlice.Index(j)
				if fp.Elem.IsPointer {
					if elem.IsNil() {
						continue
					}
					elem = elem.Elem()
				}
				subVal, subChanged, err := validateAndPrepareOutputField(elem, fp.Elem)
				if err != nil {
					return reflect.Value{}, false, err
				}
				if subChanged {
					if !changed {
						clonedSlice := reflect.MakeSlice(fv.Type(), outSlice.Len(), outSlice.Len())
						reflect.Copy(clonedSlice, outSlice)
						outSlice = clonedSlice
						changed = true
					}
					dstElem := outSlice.Index(j)
					if fp.Elem.IsPointer {
						ptrCopy := reflect.New(subVal.Type())
						ptrCopy.Elem().Set(subVal)
						dstElem.Set(ptrCopy.Convert(dstElem.Type()))
					} else {
						dstElem.Set(subVal)
					}
				}
			}
		}
		return outSlice, changed, nil
	case schema.WireObject:
		sub, subChanged, err := prepareOutputValue(fv, fp.Children)
		if err != nil {
			return reflect.Value{}, false, err
		}
		if subChanged {
			return reflect.ValueOf(sub), true, nil
		}
		return reflect.Value{}, false, nil
	default:
		return reflect.Value{}, false, nil
	}
}

var errResponseTooLarge = errors.New("response exceeds maximum allowed size")

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int64
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.limit > 0 && int64(l.buf.Len()+len(p)) > l.limit {
		return 0, errResponseTooLarge
	}
	return l.buf.Write(p)
}
