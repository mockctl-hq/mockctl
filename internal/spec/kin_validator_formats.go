package spec

import (
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

var registerKinStringFormatsOnce sync.Once

// registerKinStringFormats registers OpenAPI string formats exactly once
// (Batch 5: replaces the package init() side effect, PKS-028 §2.1).
func registerKinStringFormats() {
	registerKinStringFormatsOnce.Do(registerKinStringFormatsLocked)
}

func registerKinStringFormatsLocked() {
	openapi3.DefineStringFormat("uuid", `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-5][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
	openapi3.DefineStringFormat("ipv4", `^(?:(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.){3}(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)$`)
	openapi3.DefineStringFormat("ipv6", `^([0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}$`)
	openapi3.DefineStringFormat("uri", `^[a-zA-Z][a-zA-Z0-9+-.]*:[^\s]+$`)
	openapi3.DefineStringFormat("url", `^[a-zA-Z][a-zA-Z0-9+-.]*:[^\s]+$`)
	openapi3.DefineStringFormat("hostname", `^([a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])(\.([a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9\-]{0,61}[a-zA-Z0-9]))*$`)
	openapi3.DefineStringFormat("date", `^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)
	openapi3.DefineStringFormat("time", `^(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?$`)
	openapi3.DefineStringFormat("byte", `^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$`)
	openapi3.DefineStringFormat("duration", `^P(?:\d+Y)?(?:\d+M)?(?:\d+D)?(?:T(?:\d+H)?(?:\d+M)?(?:\d+(?:\.\d+)?S)?)?$`)
	openapi3.DefineStringFormat("uri-reference", `^(([^:/?#]+):)?(//([^/?#]*))?([^?#]*)(\?([^#]*))?(#(.*))?$`)
	openapi3.DefineStringFormat("iri", `^[a-zA-Z][a-zA-Z0-9+-.]*:[^\s]+$`)
	openapi3.DefineStringFormat("iri-reference", `^(([^:/?#]+):)?(//([^/?#]*))?([^?#]*)(\?([^#]*))?(#(.*))?$`)
}
