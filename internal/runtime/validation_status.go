package runtime

import (
	"net/http"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// DeclaresUnprocessable reports whether the operation declares a 422 response.
func DeclaresUnprocessable(endpoint generator.EndpointHandler) bool {
	_, ok := endpoint.Responses[http.StatusUnprocessableEntity]
	return ok
}

// declaredValidationWriter upgrades 400 Bad Request validation failures to
// 422 Unprocessable Entity when the operation declares a 422 response
// (Section 6.26). Other statuses pass through untouched.
type declaredValidationWriter struct {
	http.ResponseWriter
	upgrade bool
}

func (d *declaredValidationWriter) WriteHeader(code int) {
	if d.upgrade && code == http.StatusBadRequest {
		code = http.StatusUnprocessableEntity
	}
	d.ResponseWriter.WriteHeader(code)
}

// NormalizeDeclaredValidationStatus wraps w so strict-guard 400 responses
// become 422 when the operation's contract declares a 422 response.
func NormalizeDeclaredValidationStatus(w http.ResponseWriter, endpoint generator.EndpointHandler) http.ResponseWriter {
	if !DeclaresUnprocessable(endpoint) {
		return w
	}
	return &declaredValidationWriter{ResponseWriter: w, upgrade: true}
}
