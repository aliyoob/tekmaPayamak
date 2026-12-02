package portalapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/google/uuid"

	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
)

// basePath is where the portal API is served (openapi.yaml servers[0]).
const basePath = "/portal/v1"

func init() {
	// kin-openapi validates date-time out of the box; add the other string
	// formats openapi.yaml uses so they are checked before the handlers run.
	openapi3.DefineStringFormatValidator("uuid", openapi3.NewCallbackValidator(func(s string) error {
		if _, err := uuid.Parse(s); err != nil || len(s) != 36 {
			return errors.New("not a uuid")
		}
		return nil
	}))
	openapi3.DefineStringFormatValidator("email", openapi3.NewCallbackValidator(func(s string) error {
		a, err := mail.ParseAddress(s)
		if err != nil || a.Address != s {
			return errors.New("not an email address")
		}
		return nil
	}))
	openapi3.DefineStringFormatValidator("uri", openapi3.NewCallbackValidator(func(s string) error {
		u, err := url.Parse(s)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return errors.New("not an absolute URI")
		}
		return nil
	}))
}

// specRouter finds openapi.yaml operations and validates requests against
// the spec: parameters (400 invalid_request), and JSON bodies with every
// object schema closed (unknown fields → 400 invalid_json unknown_field,
// wrong JSON types → 400 invalid_json invalid_type, constraint violations
// → 422 validation_failed with errors[]).
type specRouter struct {
	doc    *openapi3.T
	router routers.Router
}

func newSpecRouter() (*specRouter, error) {
	doc, err := portalgen.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("portalapi: load spec: %w", err)
	}
	// Match paths without the server prefix (the middleware strips it).
	doc.Servers = nil
	closeRequestSchemas(doc)
	r, err := legacy.NewRouter(doc)
	if err != nil {
		return nil, fmt.Errorf("portalapi: spec router: %w", err)
	}
	return &specRouter{doc: doc, router: r}, nil
}

// closeRequestSchemas sets additionalProperties: false on every object
// schema reachable from a request body that does not say otherwise, so
// unknown fields are rejected (the generated decoder ignores them).
func closeRequestSchemas(doc *openapi3.T) {
	seen := map[*openapi3.Schema]bool{}
	var walk func(s *openapi3.SchemaRef)
	walk = func(ref *openapi3.SchemaRef) {
		if ref == nil || ref.Value == nil || seen[ref.Value] {
			return
		}
		s := ref.Value
		seen[s] = true
		if s.Type.Is("object") && len(s.Properties) > 0 && s.AdditionalProperties.Has == nil && s.AdditionalProperties.Schema == nil {
			f := false
			s.AdditionalProperties.Has = &f
		}
		for _, p := range s.Properties {
			walk(p)
		}
		walk(s.Items)
		walk(s.AdditionalProperties.Schema)
		for _, l := range [][]*openapi3.SchemaRef{s.OneOf, s.AnyOf, s.AllOf} {
			for _, x := range l {
				walk(x)
			}
		}
	}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if op.RequestBody == nil || op.RequestBody.Value == nil {
				continue
			}
			for ct, mt := range op.RequestBody.Value.Content {
				if strings.HasPrefix(ct, "application/json") {
					walk(mt.Schema)
				}
			}
		}
	}
}

// find returns the openapi.yaml route of r (path relative to basePath), or
// nil when r is not a core operation.
func (s *specRouter) find(r *http.Request) (*routers.Route, map[string]string) {
	rel, ok := strings.CutPrefix(r.URL.Path, basePath)
	if !ok {
		return nil, nil
	}
	u := *r.URL
	u.Path, u.RawPath = rel, ""
	u.Host, u.Scheme = "", ""
	cp := r.Clone(r.Context())
	cp.URL = &u
	route, params, err := s.router.FindRoute(cp)
	if err != nil {
		return nil, nil
	}
	return route, params
}

// validate checks r against route. body is the already-read JSON body
// (nil for bodiless and multipart requests).
func (s *specRouter) validate(ctx context.Context, r *http.Request, route *routers.Route, params map[string]string, body []byte, multipart bool) *httpx.Error {
	cp := r.Clone(ctx)
	rel := strings.TrimPrefix(r.URL.Path, basePath)
	u := *r.URL
	u.Path, u.RawPath = rel, ""
	cp.URL = &u
	if body != nil {
		cp.Body = io.NopCloser(bytes.NewReader(body))
	} else {
		cp.Body = http.NoBody
	}
	in := &openapi3filter.RequestValidationInput{
		Request:    cp,
		PathParams: params,
		Route:      route,
		Options: &openapi3filter.Options{
			MultiError:          true,
			AuthenticationFunc:  openapi3filter.NoopAuthenticationFunc,
			ExcludeRequestBody:  multipart || body == nil,
			SkipSettingDefaults: true,
		},
	}
	err := openapi3filter.ValidateRequest(ctx, in)
	if err == nil {
		return nil
	}
	return mapValidationError(err)
}

