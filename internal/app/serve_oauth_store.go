package app

import "github.com/mockctl-hq/mockctl/internal/runtime"

// oauthTokens returns the per-server OAuth token store (Batch 4), lazily
// creating it for manually constructed servers. In the normal serve path
// this instance is shared with the RuntimeEngine (see serve.go), so tokens
// issued by the mirror endpoints validate in strict-mode security checks.
func (s *HeadlessServer) oauthTokens() *runtime.OAuthTokenStore {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.oauthTokenStore == nil {
		s.oauthTokenStore = runtime.NewOAuthTokenStore()
	}
	return s.oauthTokenStore
}
