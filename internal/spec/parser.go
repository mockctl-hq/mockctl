package spec

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

const maxFileSize = 50 * 1024 * 1024 // 50MB

// ReservedAdminNamespace is the Mock:ctl administrative prefix (PKS-027 §1).
// User specs must never define routes inside it.
const ReservedAdminNamespace = "/__mockctl/"

// IsReservedAdminPath reports whether path collides with the reserved
// Mock:ctl admin namespace (`/__mockctl` itself or anything under it).
func IsReservedAdminPath(path string) bool {
	return path == "/__mockctl" || strings.HasPrefix(path, ReservedAdminNamespace)
}

type OpenAPIParser struct{}

func NewOpenAPIParser() *OpenAPIParser {
	return &OpenAPIParser{}
}

func (p *OpenAPIParser) ParseFile(ctx context.Context, path string) (*SpecModel, error) {
	cleanPath := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(cleanPath); err == nil {
		cleanPath = resolved
	}
	// Security: YAML Bomb Protection
	info, err := os.Stat(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat openapi file: %w", err)
	}
	if info.Size() > maxFileSize {
		return nil, fmt.Errorf("openapi file exceeds maximum allowed size of 50MB")
	}

	data, err := os.ReadFile(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}
	return p.ParseData(ctx, data)
}

func (p *OpenAPIParser) ParseData(ctx context.Context, data []byte) (*SpecModel, error) {
	// Formats must be registered before kin-openapi validates the document
	// (regression found by the manual suite: deferred registration in the
	// validator ctor ran too late for `format: uuid` parameters).
	registerKinStringFormats()
	rawWebhooks := ExtractWebhooksFromBytes(data)
	data = PreprocessOpenAPI(data)
	// Security: SSRF & LFI Prevention
	loader := openapi3.NewSwaggerLoader()
	loader.IsExternalRefsAllowed = false

	doc, err := loader.LoadSwaggerFromData(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse openapi data: %w", err)
	}

	model, err := p.ParseDoc(ctx, doc)
	if err != nil {
		return nil, err
	}
	model.Webhooks = rawWebhooks
	return model, nil
}

// ParseDoc builds a SpecModel from an already loaded and validated openapi3.Swagger document.
func (p *OpenAPIParser) ParseDoc(ctx context.Context, doc *openapi3.Swagger) (*SpecModel, error) {
	registerKinStringFormats()
	if doc == nil {
		return nil, fmt.Errorf("nil openapi specification document")
	}

	// Validate the document
	if err := doc.Validate(ctx); err != nil {
		return nil, fmt.Errorf("invalid openapi specification: %w", err)
	}

	model := &SpecModel{
		Title:   "",
		Version: "",
	}
	if doc.Info != nil {
		model.Title = doc.Info.Title
		model.Version = doc.Info.Version
	}

	// Extract base path from global servers
	globalBasePath := ""
	if len(doc.Servers) > 0 {
		globalBasePath = extractBasePath(doc.Servers[0].URL)
	}

	// Extract Routes
	routes, err := p.extractRoutesFromDoc(doc, globalBasePath)
	if err != nil {
		return nil, err
	}
	model.Routes = routes
	model.OAuthFlows = ExtractOAuthFlowMetadata(doc)

	return model, nil
}

func (p *OpenAPIParser) ExtractRoutes(model *SpecModel) ([]RouteDef, error) {
	return model.Routes, nil
}