// mapValidationError converts kin-openapi errors to problems with fixed,
// client-safe messages (values are never echoed).
func mapValidationError(err error) *httpx.Error {
	var badReq []httpx.FieldError
	var unproc []httpx.FieldError
	var paramErr bool
	var visit func(error)
	visit = func(e error) {
		// Type switches, not errors.As: MultiError.As and RequestError.Unwrap
		// would otherwise skip the RequestError layer (and its Parameter).
		switch v := e.(type) {
		case openapi3.MultiError:
			for _, x := range v {
				visit(x)
			}
			return
		case *openapi3filter.RequestError:
			if v.Parameter != nil {
				paramErr = true
				return
			}
			if v.Err == nil {
				badReq = append(badReq, httpx.FieldError{Code: httpx.FieldCodeInvalidValue, Message: "request body contains an invalid value"})
				return
			}
			if errors.Is(v.Err, openapi3filter.ErrInvalidRequired) || errors.Is(v.Err, openapi3filter.ErrInvalidEmptyValue) {
				badReq = append(badReq, httpx.FieldError{Code: httpx.FieldCodeEmptyBody, Message: "request body is empty"})
				return
			}
			visit(v.Err)
			return
		}
		if se, ok := e.(*openapi3.SchemaError); ok {
			// oneOf failures wrap the per-variant errors; report those.
			var inner openapi3.MultiError
			if se.Origin != nil && errors.As(se.Origin, &inner) && len(inner) > 0 {
				visit(inner)
				return
			}
			field := strings.Join(se.JSONPointer(), ".")
			schemaField := se.SchemaField
			if schemaField == "properties" && strings.Contains(se.Reason, "is unsupported") {
				schemaField = "additionalProperties"
			}
			switch schemaField {
			case "type":
				badReq = append(badReq, httpx.FieldError{Field: field, Code: httpx.FieldCodeInvalidType, Message: "must be " + typeName(se.Schema)})
			case "nullable":
				badReq = append(badReq, httpx.FieldError{Field: field, Code: httpx.FieldCodeInvalidType, Message: "must not be null"})
			case "additionalProperties":
				if name := unsupportedProperty(se.Reason); name != "" {
					if field != "" {
						field += "."
					}
					field += name
				}
				badReq = append(badReq, httpx.FieldError{Field: field, Code: httpx.FieldCodeUnknownField, Message: "unknown field"})
			default:
				if se.SchemaField == "required" {
					if name := missingProperty(se.Reason); name != "" && !strings.HasSuffix(field, name) {
						if field != "" {
							field += "."
						}
						field += name
					}
				}
				code, msg := constraintMessage(se.SchemaField)
				unproc = append(unproc, httpx.FieldError{Field: field, Code: code, Message: msg})
			}
			return
		}
		var pe *openapi3filter.ParseError
		if errors.As(e, &pe) {
			badReq = append(badReq, httpx.FieldError{Code: httpx.FieldCodeMalformedJSON, Message: "request body is not valid JSON"})
			return
		}
		var sre *openapi3filter.SecurityRequirementsError
		if errors.As(e, &sre) {
			return
		}
		unproc = append(unproc, httpx.FieldError{Code: "invalid_value", Message: "invalid value"})
	}
	visit(err)
	if paramErr {
		return httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
	}
	if len(badReq) > 0 {
		return httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body", dedupe(badReq)...)
	}
	if len(unproc) > 0 {
		return validationFailed(dedupe(unproc)...)
	}
	return nil
}

func dedupe(fs []httpx.FieldError) []httpx.FieldError {
	seen := map[string]bool{}
	var out []httpx.FieldError
	for _, f := range fs {
		k := f.Field + "|" + f.Code
		if !seen[k] {
			seen[k] = true
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out
}

// unsupportedProperty extracts the name from kin's
// `property "x" is unsupported`.
func unsupportedProperty(reason string) string { return quoted(reason, "property ") }

// missingProperty extracts the name from kin's `property "x" is missing`.
func missingProperty(reason string) string { return quoted(reason, "property ") }

func quoted(reason, prefix string) string {
	i := strings.Index(reason, prefix+`"`)
	if i < 0 {
		return ""
	}
	rest := reason[i+len(prefix)+1:]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func typeName(s *openapi3.Schema) string {
	if s == nil || s.Type == nil {
		return "a different type"
	}
	switch {
	case s.Type.Is("string"):
		return "a string"
	case s.Type.Is("integer"):
		return "an integer"
	case s.Type.Is("number"):
		return "a number"
	case s.Type.Is("boolean"):
		return "a boolean"
	case s.Type.Is("array"):
		return "an array"
	case s.Type.Is("object"):
		return "an object"
	}
	return "a different type"
}

// constraintMessage maps a schema keyword to a stable code and message.
func constraintMessage(field string) (string, string) {
	switch field {
	case "required":
		return "required", "is required"
	case "minLength":
		return "too_short", "is too short"
	case "maxLength":
		return "too_long", "is too long"
	case "pattern":
		return "invalid_format", "has an invalid format"
	case "format":
		return "invalid_format", "has an invalid format"
	case "enum":
		return "invalid_value", "is not an allowed value"
	case "minimum", "exclusiveMinimum":
		return "too_small", "is too small"
	case "maximum", "exclusiveMaximum":
		return "too_large", "is too large"
	case "minItems":
		return "too_few_items", "has too few items"
	case "maxItems":
		return "too_many_items", "has too many items"
	case "uniqueItems":
		return "duplicate_items", "has duplicate items"
	case "oneOf", "anyOf", "discriminator":
		return "invalid_value", "does not match any allowed shape"
	}
	return "invalid_value", "is invalid"
}

// validationFailed is a 422 validation_failed problem.
func validationFailed(fields ...httpx.FieldError) *httpx.Error {
	e := httpx.Unprocessable("validation_failed", "Validation failed")
	e.Fields = fields
	return e
}
