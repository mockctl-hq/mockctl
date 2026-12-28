package spec

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

// ExtractedParams holds parsed parameters metadata.
type ExtractedParams struct {
	Aliases               map[string]string
	RequiredCookies       []string
	CookieConstraints     map[string]*HeaderParamConstraint
	PathParamTypes        map[string]string
	PathParamFormats      map[string]string
	PathParamItemsTypes   map[string]string
	QueryParams           []string
	QueryParamConstraints map[string]*HeaderParamConstraint
	DefaultQueryParams    map[string]string
	DefaultHeaders        map[string]string
	DeprecatedParams      []string
	DeprecatedHeaders     []string
	DeprecatedPathParams  []string
	AllowEmptyParams      map[string]bool
	AllowReservedParams   map[string]bool
	FormTupleParams       map[string]bool
	ArrayQueryParams      map[string]bool
	PipeQueryParams       map[string]bool
	SpaceQueryParams      map[string]bool
	HeaderConstraints     map[string]*HeaderParamConstraint
}

// ExtractOperationParameters parses aliases, cookies, types, and parameter defaults from OpenAPI parameters.
func ExtractOperationParameters(params openapi3.Parameters) ExtractedParams {
	ep := ExtractedParams{
		Aliases:               make(map[string]string),
		CookieConstraints:     make(map[string]*HeaderParamConstraint),
		PathParamTypes:        make(map[string]string),
		PathParamFormats:      make(map[string]string),
		PathParamItemsTypes:   make(map[string]string),
		QueryParamConstraints: make(map[string]*HeaderParamConstraint),
		DefaultQueryParams:    make(map[string]string),
		DefaultHeaders:        make(map[string]string),
		AllowEmptyParams:      make(map[string]bool),
		AllowReservedParams:   make(map[string]bool),
		FormTupleParams:       make(map[string]bool),
		ArrayQueryParams:      make(map[string]bool),
		PipeQueryParams:       make(map[string]bool),
		SpaceQueryParams:      make(map[string]bool),
		HeaderConstraints:     make(map[string]*HeaderParamConstraint),
	}
	for _, pRef := range params {
		if pRef == nil || pRef.Value == nil {
			continue
		}
		p := pRef.Value
		if p.In == "query" {
			ep.QueryParams = append(ep.QueryParams, p.Name)
			if p.AllowEmptyValue {
				ep.AllowEmptyParams[p.Name] = true
			}
			if p.AllowReserved {
				ep.AllowReservedParams[p.Name] = true
			}
			if p.Style == "pipeDelimited" {
				ep.PipeQueryParams[p.Name] = true
			} else if p.Style == "spaceDelimited" {
				ep.SpaceQueryParams[p.Name] = true
			}
			if p.Schema != nil && p.Schema.Value != nil {
				if p.Schema.Value.Type == "array" {
					ep.ArrayQueryParams[p.Name] = true
				}
				if p.Schema.Value.Type == "object" {
					if (p.Style == "form" || p.Style == "") && (p.Explode != nil && !*p.Explode) {
						ep.FormTupleParams[p.Name] = true
					}
				}
				var qEnums []string
				for _, ev := range p.Schema.Value.Enum {
					qEnums = append(qEnums, fmt.Sprint(ev))
				}
				constraint := buildParamConstraint(p.Name, p.Schema.Value, p.Required, p.Style, p.Explode)
				constraint.Enum = qEnums
				ep.QueryParamConstraints[p.Name] = constraint
				if p.Schema.Value.Type == "object" || len(p.Schema.Value.Properties) > 0 {
					extractDeepObjectLeafConstraints(ep.QueryParamConstraints, p.Name, p.Schema.Value, 0)
				}
			}
		}
		if p.Deprecated {
			switch p.In {
			case "query":
				ep.DeprecatedParams = append(ep.DeprecatedParams, p.Name)
			case "header":
				ep.DeprecatedHeaders = append(ep.DeprecatedHeaders, p.Name)
			case "path":
				ep.DeprecatedPathParams = append(ep.DeprecatedPathParams, p.Name)
			}
		}
		if p.In == "header" && p.Schema != nil && p.Schema.Value != nil {
			var enumVals []string
			for _, ev := range p.Schema.Value.Enum {
				enumVals = append(enumVals, fmt.Sprint(ev))
			}
			ep.HeaderConstraints[p.Name] = &HeaderParamConstraint{
				Name:     p.Name,
				Type:     p.Schema.Value.Type,
				Format:   p.Schema.Value.Format,
				Enum:     enumVals,
				Required: p.Required,
			}
		}
		if p.In == "path" && p.Schema != nil && p.Schema.Value != nil {
			ep.PathParamTypes[p.Name] = p.Schema.Value.Type
			if p.Schema.Value.Format != "" {
				ep.PathParamFormats[p.Name] = p.Schema.Value.Format
			}
			if p.Schema.Value.Type == "array" && p.Schema.Value.Items != nil && p.Schema.Value.Items.Value != nil {
				ep.PathParamItemsTypes[p.Name] = p.Schema.Value.Items.Value.Type
			}
		}
		if p.In == "cookie" {
			if p.Required {
				ep.RequiredCookies = append(ep.RequiredCookies, p.Name)
			}
			if p.Schema != nil && p.Schema.Value != nil {
				ep.CookieConstraints[p.Name] = buildParamConstraint(p.Name, p.Schema.Value, p.Required, p.Style, p.Explode)
			}
		}
		if raw, ok := p.Extensions["x-aliases"]; ok {
			for _, alias := range parseStringSlice(raw) {
				ep.Aliases[alias] = p.Name
			}
		}
		if p.Schema != nil && p.Schema.Value != nil && p.Schema.Value.Default != nil {
			defVal := fmt.Sprintf("%v", p.Schema.Value.Default)
			if p.In == "query" {
				ep.DefaultQueryParams[p.Name] = defVal
			} else if p.In == "header" {
				ep.DefaultHeaders[p.Name] = defVal
			}
		}
	}
	return ep
}