func (p *OpenAPIParser) extractRoutesFromDoc(doc *openapi3.Swagger, globalBasePath string) ([]RouteDef, error) {
	var routes []RouteDef
	pathDeletePolicies := make(map[string]string)
	opIDMap := BuildOperationIDMap(doc, globalBasePath)
	secSchemes := extractSecuritySchemeTypes(doc)

	for path, pathItem := range doc.Paths {
		if pathItem == nil {
			continue
		}
		// PKS-027 §1: the /__mockctl/ namespace is reserved for the Admin API.
		// A user spec route inside it must be rejected at load/startup time so
		// mock routes can never shadow (or be shadowed by) admin endpoints.
		if IsReservedAdminPath(path) {
			return nil, fmt.Errorf("route %q uses the reserved Mock:ctl admin namespace (%s) and cannot be mocked", path, ReservedAdminNamespace)
		}
		// Operation-level base path overrides global
		basePath := globalBasePath
		if len(pathItem.Servers) > 0 {
			basePath = extractBasePath(pathItem.Servers[0].URL)
		}
		if policy := ExtractDeletePolicy(pathItem.Extensions); policy != "" {
			pathDeletePolicies[basePath+path] = policy
		}

		for method, operation := range pathItem.Operations() {
			if operation == nil {
				continue
			}
			fullPath := basePath + path
			if operation.Servers != nil && len(*operation.Servers) > 0 {
				fullPath = extractBasePath((*operation.Servers)[0].URL) + path
			}
			// A server base path can also push a route into the reserved
			// namespace (e.g. basePath "/__mockctl" + path "/users").
			if IsReservedAdminPath(fullPath) {
				return nil, fmt.Errorf("route %q uses the reserved Mock:ctl admin namespace (%s) and cannot be mocked", fullPath, ReservedAdminNamespace)
			}

			reqSchema, reqValidator, enumMappings := extractOperationRequestBody(operation.RequestBody)
			reqFileProps := ExtractRequiredFileProps(operation.RequestBody)
			optFileProps := ExtractOptionalBinaryFileProps(operation.RequestBody)
			reqContentTypes := ExtractRequestContentTypes(operation.RequestBody)
			partContentTypes := ExtractMultipartEncodingContentTypes(operation.RequestBody)
			callbacks := ExtractCallbacksFromExtensions(operation.Extensions)
			callbackSpecs := ExtractCallbackSpecs(operation.Extensions, doc)
			opSecurity := extractOperationSecurity(operation, doc)

			// Path-item parameters are shared by every operation on the path;
			// operation-level parameters override them on name/in collisions.
			allParams := make([]*openapi3.ParameterRef, 0, len(pathItem.Parameters)+len(operation.Parameters))
			allParams = append(allParams, pathItem.Parameters...)
			allParams = append(allParams, operation.Parameters...)

			// Extract Query Parameter Aliases, Cookies, Types, and Defaults
			ep := ExtractOperationParameters(allParams)
			depOp, sunsetH := operation.Deprecated, ExtractSunsetHeader(operation.Extensions)
			mockDelay, mockStatus, mockExample := ExtractOperationVendorExtensions(operation)
			extraExt := ExtractOperationExtraExtensions(operation)

			// If no responses are defined, register a default route
			if len(operation.Responses) == 0 {
				routes = append(routes, BuildRouteDef(RouteParams{
					Method:              method,
					Path:                fullPath,
					Status:              200,
					ContentType:         "application/json",
					OperationID:         operation.OperationID,
					Summary:             operation.Summary,
					Tags:                operation.Tags,
					Callbacks:           callbacks,
					CallbackSpecs:       callbackSpecs,
					RequestContentTypes: reqContentTypes,
					ReqSchema:           reqSchema,
					Validator:           reqValidator,
					Security:            opSecurity,
					SecuritySchemes:     secSchemes,
					Extracted:           ep,
					ReqFiles:            reqFileProps,
					OptFiles:            optFileProps,
					PartContentTypes:    partContentTypes,
					DepOp:               depOp,
					SunsetH:             sunsetH,
					MockDelay:           mockDelay,
					MockStatus:          mockStatus,
					MockExample:         mockExample,
					EnumMappings:        enumMappings,
					Extra:               extraExt,
				}))
				continue
			}

			// Iterate over responses
			for statusStr, responseRef := range operation.Responses {
				status, err := strconv.Atoi(statusStr)
				if err != nil {
					if strings.EqualFold(strings.TrimSpace(statusStr), "default") {
						status = 0 // Sentinel for OpenAPI responses.default fallback template (Section 6.12)
					} else {
						continue
					}
				}

				if responseRef.Value == nil {
					continue
				}

				respHeaders := ExtractResponseHeaders(responseRef.Value.Headers)

				// If no content, add a route with nil schema
				if len(responseRef.Value.Content) == 0 {
					routes = append(routes, BuildRouteDef(RouteParams{
						Method:              method,
						Path:                fullPath,
						Status:              status,
						ContentType:         "",
						Headers:             respHeaders,
						OperationID:         operation.OperationID,
						Summary:             operation.Summary,
						Tags:                operation.Tags,
						Callbacks:           callbacks,
						CallbackSpecs:       callbackSpecs,
						RequestContentTypes: reqContentTypes,
						ReqSchema:           reqSchema,
						Validator:           reqValidator,
						Security:            opSecurity,
						SecuritySchemes:     secSchemes,
						Extracted:           ep,
						ReqFiles:            reqFileProps,
						OptFiles:            optFileProps,
						PartContentTypes:    partContentTypes,
						DepOp:               depOp,
						SunsetH:             sunsetH,
						MockDelay:           mockDelay,
						MockStatus:          mockStatus,
						MockExample:         mockExample,
						EnumMappings:        enumMappings,
						Extra:               extraExt,
					}))
					continue
				}

				mm := ExtractMultiMimeContent(responseRef.Value.Content)
				visited := make(map[string]bool)
				normalized, err := normalizeSchema(mm.PrimarySchemaRef, visited, 0)
				if err != nil {
					return nil, fmt.Errorf("failed to normalize schema for %s %s: %w", method, fullPath, err)
				}
				if normalized != nil && mm.PrimaryExample != nil && normalized.Example == nil {
					normalized.Example = mm.PrimaryExample
				}

				routes = append(routes, BuildRouteDef(RouteParams{
					Method:              method,
					Path:                fullPath,
					Status:              status,
					ContentType:         mm.PrimaryContentType,
					Headers:             respHeaders,
					OperationID:         operation.OperationID,
					Summary:             operation.Summary,
					Tags:                operation.Tags,
					Callbacks:           callbacks,
					CallbackSpecs:       callbackSpecs,
					RequestContentTypes: reqContentTypes,
					SchemaRef:           normalized,
					ReqSchema:           reqSchema,
					Validator:           reqValidator,
					Security:            opSecurity,
					SecuritySchemes:     secSchemes,
					Extracted:           ep,
					ReqFiles:            reqFileProps,
					OptFiles:            optFileProps,
					PartContentTypes:    partContentTypes,
					DepOp:               depOp,
					SunsetH:             sunsetH,
					MockDelay:           mockDelay,
					MockStatus:          mockStatus,
					MockExample:         mockExample,
					Examples:            mm.PrimaryExamples,
					MimeExamples:        mm.MimeExamples,
					MimeSchemas:         mm.MimeSchemas,
					Links:               ExtractResponseLinks(responseRef.Value.Links, opIDMap, basePath),
					EnumMappings:        enumMappings,
					Extra:               extraExt,
				}))
			}
		}
	}

	return inheritLifecycleMetadata(routes, pathDeletePolicies), nil
}
