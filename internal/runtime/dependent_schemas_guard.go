package runtime

import (
	"fmt"
	"net/http"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

// CheckDependentSchemas validates OpenAPI 3.1 dependentSchemas in strict mode.
func CheckDependentSchemas(
	w http.ResponseWriter,
	payload map[string]any,
	bodyBytes []byte,
	depSchemas map[string]spec.SchemaValidator,
) bool {
	if len(depSchemas) == 0 || payload == nil {
		return true
	}

	for trigger, validator := range depSchemas {
		if _, exists := payload[trigger]; exists && validator != nil {
			if err := validator.ValidateJSON(bodyBytes); err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				errMsg := fmt.Sprintf("Dependent schema validation failed for property '%s': %v", trigger, err)
				errJSON := fmt.Sprintf(`{"success":false,"error":{"code":"DEPENDENT_SCHEMA_FAILED","message":%q,"status":422}}`, errMsg)
				_, _ = w.Write([]byte(errJSON))
				return false
			}
		}
	}
	return true
}
