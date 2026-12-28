package spec

import (
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

// RouteParams groups shared route definition metadata.
type RouteParams struct {
	Method              string
	Path                string
	Status              int
	ContentType         string
	Headers             map[string]string
	OperationID         string
	Summary             string
	Tags                []string
	Callbacks           []string
	CallbackSpecs       []CallbackSpec
	RequestContentTypes []string
	SchemaRef           *NormalizedSchema
	ReqSchema           *NormalizedSchema
	Validator           SchemaValidator
	Security            []map[string][]string
	SecuritySchemes     map[string]string
	Extracted           ExtractedParams
	ReqFiles            []string
	OptFiles            []string
	PartContentTypes    map[string]string
	DepOp               bool
	SunsetH             string
	MockDelay           time.Duration
	MockStatus          int
	MockExample         string
	Examples            map[string]any
	MimeExamples        map[string]map[string]any
	MimeSchemas         map[string]any
	Links               []ResponseLink
	EnumMappings        map[string]*EnumMapping
	Extra               OperationExtraExtensions
}

// BuildRouteDef constructs a complete RouteDef from RouteParams.
func BuildRouteDef(p RouteParams) RouteDef {
	var sRef any
	if p.SchemaRef != nil {
		sRef = p.SchemaRef
	}
	var examplesList []any
	if p.SchemaRef != nil && len(p.SchemaRef.ExamplesList) > 0 {
		examplesList = p.SchemaRef.ExamplesList
	}
	deletePolicy, foreignKeys := ExtractSchemaRelationalMeta(p.ReqSchema, p.SchemaRef)
	return RouteDef{
		Method:                    p.Method,
		Path:                      p.Path,
		Status:                    p.Status,
		ContentType:               p.ContentType,
		Headers:                   p.Headers,
		OperationID:               p.OperationID,
		Summary:                   p.Summary,
		Tags:                      p.Tags,
		Callbacks:                 p.Callbacks,
		CallbackSpecs:             p.CallbackSpecs,
		RequestContentTypes:       p.RequestContentTypes,
		SchemaRef:                 sRef,
		RequestBodySchema:         p.ReqSchema,
		RequestValidator:          p.Validator,
		Security:                  p.Security,
		SecuritySchemes:           p.SecuritySchemes,
		ParameterAliases:          p.Extracted.Aliases,
		RequiredCookies:           p.Extracted.RequiredCookies,
		CookieConstraints:         p.Extracted.CookieConstraints,
		PathParamTypes:            p.Extracted.PathParamTypes,
		PathParamFormats:          p.Extracted.PathParamFormats,
		PathParamItemsTypes:       p.Extracted.PathParamItemsTypes,
		QueryParams:               p.Extracted.QueryParams,
		QueryParamConstraints:     p.Extracted.QueryParamConstraints,
		DefaultQueryParams:        p.Extracted.DefaultQueryParams,
		DefaultHeaders:            p.Extracted.DefaultHeaders,
		DefaultBodyProps:          ExtractDefaultBodyProps(p.ReqSchema),
		RequiredFileProps:         p.ReqFiles,
		OptionalFileProps:         p.OptFiles,
		MultipartPartContentTypes: p.PartContentTypes,
		DeprecatedParams:          p.Extracted.DeprecatedParams,
		DeprecatedHeaders:         p.Extracted.DeprecatedHeaders,
		DeprecatedPathParams:      p.Extracted.DeprecatedPathParams,
		AllowEmptyParams:          p.Extracted.AllowEmptyParams,
		AllowReservedParams:       p.Extracted.AllowReservedParams,
		FormTupleParams:           p.Extracted.FormTupleParams,
		ArrayQueryParams:          p.Extracted.ArrayQueryParams,
		PipeQueryParams:           p.Extracted.PipeQueryParams,
		SpaceQueryParams:          p.Extracted.SpaceQueryParams,
		DeprecatedOperation:       p.DepOp,
		SunsetHeader:              p.SunsetH,
		MockDelay:                 p.MockDelay,
		MockStatus:                p.MockStatus,
		MockExample:               p.MockExample,
		Examples:                  p.Examples,
		ExamplesList:              examplesList,
		MimeExamples:              p.MimeExamples,
		MimeSchemas:               p.MimeSchemas,
		ResponseLinks:             p.Links,
		HeaderConstraints:         p.Extracted.HeaderConstraints,
		PrimaryKeyField:           resolvePrimaryKeyField(p),
		SoftDelete:                resolveSoftDelete(p),
		EnumMappings:              p.EnumMappings,
		RateLimit:                 p.Extra.RateLimit,
		RateLimitBurst:            p.Extra.RateLimitBurst,
		WebhookFormat:             p.Extra.WebhookFormat,
		TTL:                       p.Extra.TTL,
		SuppressHeaders:           p.Extra.SuppressHeaders,
		DeletePolicy:              deletePolicy,
		UpdatePolicy:              ExtractSchemaUpdatePolicy(p.ReqSchema, p.SchemaRef),
		ForeignKeys:               foreignKeys,
	}
}

func extractOperationRequestBody(rb *openapi3.RequestBodyRef) (*NormalizedSchema, SchemaValidator, map[string]*EnumMapping) {
	if rb == nil || rb.Value == nil {
		return nil, nil, nil
	}
	reqBody := rb.Value
	isRequired := reqBody.Required
	var targetSchemaRef *openapi3.SchemaRef
	if mediaType, ok := reqBody.Content["application/json"]; ok {
		targetSchemaRef = mediaType.Schema
	} else if mediaType, ok := reqBody.Content["multipart/form-data"]; ok {
		targetSchemaRef = mediaType.Schema
	} else {
		for _, mediaType := range reqBody.Content {
			targetSchemaRef = mediaType.Schema
			break
		}
	}
	// If multipart is declared alongside JSON, merge readOnly flags from multipart schema too.
	if mp, ok := reqBody.Content["multipart/form-data"]; ok && mp.Schema != nil && mp.Schema.Value != nil && targetSchemaRef != nil && targetSchemaRef != mp.Schema && targetSchemaRef.Value != nil {
		for k, prop := range mp.Schema.Value.Properties {
			if prop != nil && prop.Value != nil && prop.Value.ReadOnly {
				if targetSchemaRef.Value.Properties == nil {
					targetSchemaRef.Value.Properties = make(map[string]*openapi3.SchemaRef)
				}
				if existing, exists := targetSchemaRef.Value.Properties[k]; !exists || existing == nil || existing.Value == nil {
					targetSchemaRef.Value.Properties[k] = prop
				} else if !existing.Value.ReadOnly {
					copied := *existing.Value
					copied.ReadOnly = true
					targetSchemaRef.Value.Properties[k] = &openapi3.SchemaRef{Value: &copied}
				}
			}
		}
	}
	if targetSchemaRef != nil && targetSchemaRef.Value != nil {
		visited := make(map[string]bool)
		var reqSchema *NormalizedSchema
		if norm, err := normalizeSchema(targetSchemaRef, visited, 0); err == nil {
			reqSchema = norm
		}
		return reqSchema, newKinSchemaValidator(targetSchemaRef.Value, isRequired), ExtractEnumMappings(targetSchemaRef.Value)
	}
	if isRequired {
		return nil, newKinSchemaValidator(nil, true), nil
	}
	return nil, nil, nil
}

func extractOperationSecurity(op *openapi3.Operation, doc *openapi3.Swagger) []map[string][]string {
	var rawReqs openapi3.SecurityRequirements
	if op.Security != nil {
		rawReqs = *op.Security
	} else if doc.Security != nil {
		rawReqs = doc.Security
	}
	var out []map[string][]string
	for _, secReq := range rawReqs {
		m := make(map[string][]string, len(secReq))
		for k, v := range secReq {
			m[k] = v
		}
		out = append(out, m)
	}
	return out
}

func extractSecuritySchemeTypes(doc *openapi3.Swagger) map[string]string {
	if doc == nil || len(doc.Components.SecuritySchemes) == 0 {
		return nil
	}
	out := make(map[string]string, len(doc.Components.SecuritySchemes))
	for name, ref := range doc.Components.SecuritySchemes {
		if ref == nil || ref.Value == nil {
			continue
		}
		ss := ref.Value
		t := strings.ToLower(ss.Type)
		switch t {
		case "http":
			if strings.EqualFold(ss.Scheme, "basic") {
				out[name] = "basic"
			} else {
				out[name] = "bearer"
			}
		case "oauth2":
			out[name] = "oauth2"
		case "openidconnect":
			out[name] = "openIdConnect"
		case "apikey":
			out[name] = "apiKey:" + strings.ToLower(ss.In) + ":" + ss.Name
		default:
			out[name] = ss.Type
		}
	}
	return out
}