// ExtractRequiredFileProps extracts required multipart file property names.
func ExtractRequiredFileProps(reqBody *openapi3.RequestBodyRef) []string {
	if reqBody == nil || reqBody.Value == nil {
		return nil
	}
	var res []string
	if mp, ok := reqBody.Value.Content["multipart/form-data"]; ok && mp.Schema != nil && mp.Schema.Value != nil {
		for _, reqField := range mp.Schema.Value.Required {
			if propRef, exists := mp.Schema.Value.Properties[reqField]; exists && propRef != nil && propRef.Value != nil {
				if propRef.Value.Format == "binary" {
					res = append(res, reqField)
				}
			}
		}
	}
	return res
}

// ExtractMultipartEncodingContentTypes extracts encoding[part].contentType rules for multipart/form-data (RFC 6.180).
func ExtractMultipartEncodingContentTypes(reqBody *openapi3.RequestBodyRef) map[string]string {
	if reqBody == nil || reqBody.Value == nil {
		return nil
	}
	res := make(map[string]string)
	if mp, ok := reqBody.Value.Content["multipart/form-data"]; ok && mp.Encoding != nil {
		for part, enc := range mp.Encoding {
			if enc != nil && enc.ContentType != "" {
				res[part] = enc.ContentType
			}
		}
	}
	if len(res) == 0 {
		return nil
	}
	return res
}

// ExtractSunsetHeader parses x-sunset extension into an RFC 1123 HTTP-date string.
func ExtractSunsetHeader(extensions map[string]any) string {
	if extensions == nil {
		return ""
	}
	raw, ok := extensions["x-sunset"]
	if !ok || raw == nil {
		return ""
	}
	s := strings.TrimSpace(strings.Trim(fmt.Sprint(raw), "\""))
	for _, layout := range []string{time.RFC3339, "2006-01-02", time.RFC1123, time.RFC1123Z, time.RFC850, time.ANSIC} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(http.TimeFormat)
		}
	}
	return ""
}

func resolveSoftDelete(p RouteParams) bool {
	if p.ReqSchema != nil && p.ReqSchema.SoftDelete {
		return true
	}
	if p.SchemaRef != nil && p.SchemaRef.SoftDelete {
		return true
	}
	return false
}

func resolvePrimaryKeyField(p RouteParams) string {
	if p.ReqSchema != nil && p.ReqSchema.PrimaryKeyField != "" {
		return p.ReqSchema.PrimaryKeyField
	}
	if p.SchemaRef != nil && p.SchemaRef.PrimaryKeyField != "" {
		return p.SchemaRef.PrimaryKeyField
	}
	return ""
}

// ExtractDefaultBodyProps extracts property default values from a request body schema.
func ExtractDefaultBodyProps(schema *NormalizedSchema) map[string]any {
	if schema == nil {
		return nil
	}
	defaults := make(map[string]any)
	for k, prop := range schema.Properties {
		if prop != nil && prop.Default != nil {
			defaults[k] = prop.Default
		}
	}
	for _, child := range schema.AllOf {
		for k, prop := range child.Properties {
			if prop != nil && prop.Default != nil {
				defaults[k] = prop.Default
			}
		}
	}
	if len(defaults) == 0 {
		return nil
	}
	return defaults
}
