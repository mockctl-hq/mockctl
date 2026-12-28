package generator

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	"github.com/mockctl-hq/mockctl/internal/data"
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

func (g *MockGenerator) Generate(ctx context.Context, model *spec.SpecModel, wsCtx *project.WorkspaceContext) (*RuntimeDefinition, error) {
	def := &RuntimeDefinition{
		Endpoints:  make(map[string]EndpointHandler),
		Webhooks:   model.Webhooks,
		OAuthFlows: model.OAuthFlows,
	}

	builder := data.NewDefaultPayloadBuilder(g.provider)

	for _, route := range model.Routes {
		id := route.Method + " " + route.Path
		handler, exists := def.Endpoints[id]
		if !exists {
			handler = EndpointHandler{
				Method:              route.Method,
				Path:                route.Path,
				OperationID:         route.OperationID,
				Summary:             route.Summary,
				ServiceName:         route.ServiceName,
				MockDelay:           route.MockDelay,
				MockStatus:          route.MockStatus,
				MockExample:         route.MockExample,
				Tags:                route.Tags,
				Callbacks:           route.Callbacks,
				CallbackSpecs:       route.CallbackSpecs,
				RequestContentTypes: route.RequestContentTypes,
				QueryParams:         route.QueryParams,
				RequestValidator:    route.RequestValidator,
				EnumMappings:        route.EnumMappings,
				Responses:           make(map[int]ResponseTemplate),
			}
		} else {
			if handler.OperationID == "" && route.OperationID != "" {
				handler.OperationID = route.OperationID
			}
			if handler.Summary == "" && route.Summary != "" {
				handler.Summary = route.Summary
			}
			if len(handler.Tags) == 0 && len(route.Tags) > 0 {
				handler.Tags = route.Tags
			}
			if len(handler.Callbacks) == 0 && len(route.Callbacks) > 0 {
				handler.Callbacks = route.Callbacks
			}
			if len(handler.CallbackSpecs) == 0 && len(route.CallbackSpecs) > 0 {
				handler.CallbackSpecs = route.CallbackSpecs
			}
			if len(handler.RequestContentTypes) == 0 && len(route.RequestContentTypes) > 0 {
				handler.RequestContentTypes = route.RequestContentTypes
			}
			if len(route.QueryParams) > 0 {
				handler.QueryParams = route.QueryParams
			}
			if handler.RequestValidator == nil && route.RequestValidator != nil {
				handler.RequestValidator = route.RequestValidator
			}
			if len(handler.EnumMappings) == 0 && len(route.EnumMappings) > 0 {
				handler.EnumMappings = route.EnumMappings
			}
		}

		if route.RequestBodySchema != nil && len(route.RequestBodySchema.UniqueTogether) > 0 {
			handler.UniqueTogether = route.RequestBodySchema.UniqueTogether
		} else if norm, ok := route.SchemaRef.(*spec.NormalizedSchema); ok && norm != nil && len(norm.UniqueTogether) > 0 {
			handler.UniqueTogether = norm.UniqueTogether
		}

		if len(route.Security) > 0 {
			handler.Security = route.Security
		}
		if len(route.SecuritySchemes) > 0 {
			handler.SecuritySchemes = route.SecuritySchemes
		}
		if len(route.ParameterAliases) > 0 {
			handler.ParameterAliases = route.ParameterAliases
		}
		if route.RequestBodySchema != nil {
			flags := extractSchemaFlags(route.RequestBodySchema)
			handler.DeprecatedProps = flags.deprecated
			handler.ReadOnlyProps = flags.readOnlyProps
			handler.WriteOnlyProps = flags.writeOnlyProps
			handler.UniqueFields = flags.uniqueFields
			handler.WriteOnlySchema = route.RequestBodySchema
			handler.RequestBodySchema = route.RequestBodySchema
			handler.NonNullableProps = flags.nonNull
			handler.ConstProps = flags.constProps
			handler.ContentEncodings = flags.contentEnc
			handler.ContentMediaTypes = flags.contentMedia
			handler.ContentSchemas = flags.contentSchemas
			handler.PrefixItems = flags.prefixItems
			handler.Conditional = flags.conditional
			handler.UnevaluatedProperties = flags.unevaluatedProps
			handler.UnevaluatedItems = flags.unevaluatedItems
			handler.PatternProperties = flags.patternProps
			handler.DeclaredProperties = flags.declaredProps
			if len(route.RequestBodySchema.PrefixItems) > 0 {
				handler.RootPrefixItems = route.RequestBodySchema.PrefixItems
			}
			if len(route.RequestBodySchema.DependentRequired) > 0 {
				handler.DependentRequired = route.RequestBodySchema.DependentRequired
			}
			if len(route.RequestBodySchema.DependentSchemas) > 0 {
				handler.DependentSchemas = route.RequestBodySchema.DependentSchemas
			}
			if route.RequestBodySchema.PropertyNames != nil {
				handler.PropertyNames = route.RequestBodySchema.PropertyNames
			}
			handler.Contains = flags.contains
			if route.RequestBodySchema.Contains != nil {
				handler.RootContains = route.RequestBodySchema.Contains
			}
			handler.DiscriminatorProperty = flags.discProp
			handler.DiscriminatorMapping = flags.discMapping
			handler.DiscriminatorVariants = flags.discVariants
			handler.DiscriminatorSchemas = flags.discSchemas
		}
		handler.AllowEmptyParams = route.AllowEmptyParams
		handler.AllowReservedParams = route.AllowReservedParams
		handler.FormTupleParams = route.FormTupleParams
		handler.ArrayQueryParams = route.ArrayQueryParams
		handler.PipeQueryParams = route.PipeQueryParams
		handler.SpaceQueryParams = route.SpaceQueryParams
		if len(route.QueryParamConstraints) > 0 {
			handler.QueryParamConstraints = route.QueryParamConstraints
		}
		if len(route.ResponseLinks) > 0 {
			handler.ResponseLinks = route.ResponseLinks
		}
		if len(route.RequiredCookies) > 0 {
			handler.RequiredCookies = route.RequiredCookies
		}
		if len(route.CookieConstraints) > 0 {
			handler.CookieConstraints = route.CookieConstraints
		}
		if len(route.PathParamTypes) > 0 {
			handler.PathParamTypes = route.PathParamTypes
		}
		if len(route.PathParamFormats) > 0 {
			handler.PathParamFormats = route.PathParamFormats
		}
		if len(route.PathParamItemsTypes) > 0 {
			handler.PathParamItemsTypes = route.PathParamItemsTypes
		}
		if len(route.HeaderConstraints) > 0 {
			handler.HeaderConstraints = route.HeaderConstraints
		}
		if len(route.RequiredFileProps) > 0 {
			handler.RequiredFileProps = route.RequiredFileProps
		}
		if len(route.OptionalFileProps) > 0 {
			handler.OptionalFileProps = route.OptionalFileProps
		}
		if route.PrimaryKeyField != "" {
			handler.PrimaryKeyField = route.PrimaryKeyField
		}
		handler.SoftDelete = route.SoftDelete
		handler.MultipartPartContentTypes = route.MultipartPartContentTypes
		handler.DefaultQueryParams = route.DefaultQueryParams
		handler.DefaultHeaders = route.DefaultHeaders
		handler.DefaultBodyProps = route.DefaultBodyProps
		if len(route.DeprecatedParams) > 0 {
			handler.DeprecatedParams = route.DeprecatedParams
		}
		if len(route.DeprecatedHeaders) > 0 {
			handler.DeprecatedHeaders = route.DeprecatedHeaders
		}
		if len(route.DeprecatedPathParams) > 0 {
			handler.DeprecatedPathParams = route.DeprecatedPathParams
		}
		handler.DeprecatedOperation = route.DeprecatedOperation
		handler.SunsetHeader = route.SunsetHeader
		applyRouteExtensions(&handler, route)

		// Apply override if it exists
		var body any
		overridden := false
		if wsCtx != nil && wsCtx.Overrides != nil {
			pathOverrides, ok := wsCtx.Overrides[route.Path]
			if !ok {
				pathOverrides, ok = wsCtx.Overrides[id]
			}
			if ok {
				if overrideBody, ok := pathOverrides[route.Status]; ok {
					body = overrideBody
					overridden = true
				} else if overrideBody, ok := pathOverrides[200]; ok {
					body = overrideBody
					overridden = true
				} else {
					for _, overrideBody := range pathOverrides {
						body = overrideBody
						overridden = true
						break
					}
				}
			}
		}

		respSchema, _ := route.SchemaRef.(*spec.NormalizedSchema)
		var variants map[string]any
		var variantList []any
		if !overridden {
			if norm, ok := route.SchemaRef.(*spec.NormalizedSchema); ok && norm != nil {
				if handler.WriteOnlySchema == nil {
					handler.WriteOnlySchema = norm
				}
				rFlags := extractSchemaFlags(norm)
				if len(rFlags.uniqueFields) > 0 && len(handler.UniqueFields) == 0 {
					handler.UniqueFields = rFlags.uniqueFields
				}
				for k, v := range rFlags.writeOnlyProps {
					if v {
						if handler.WriteOnlyProps == nil {
							handler.WriteOnlyProps = make(map[string]bool)
						}
						handler.WriteOnlyProps[k] = true
					}
				}
				if handler.PrimaryKeyType == "" {
					handler.PrimaryKeyType = resolvePrimaryKeyType(norm, handler.PrimaryKeyField, handler.PathParamTypes)
				}
				builtBody, err := builder.BuildFromSchema(ctx, norm)
				if err != nil {
					g.logger.Error(fmt.Sprintf("Failed to build payload for path %s", route.Path), err)
					continue
				}
				body = builtBody
				variants, variantList = BuildPolymorphicVariants(ctx, builder, norm)
			} else if len(route.Examples) > 0 {
				if ex, ok := route.Examples["default"]; ok {
					body = ex
				} else {
					keys := make([]string, 0, len(route.Examples))
					for k := range route.Examples {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					body = route.Examples[keys[0]]
				}
			} else if len(route.ExamplesList) > 0 {
				body = route.ExamplesList[0]
			}
		}

		var mimeBodies map[string]any
		if len(route.MimeSchemas) > 0 {
			mimeBodies = make(map[string]any, len(route.MimeSchemas))
			for mType, mSchema := range route.MimeSchemas {
				if mNorm, ok := mSchema.(*spec.NormalizedSchema); ok && mNorm != nil {
					if mBody, err := builder.BuildFromSchema(ctx, mNorm); err == nil {
						mimeBodies[mType] = mBody
					}
				}
			}
		}

		respHeaders := map[string]string{"Content-Type": route.ContentType}
		for k, v := range route.Headers {
			respHeaders[http.CanonicalHeaderKey(k)] = v
		}
		tmpl := ResponseTemplate{
			Headers:        respHeaders,
			Body:           body,
			IsOverride:     overridden,
			Examples:       route.Examples,
			ExamplesList:   route.ExamplesList,
			MimeExamples:   route.MimeExamples,
			MimeBodies:     mimeBodies,
			Variants:       variants,
			VariantList:    variantList,
			ResponseSchema: respSchema,
		}
		if route.Status == 0 {
			tmplCopy := tmpl
			handler.DefaultResponse = &tmplCopy
		} else {
			handler.Responses[route.Status] = tmpl
		}
		for exName := range route.Examples {
			handler.AvailableExamples = append(handler.AvailableExamples, exName)
		}

		def.Endpoints[id] = handler
	}

	return def, nil
}
