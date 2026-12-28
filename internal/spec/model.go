package spec

import (
	"context"
	"time"
)

// SpecModel is the strictly read-only schema tree.
type SpecModel struct {
	Title      string
	Version    string
	Routes     []RouteDef
	Webhooks   map[string]SchemaValidator // OpenAPI 3.1 root webhooks requestBody validators
	OAuthFlows []OAuthFlowMeta            // Mirrored OpenAPI OAuth2 token/introspection metadata
}

// OAuthFlowMeta holds mirrored OAuth2 endpoints and declared scopes from components.securitySchemes.
type OAuthFlowMeta struct {
	TokenURL         string   `json:"tokenUrl,omitempty"`
	IntrospectionURL string   `json:"introspectionUrl,omitempty"`
	Scopes           []string `json:"scopes,omitempty"`
}

// SchemaValidator validates JSON payloads against an OpenAPI schema.
type SchemaValidator interface {
	ValidateJSON(data []byte) error
}

type RouteDef struct {
	Method                    string
	Path                      string
	Status                    int
	ContentType               string
	Headers                   map[string]string
	OperationID               string
	Summary                   string
	ServiceName               string
	MockDelay                 time.Duration
	MockStatus                int
	MockExample               string
	Tags                      []string
	Callbacks                 []string
	CallbackSpecs             []CallbackSpec
	RequestContentTypes       []string
	SchemaRef                 any // Normalized schema representation
	RequestBodySchema         *NormalizedSchema
	RequestValidator          SchemaValidator
	Security                  []map[string][]string
	SecuritySchemes           map[string]string // schemeName -> "bearer" | "basic" | "oauth2" | "openIdConnect" | "apiKey:<in>:<param>"
	ParameterAliases          map[string]string
	RequiredCookies           []string
	CookieConstraints         map[string]*HeaderParamConstraint
	PathParamTypes            map[string]string
	PathParamFormats          map[string]string
	PathParamItemsTypes       map[string]string
	QueryParams               []string
	QueryParamConstraints     map[string]*HeaderParamConstraint
	RequiredFileProps         []string
	OptionalFileProps         []string
	MultipartPartContentTypes map[string]string
	DefaultQueryParams        map[string]string
	DefaultHeaders            map[string]string
	DefaultBodyProps          map[string]any
	DeprecatedParams          []string
	DeprecatedHeaders         []string
	DeprecatedPathParams      []string
	AllowEmptyParams          map[string]bool
	AllowReservedParams       map[string]bool
	FormTupleParams           map[string]bool
	ArrayQueryParams          map[string]bool
	PipeQueryParams           map[string]bool
	SpaceQueryParams          map[string]bool
	DeprecatedOperation       bool
	SunsetHeader              string
	Examples                  map[string]any
	ExamplesList              []any
	MimeExamples              map[string]map[string]any
	MimeSchemas               map[string]any
	ResponseLinks             []ResponseLink
	HeaderConstraints         map[string]*HeaderParamConstraint
	PrimaryKeyField           string
	SoftDelete                bool
	EnumMappings              map[string]*EnumMapping
	RateLimit                 float64
	RateLimitBurst            int
	WebhookFormat             string
	TTL                       time.Duration
	SuppressHeaders           []string
	DeletePolicy              string
	UpdatePolicy              string
	ForeignKeys               map[string]string
}

// EnumMapping models symbolic-to-primitive mapping for x-enum-varnames / x-enum-descriptions (RFC 6.243).
type EnumMapping struct {
	NameToValue   map[string]any    `json:"nameToValue"`
	ValueToName   map[string]string `json:"valueToName"`
	Descriptions  map[string]string `json:"descriptions"`
	AllowedNames  []string          `json:"allowedNames"`
	AllowedValues []any             `json:"allowedValues"`
}

// CallbackSpec holds normalized OpenAPI operation callback details for runtime dispatch (RFC 6.118).
type CallbackSpec struct {
	Name          string            `json:"name"`
	Expression    string            `json:"expression"`
	Method        string            `json:"method"`
	PayloadSchema *NormalizedSchema `json:"-"`
	Example       any               `json:"example,omitempty"`
}

// HeaderParamConstraint captures OpenAPI in: header schema validation rules (RFC 6.147).
type HeaderParamConstraint struct {
	Name                  string
	Type                  string
	Format                string
	Enum                  []string
	Required              bool
	Style                 string
	Explode               *bool
	ItemsType             string
	ItemsFormat           string
	ItemsEnum             []string
	MinItems              uint64
	MaxItems              *uint64
	AllowedChildren       map[string]bool
	RejectUnknownChildren bool
}

