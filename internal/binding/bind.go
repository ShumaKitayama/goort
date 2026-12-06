package binding

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/internal/schema"
)

// BindRequest binds and validates Path, Query, Headers, and Body into a fresh
// Input struct value according to the precompiled Plan.
func BindRequest(w http.ResponseWriter, r *http.Request, plan *Plan, maxBodyBytes int64, onDecode func()) (reflect.Value, *BindError) {
	inVal := reflect.New(plan.InputType).Elem()

	if plan.HasPath {
		pathSec := inVal.Field(plan.PathIdx)
		for _, fp := range plan.PathFields {
			raw := r.PathValue(fp.Schema.Name)
			if raw == "" {
				return reflect.Value{}, validationErr(fp.Schema.Name, "required", fmt.Sprintf("missing path parameter %s", fp.Schema.Name))
			}
			if bErr := assignScalarField(pathSec.Field(fp.Index), fp, raw); bErr != nil {
				return reflect.Value{}, bErr
			}
		}
	}

	if plan.HasQuery && len(plan.QueryFields) > 0 {
		q := r.URL.Query()
		querySec := inVal.Field(plan.QueryIdx)
		for _, fp := range plan.QueryFields {
			vals, exists := q[fp.Schema.Name]
			if len(vals) > 1 {
				return reflect.Value{}, &BindError{
					Status: http.StatusBadRequest,
					Code:   "AMBIGUOUS_INPUT",
					Title:  "Bad Request",
					Detail: fmt.Sprintf("query parameter %s must not have multiple values", fp.Schema.Name),
					Field:  fp.Schema.Name,
				}
			}
			if !exists {
				if fp.Schema.InputRequired {
					return reflect.Value{}, validationErr(fp.Schema.Name, "required", fmt.Sprintf("missing required query parameter %s", fp.Schema.Name))
				}
				continue
			}
			if bErr := assignScalarField(querySec.Field(fp.Index), fp, vals[0]); bErr != nil {
				return reflect.Value{}, bErr
			}
		}
	}

	if plan.HasHeaders && len(plan.HeaderFields) > 0 {
		hdrSec := inVal.Field(plan.HeadersIdx)
		for _, fp := range plan.HeaderFields {
			vals := r.Header.Values(fp.Schema.Name)
			if len(vals) > 1 {
				return reflect.Value{}, &BindError{
					Status: http.StatusBadRequest,
					Code:   "AMBIGUOUS_INPUT",
					Title:  "Bad Request",
					Detail: fmt.Sprintf("header %s must not have multiple values", fp.Schema.Name),
					Field:  fp.Schema.Name,
				}
			}
			if len(vals) == 0 {
				if fp.Schema.InputRequired {
					return reflect.Value{}, validationErr(fp.Schema.Name, "required", fmt.Sprintf("missing required header %s", fp.Schema.Name))
				}
				continue
			}
			if bErr := assignScalarField(hdrSec.Field(fp.Index), fp, vals[0]); bErr != nil {
				return reflect.Value{}, bErr
			}
		}
	}

	if !plan.HasBody {
		if r.Body != nil {
			var probe [1]byte
			n, err := r.Body.Read(probe[:])
			if n > 0 || (err != nil && !errors.Is(err, io.EOF)) {
				return reflect.Value{}, invalidJSONErr("request body is not allowed for this route")
			}
		}
		return inVal, nil
	}

	if ce := strings.TrimSpace(r.Header.Get("Content-Encoding")); ce != "" && !strings.EqualFold(ce, "identity") {
		return reflect.Value{}, &BindError{
			Status: http.StatusUnsupportedMediaType,
			Code:   "UNSUPPORTED_MEDIA_TYPE",
			Title:  "Unsupported Media Type",
			Detail: "Unsupported Content-Encoding.",
		}
	}

	ct := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		return reflect.Value{}, &BindError{
			Status: http.StatusUnsupportedMediaType,
			Code:   "UNSUPPORTED_MEDIA_TYPE",
			Title:  "Unsupported Media Type",
			Detail: "Content-Type must be application/json.",
		}
	}

	if maxBodyBytes <= 0 {
		return reflect.Value{}, &BindError{
			Status: http.StatusInternalServerError,
			Code:   "INTERNAL_ERROR",
			Title:  "Internal Server Error",
			Detail: "Body size limit is not configured.",
		}
	}
	bodyReader := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	rawBody, err := io.ReadAll(bodyReader)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return reflect.Value{}, &BindError{
				Status: http.StatusRequestEntityTooLarge,
				Code:   "PAYLOAD_TOO_LARGE",
				Title:  "Payload Too Large",
				Detail: "Request body exceeds maximum allowed size.",
			}
		}
		return reflect.Value{}, invalidJSONErr("failed to read request body")
	}

	if onDecode != nil {
		onDecode()
	}

	bodyPtr := inVal.Field(plan.BodyIdx).Addr()
	if bErr := DecodeAndValidateJSON(rawBody, bodyPtr, plan.BodyPlan); bErr != nil {
		return reflect.Value{}, bErr
	}
	return inVal, nil
}

func assignScalarField(dst reflect.Value, fp ScalarFieldPlan, raw string) *BindError {
	target := dst
	if fp.IsPointer {
		ptr := reflect.New(dst.Type().Elem())
		dst.Set(ptr.Convert(dst.Type()))
		target = ptr.Elem()
	}

	switch fp.Schema.WireFormat {
	case schema.WireString:
		target.SetString(raw)
	case schema.WireBool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a boolean", fp.Schema.Name))
		}
		target.SetBool(b)
	case schema.WireInt32:
		v, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be an int32", fp.Schema.Name))
		}
		target.SetInt(v)
	case schema.WireInt64Text:
		if !isStrictInt64String(raw) {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a valid base-10 int64", fp.Schema.Name))
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s out of int64 range", fp.Schema.Name))
		}
		target.SetInt(v)
	case schema.WireFloat64:
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be a finite float64", fp.Schema.Name))
		}
		target.SetFloat(v)
	case schema.WireRFC3339:
		tm, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return invalidTypeErr(fp.Schema.Name, fmt.Sprintf("field %s must be RFC 3339 timestamp", fp.Schema.Name))
		}
		target.Set(reflect.ValueOf(tm))
	default:
		return invalidTypeErr(fp.Schema.Name, "unsupported scalar type")
	}

	return validateScalarValue(dst, fp.Schema, fp.IsPointer)
}
