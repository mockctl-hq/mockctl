package project

// ResponseTemplate defines the expected output for a specific mock request.
type ResponseTemplate struct {
	Headers map[string]string
	Body    any
}

// CallbackSpec holds resolved OpenAPI callback metadata for runtime webhook dispatch.
type CallbackSpec struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
	Method     string `json:"method"`
	Payload    any    `json:"-"`
}

// EndpointHandler defines a single route and its available responses.
type EndpointHandler struct {
	Method              string
	Path                string
	PathParams          []string
	QueryParams         map[string]string
	Responses           map[int]ResponseTemplate // Keyed by HTTP Status Code
	OperationID         string
	Summary             string
	Callbacks           []string
	CallbackSpecs       []CallbackSpec `json:"-"`
	PrimaryKeyField     string
	Tags                []string
	ServiceName         string
	WebhookFormat       string
	ForeignKeys         map[string]string
	DeprecatedOperation bool
}
