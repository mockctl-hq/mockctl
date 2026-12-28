package generator

import (
	"time"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

// RuntimeDefinition is the structured blueprint containing compiled routes,
// methods, and response templates. It is strictly read-only after generation.
type RuntimeDefinition struct {
	Endpoints  map[string]EndpointHandler
	Webhooks   map[string]spec.SchemaValidator
	OAuthFlows []spec.OAuthFlowMeta
}

// EndpointHandler specifies the routing and response constraints for a specific mock route.
type EndpointHandler struct {
	Method                    string
	Path                      string
	OperationID               string
	Summary                   string
	ServiceName               string
	MockDelay                 time.Duration
	MockStatus                int
	MockExample               string
	Tags                      []string
	Callbacks                 []string
	CallbackSpecs             []spec.CallbackSpec
	RequestContentTypes       []string
	PathParams                []string        // e.g., ["id"] for /users/{id}
	QueryParams               []string        // Expected query parameters
	ArrayQueryParams          map[string]bool // Expected array query parameters (RFC 6.209)
	PipeQueryParams           map[string]bool // Query params with style: pipeDelimited
	SpaceQueryParams          map[string]bool // Query params with style: spaceDelimited
	QueryParamConstraints     map[string]*spec.HeaderParamConstraint
	RequestValidator          spec.SchemaValidator     // OpenAPI schema validator for request payloads
	Responses                 map[int]ResponseTemplate // Maps HTTP status (e.g. 200, 404) to its template
	DefaultResponse           *ResponseTemplate        // OpenAPI responses.default fallback template (Section 6.12)
	UniqueTogether            [][]string               // Compound uniqueness tuples from x-unique-together
	UniqueFields              []string                 // Single-field uniqueness constraints from x-unique: true
	Security                  []map[string][]string    // Security requirement conjunctions (AND) and disjunctions (OR)
	SecuritySchemes           map[string]string        // Scheme name -> normalized scheme type
	ParameterAliases          map[string]string        // Query parameter aliases -> canonical names
	RequiredCookies           []string                 // Cookies required by contract
	CookieConstraints         map[string]*spec.HeaderParamConstraint
	PathParamTypes            map[string]string                      // Path parameter schema types (e.g. petId -> integer)
	PathParamFormats          map[string]string                      // Path parameter schema formats (e.g. id -> uuid/email)
	PathParamItemsTypes       map[string]string                      // Array path parameter item types (e.g. ids -> integer)
	RequiredFileProps         []string                               // Required file part names for multipart/form-data
	OptionalFileProps         []string                               // Optional format:binary part names for multipart/form-data
	MultipartPartContentTypes map[string]string                      // Allowed MIME types per part (RFC 6.180)
	DefaultQueryParams        map[string]string                      // OpenAPI query parameter default values
	DefaultHeaders            map[string]string                      // OpenAPI header default values
	DefaultBodyProps          map[string]any                         // Request body schema property default values (RFC 6.187)
	DeprecatedProps           []string                               // Names of properties marked deprecated: true
	ReadOnlyProps             map[string]bool                        // Properties marked readOnly: true (forbidden in request bodies)
	WriteOnlyProps            map[string]bool                        // Properties marked writeOnly: true (forbidden in responses)
	WriteOnlySchema           *spec.NormalizedSchema                 // Root schema tree for deep recursive writeOnly stripping
	RequestBodySchema         *spec.NormalizedSchema                 // Root requestBody normalized schema for branch-aware unevaluated checks
	NonNullableProps          map[string]bool                        // Properties that strictly reject null
	ConstProps                map[string]any                         // Properties with OpenAPI 3.1 const constraints
	DeprecatedParams          []string                               // Query parameters marked deprecated: true
	DeprecatedHeaders         []string                               // Headers marked deprecated: true
	DeprecatedPathParams      []string                               // Path parameters marked deprecated: true
	AllowEmptyParams          map[string]bool                        // Query parameters with allowEmptyValue: true
	AllowReservedParams       map[string]bool                        // Query parameters with allowReserved: true
	FormTupleParams           map[string]bool                        // Query parameters with style: form, explode: false for objects
	DependentRequired         map[string][]string                    // OpenAPI 3.1 dependentRequired map
	DependentSchemas          map[string]spec.SchemaValidator        // OpenAPI 3.1 dependentSchemas map
	ContentEncodings          map[string]string                      // Property -> contentEncoding (e.g. base64)
	ContentMediaTypes         map[string]string                      // Property -> contentMediaType (e.g. application/json)
	ContentSchemas            map[string]spec.SchemaValidator        // Property -> contentSchema validator
	PrefixItems               map[string][]spec.PrefixItem           // Property -> prefixItems positional tuple constraints
	RootPrefixItems           []spec.PrefixItem                      // Root-level array prefixItems constraints
	Conditional               *spec.ConditionalSchema                // OpenAPI 3.1 if/then/else conditional schema
	UnevaluatedProperties     *bool                                  // OpenAPI 3.1 unevaluatedProperties: false
	UnevaluatedItems          *bool                                  // OpenAPI 3.1 unevaluatedItems: false
	PatternProperties         map[string]*spec.NormalizedSchema      // OpenAPI 3.1 patternProperties regexes
	DeclaredProperties        map[string]bool                        // Set of declared properties across schemas
	PropertyNames             *spec.PropertyNamesConstraint          // OpenAPI 3.1 propertyNames constraint
	Contains                  map[string]*spec.ContainsConstraint    // Property -> contains constraint
	RootContains              *spec.ContainsConstraint               // Root-level array contains constraint
	DeprecatedOperation       bool                                   // Operation has deprecated: true
	SunsetHeader              string                                 // RFC 8594 Sunset date header
	AvailableExamples         []string                               // Available named examples
	ResponseLinks             []spec.ResponseLink                    // OpenAPI 3.0/3.1 Link declarations
	DiscriminatorProperty     string                                 // OpenAPI discriminator property name
	DiscriminatorMapping      map[string]string                      // Explicit discriminator variant mapping
	DiscriminatorVariants     []string                               // Declared discriminator variant values
	DiscriminatorSchemas      map[string]spec.SchemaValidator        // Variant key -> schema validator
	HeaderConstraints         map[string]*spec.HeaderParamConstraint // in: header parameter schema constraints
	PrimaryKeyField           string                                 // Declared primary key field name (RFC 6.218)
	PrimaryKeyType            string                                 // Schema type for primary key property (integer vs string)
	SoftDelete                bool                                   // Enable native soft-delete lifecycle (RFC 6.232)
	EnumMappings              map[string]*spec.EnumMapping           // Rich enum mappings from x-enum-varnames (RFC 6.243)
	RateLimit                 float64                                // Per-operation x-rate-limit RPS
	RateLimitBurst            int                                    // Per-operation x-rate-limit-burst capacity
	WebhookFormat             string                                 // Per-operation x-webhook-format profile
	TTL                       time.Duration                          // Per-operation x-ttl record expiration
	SuppressHeaders           []string                               // Per-operation x-suppress-headers list
	DeletePolicy              string                                 // Schema x-on-delete / onDelete policy
	UpdatePolicy              string                                 // Schema x-on-update / onUpdate policy
	ForeignKeys               map[string]string                      // Field -> referenced parent collection (x-foreign-key)
}

// ResponseTemplate holds the payload structure and custom headers for a specific HTTP status.
type ResponseTemplate struct {
	Headers        map[string]string
	Body           any
	IsOverride     bool
	Examples       map[string]any
	ExamplesList   []any
	MimeExamples   map[string]map[string]any
	MimeBodies     map[string]any
	Variants       map[string]any
	VariantList    []any
	ResponseSchema *spec.NormalizedSchema
}
