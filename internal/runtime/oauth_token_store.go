package runtime

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// OAuthTokenInfo stores issued mock OAuth2 token state (RFC 6.264).
type OAuthTokenInfo struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int       `json:"expires_in"`
	Scope        string    `json:"scope"`
	ClientID     string    `json:"client_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// OAuthTokenStore is a per-engine/per-server store of issued mock OAuth2
// tokens (Batch 4: was the process-global tokenStore, which leaked tokens
// across independently created servers).
type OAuthTokenStore struct {
	mu     sync.RWMutex
	tokens map[string]OAuthTokenInfo
	clock  shared.Clock
}

// NewOAuthTokenStore creates an empty isolated OAuth token store.
func NewOAuthTokenStore() *OAuthTokenStore {
	return &OAuthTokenStore{tokens: make(map[string]OAuthTokenInfo), clock: shared.NewRealClock()}
}

// SetClock injects the clock used for token creation/expiry checks (Batch 6).
func (s *OAuthTokenStore) SetClock(c shared.Clock) {
	if c != nil {
		s.clock = c
	}
}

func (s *OAuthTokenStore) clockNow() time.Time {
	if s != nil && s.clock != nil {
		return s.clock.Now()
	}
	return time.Now()
}

// Register synthesizes a new RFC 6749 OAuth2 access token.
func (s *OAuthTokenStore) Register(clientID, scope string) OAuthTokenInfo {
	return s.RegisterWithDefaultScope(clientID, scope, "read:orders write:orders")
}

// RegisterWithDefaultScope synthesizes a new RFC 6749 OAuth2 token with a custom spec-derived default scope.
func (s *OAuthTokenStore) RegisterWithDefaultScope(clientID, scope, defaultScope string) OAuthTokenInfo {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	tok := "mockctl_token_" + hex.EncodeToString(b)

	rb := make([]byte, 16)
	_, _ = rand.Read(rb)
	refTok := "mockctl_refresh_" + hex.EncodeToString(rb)

	if clientID == "" {
		clientID = "mockctl_client"
	}
	if scope == "" {
		if defaultScope != "" {
			scope = defaultScope
		} else {
			scope = "read:orders write:orders"
		}
	}

	info := OAuthTokenInfo{
		AccessToken:  tok,
		RefreshToken: refTok,
		TokenType:    "Bearer",
		ExpiresIn:    3600,
		Scope:        scope,
		ClientID:     clientID,
		CreatedAt:    s.clockNow(),
	}
	if s != nil {
		s.mu.Lock()
		if s.tokens == nil {
			s.tokens = make(map[string]OAuthTokenInfo)
		}
		s.tokens[tok] = info
		s.mu.Unlock()
	}
	return info
}

// Lookup retrieves non-expired token details from this store.
func (s *OAuthTokenStore) Lookup(token string) (OAuthTokenInfo, bool) {
	info, found, expired := s.LookupStatus(token)
	return info, found && !expired
}

// LookupStatus reports whether a stored token exists and whether its TTL expired.
func (s *OAuthTokenStore) LookupStatus(token string) (OAuthTokenInfo, bool, bool) {
	if s == nil {
		return OAuthTokenInfo{}, false, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	info, found := s.tokens[token]
	if !found {
		return OAuthTokenInfo{}, false, false
	}
	expired := info.ExpiresIn > 0 && s.clockNow().Sub(info.CreatedAt) > time.Duration(info.ExpiresIn)*time.Second
	return info, true, expired
}
