package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// LoadLocalEnv inspects target directory for a .env file and sets variables
// adhering to 12-factor precedence (does not overwrite existing environment).
func LoadLocalEnv(ctx context.Context, dir string) error {
	envPath := filepath.Clean(filepath.Join(dir, ".env"))
	if resolved, rErr := filepath.EvalSymlinks(envPath); rErr == nil {
		envPath = resolved
	}
	data, err := os.ReadFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, val)
			}
		}
	}
	return nil
}

// LoadCustomEnvFile reads a specific .env file if it exists, without overwriting shell variables.
func LoadCustomEnvFile(ctx context.Context, envPath string) error {
	if envPath == "" {
		return nil
	}
	cleanEnv := filepath.Clean(envPath)
	if resolved, rErr := filepath.EvalSymlinks(cleanEnv); rErr == nil {
		cleanEnv = resolved
	}
	data, err := os.ReadFile(cleanEnv)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, val)
			}
		}
	}
	return nil
}

// SubstituteServerVars replaces template placeholders in server URLs
// according to strict precedence: CLI flags > MOCKCTL_SERVER_VARS > Spec Defaults.
func SubstituteServerVars(rawURL string, vars map[string]*openapi3.ServerVariable, cliVars map[string]string) string {
	if len(vars) == 0 && !strings.Contains(rawURL, "{") {
		return rawURL
	}

	envVars := make(map[string]string)
	if envVal := os.Getenv("MOCKCTL_SERVER_VARS"); envVal != "" {
		for _, pair := range strings.Split(envVal, ",") {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) == 2 {
				envVars[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
			}
		}
	}

	for k, v := range vars {
		var val string
		if cliVal, ok := cliVars[k]; ok {
			val = cliVal
		} else if envVal, ok := envVars[k]; ok {
			val = envVal
		} else if v != nil && v.Default != nil {
			val = fmt.Sprintf("%v", v.Default)
		}

		if val != "" {
			rawURL = strings.ReplaceAll(rawURL, "{"+k+"}", val)
		}
	}
	return rawURL
}

// ExtractURLPath extracts and normalizes the path component of a server URL.
func ExtractURLPath(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		u, err := url.Parse(rawURL)
		if err == nil {
			p := "/" + strings.Trim(u.Path, "/")
			if p == "/" {
				return ""
			}
			return p
		}
	}
	p := "/" + strings.Trim(rawURL, "/")
	if p == "/" {
		return ""
	}
	return p
}

// ValidateServerVariables checks CLI/env variable values against OpenAPI server variable enum constraints.
func ValidateServerVariables(vars map[string]*openapi3.ServerVariable, cliVars map[string]string) error {
	if len(vars) == 0 || len(cliVars) == 0 {
		return nil
	}
	for k, cliVal := range cliVars {
		if sv, ok := vars[k]; ok && sv != nil && len(sv.Enum) > 0 {
			valid := false
			for _, allowed := range sv.Enum {
				if cliVal == fmt.Sprintf("%v", allowed) {
					valid = true
					break
				}
			}
			if !valid {
				return fmt.Errorf("Server variable '%s=%s' is invalid. Permitted enum values: %v", k, cliVal, sv.Enum)
			}
		}
	}
	return nil
}

// ValidateHostServerVariables validates the request Host against server template enums.
func ValidateHostServerVariables(reqHost string, serverURL string, vars map[string]*openapi3.ServerVariable) error {
	if reqHost == "" || len(vars) == 0 || !strings.Contains(serverURL, "{") {
		return nil
	}

	raw := serverURL
	if idx := strings.Index(raw, "://"); idx != -1 {
		raw = raw[idx+3:]
	}
	raw = strings.Split(raw, "/")[0]
	serverHost := strings.Split(raw, ":")[0]
	clientHost := strings.Split(reqHost, ":")[0]

	pattern := regexp.QuoteMeta(serverHost)
	reVar := regexp.MustCompile(`\\\{([a-zA-Z0-9_]+)\\\}`)
	varNames := make([]string, 0)
	matches := reVar.FindAllStringSubmatch(pattern, -1)
	for _, m := range matches {
		varNames = append(varNames, m[1])
	}
	regexStr := "^" + reVar.ReplaceAllString(pattern, "([^.]+)") + "$"
	matcher, err := regexp.Compile(regexStr)
	if err != nil {
		// An invalid server-URL template simply yields no substitution.
		return nil //nolint:nilerr // reason: invalid server-URL template yields no substitution (handled by caller)
	}

	sub := matcher.FindStringSubmatch(clientHost)
	if len(sub) == len(varNames)+1 {
		for i, name := range varNames {
			val := sub[i+1]
			if sv, ok := vars[name]; ok && sv != nil && len(sv.Enum) > 0 {
				matched := false
				for _, allowed := range sv.Enum {
					if val == fmt.Sprintf("%v", allowed) {
						matched = true
						break
					}
				}
				if !matched {
					return fmt.Errorf("Host '%s' contains invalid server variable '%s=%s'. Permitted enum values: %v", clientHost, name, val, sv.Enum)
				}
			}
		}
	}
	return nil
}

// hostVariableValidationMiddleware checks incoming Host headers against OpenAPI server variable enum constraints in strict mode.
func hostVariableValidationMiddleware(serverURL string, vars map[string]*openapi3.ServerVariable, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := ValidateHostServerVariables(r.Host, serverURL, vars); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error":   "INVALID_SERVER_VARIABLE",
				"message": err.Error(),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
