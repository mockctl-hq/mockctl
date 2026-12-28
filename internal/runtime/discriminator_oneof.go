package runtime

import (
	"fmt"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// resolveDiscriminatorOneOf disambiguates a oneOf validation failure using the
// payload's discriminator value. The pinned kin-openapi validator does not read
// the discriminator when validating oneOf, so an otherwise valid payload that
// structurally matches several variants is rejected as ambiguous. When the
// discriminator clearly selects a variant and that variant validates, the
// ambiguity is resolved and the request may proceed.
func resolveDiscriminatorOneOf(endpoint generator.EndpointHandler, payload map[string]any, body []byte, err error) bool {
	if err == nil || payload == nil || endpoint.DiscriminatorProperty == "" || len(endpoint.DiscriminatorSchemas) == 0 {
		return false
	}
	msg := err.Error()
	if !strings.Contains(msg, "more than one schema") && !strings.Contains(msg, "oneOf") {
		return false
	}

	val, exists := payload[endpoint.DiscriminatorProperty]
	if !exists || val == nil || fmt.Sprint(val) == "" {
		return false
	}
	key := fmt.Sprint(val)

	variant := endpoint.DiscriminatorSchemas[key]
	if variant == nil {
		variant = endpoint.DiscriminatorSchemas[strings.ToLower(key)]
	}
	if variant == nil {
		variant = endpoint.DiscriminatorSchemas["*"]
	}
	if variant == nil {
		return false
	}
	return variant.ValidateJSON(body) == nil
}
