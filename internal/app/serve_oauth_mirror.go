package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

func syncGatewayOAuthMirrorPaths(gw *runtime.ProjectGateway, def *generator.RuntimeDefinition) {
	if gw == nil || def == nil {
		return
	}
	seen := make(map[string]bool)
	var paths []string
	for _, flow := range def.OAuthFlows {
		if flow.TokenURL != "" && !seen[flow.TokenURL] {
			seen[flow.TokenURL] = true
			paths = append(paths, flow.TokenURL)
		}
		if flow.IntrospectionURL != "" && !seen[flow.IntrospectionURL] {
			seen[flow.IntrospectionURL] = true
			paths = append(paths, flow.IntrospectionURL)
		}
	}
	gw.SetOAuthMirrorPaths(paths)
}

func deriveDefaultOAuthScope(flows []spec.OAuthFlowMeta) string {
	seen := make(map[string]bool)
	var scopes []string
	for _, f := range flows {
		for _, sc := range f.Scopes {
			if sc != "" && !seen[sc] {
				seen[sc] = true
				scopes = append(scopes, sc)
			}
		}
	}
	if len(scopes) == 0 {
		return "read:orders write:orders"
	}
	return strings.Join(scopes, " ")
}

func registerOAuthMirrorRoutes(mux *http.ServeMux, s *HeadlessServer) {
	if s == nil {
		return
	}
	s.mu.RLock()
	flows := append([]spec.OAuthFlowMeta(nil), s.oauthFlows...)
	s.mu.RUnlock()

	seenToken := map[string]bool{"/__mockctl/oauth/token": true}
	seenIntro := map[string]bool{"/__mockctl/oauth/introspect": true}

	for _, flow := range flows {
		if flow.TokenURL != "" && !seenToken[flow.TokenURL] {
			seenToken[flow.TokenURL] = true
			mux.HandleFunc(flow.TokenURL, func(w http.ResponseWriter, r *http.Request) {
				handleOAuthToken(w, r, s)
			})
		}
		if flow.IntrospectionURL != "" && !seenIntro[flow.IntrospectionURL] {
			seenIntro[flow.IntrospectionURL] = true
			mux.HandleFunc(flow.IntrospectionURL, func(w http.ResponseWriter, r *http.Request) {
				handleOAuthIntrospect(w, r, s)
			})
		}
	}
}

func handleOAuthToken(w http.ResponseWriter, r *http.Request, s *HeadlessServer) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"method not allowed"}`))
		return
	}
	grantType, clientID, scope := extractOAuthTokenParams(r)
	if grantType == "" {
		grantType = "client_credentials"
	}
	if grantType != "client_credentials" && grantType != "password" && grantType != "authorization_code" && grantType != "refresh_token" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"unsupported_grant_type","error_description":"grant_type must be client_credentials, password, or authorization_code"}`))
		return
	}
	defaultScope := "read:orders write:orders"
	if s != nil {
		s.mu.RLock()
		defaultScope = deriveDefaultOAuthScope(s.oauthFlows)
		s.mu.RUnlock()
	}
	tokInfo := s.oauthTokens().RegisterWithDefaultScope(clientID, scope, defaultScope)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(tokInfo) // #nosec G117 -- mock OAuth token endpoint must return access_token
}

func handleOAuthIntrospect(w http.ResponseWriter, r *http.Request, s *HeadlessServer) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"method not allowed"}`))
		return
	}

	token := extractTokenFromRequest(r)
	if token == "" || strings.HasPrefix(token, "expired_") || strings.HasPrefix(token, "revoked_") || strings.HasPrefix(token, "invalid") || strings.HasPrefix(token, "unknown_") {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"active":false}`))
		return
	}

	now := time.Now().Unix()
	scope := "read:orders write:orders"
	if s != nil {
		s.mu.RLock()
		scope = deriveDefaultOAuthScope(s.oauthFlows)
		s.mu.RUnlock()
	}
	clientID := "mockctl_client"
	sub := "user_101"

	recognized := false
	if tokInfo, found, expired := s.oauthTokens().LookupStatus(token); found {
		if expired {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"active":false}`))
			return
		}
		recognized = true
		scope = tokInfo.Scope
		if tokInfo.ClientID != "" {
			clientID = tokInfo.ClientID
		}
	} else if strings.HasPrefix(token, "mockctl_token_") {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"active":false}`))
		return
	} else if claims, isJWT := parseJWTPayloadClaims(token); isJWT {
		recognized = true
		if expVal, hasExp := claims["exp"].(float64); hasExp && int64(expVal) < now {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"active":false}`))
			return
		}
		if sc, ok := claims["scope"].(string); ok && sc != "" {
			scope = sc
		}
		if cid, ok := claims["client_id"].(string); ok && cid != "" {
			clientID = cid
		}
		if sStr, ok := claims["sub"].(string); ok && sStr != "" {
			sub = sStr
		}
	}

	if !recognized {
		// RFC 7662: a token the server does not know is not active.
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"active":false}`))
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"active":     true,
		"scope":      scope,
		"client_id":  clientID,
		"sub":        sub,
		"token_type": "Bearer",
		"exp":        now + 3600,
		"iat":        now,
	})
}

func parseJWTPayloadClaims(token string) (map[string]any, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, false
	}
	return claims, true
}