// ResponseLink describes an OpenAPI 3.0/3.1 link to another operation.
type ResponseLink struct {
	Rel         string
	OperationID string
	TargetURL   string
	Parameters  map[string]string
}

// PrefixItem represents an OpenAPI 3.1 prefixItems positional tuple constraint.
type PrefixItem struct {
	Type    string   `json:"type"`
	Minimum *float64 `json:"minimum,omitempty"`
	Maximum *float64 `json:"maximum,omitempty"`
}

// ConditionalSchema represents OpenAPI 3.1 if/then/else conditional schema constraints.
type ConditionalSchema struct {
	IfCondition    map[string]any
	ThenRequired   []string
	ElseRequired   []string
	IfProperties   []string
	ThenProperties []string
	ElseProperties []string
	IfValidator    SchemaValidator
	ThenValidator  SchemaValidator
	ElseValidator  SchemaValidator
}

// XMLMeta captures OpenAPI Schema.xml serialization metadata (RFC 6.105).
type XMLMeta struct {
	Name      string `json:"name,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
	Attribute bool   `json:"attribute,omitempty"`
	Wrapped   bool   `json:"wrapped,omitempty"`
}

// PropertyNamesConstraint represents OpenAPI 3.1 propertyNames constraints on object keys.
type PropertyNamesConstraint struct {
	Pattern   string `json:"pattern,omitempty"`
	MinLength int    `json:"minLength,omitempty"`
	MaxLength int    `json:"maxLength,omitempty"`
}

// ContainsConstraint represents OpenAPI 3.1 contains/minContains/maxContains constraints on arrays.
type ContainsConstraint struct {
	Type        string   `json:"type,omitempty"`
	Const       any      `json:"const,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
	Required    []string `json:"required,omitempty"`
	MinContains *int     `json:"minContains,omitempty"`
	MaxContains *int     `json:"maxContains,omitempty"`
}

// NormalizedSchema translates kin-openapi AST into safe Go structs
type NormalizedSchema struct {
	Title                 string
	Type                  string
	Format                string
	Pattern               string
	Properties            map[string]*NormalizedSchema
	Items                 *NormalizedSchema
	PrefixItems           []PrefixItem
	Required              []string
	Enum                  []any
	Const                 any // OpenAPI 3.1 const value
	DependentRequired     map[string][]string
	DependentSchemas      map[string]SchemaValidator
	ContentEncoding       string
	ContentMediaType      string
	ContentSchema         SchemaValidator
	ContentSchemaNorm     *NormalizedSchema
	XML                   *XMLMeta
	PropertyNames         *PropertyNamesConstraint
	Contains              *ContainsConstraint
	Conditional           *ConditionalSchema
	UnevaluatedProperties *bool
	UnevaluatedItems      *bool
	PatternProperties     map[string]*NormalizedSchema
	Example               any // Priority 1 for Data Generation
	ExamplesList          []any
	Default               any // Priority 2 for Data Generation
	Min                   *float64
	Max                   *float64
	ExclusiveMin          bool
	ExclusiveMax          bool
	MultipleOf            *float64
	MinLength             uint64
	MaxLength             *uint64
	MinItems              uint64
	MaxItems              *uint64
	UniqueItems           bool
	Nullable              bool
	Deprecated            bool
	ReadOnly              bool
	WriteOnly             bool
	Unique                bool
	AllOf                 []*NormalizedSchema
	OneOf                 []*NormalizedSchema
	AnyOf                 []*NormalizedSchema
	UniqueTogether        [][]string // Tuples declared via x-unique-together
	DiscriminatorProperty string
	DiscriminatorMapping  map[string]string
	DiscriminatorFallback string
	DiscriminatorVariants []string
	DiscriminatorSchemas  map[string]SchemaValidator
	SelfValidator         SchemaValidator
	Aliases               []string
	PrimaryKeyField       string
	XFaker                string
	SoftDelete            bool
	ForeignKey            string
	DeletePolicy          string
	UpdatePolicy          string
	EnumVarNames          []string
	EnumDescriptions      []string
}

type SpecParser interface {
	ParseFile(ctx context.Context, path string) (*SpecModel, error)
}

type RouteExtractor interface {
	// Iterates over the parsed model to yield clean route definitions
	ExtractRoutes(model *SpecModel) ([]RouteDef, error)
}
