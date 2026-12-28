package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// IsRunningInContainer reports whether mockctl is executing inside a container runtime.
func IsRunningInContainer() bool {
	if strings.EqualFold(os.Getenv("MOCKCTL_DOCKER"), "true") {
		return true
	}
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

// ServeOptions encapsulates all configuration flags for the headless mock server.
type ServeOptions struct {
	SpecPath                   string        // Local file path OR remote HTTP/HTTPS URL
	ExtraSpecPaths             []string      // Additional local spec paths supplied as positional args
	SocketPath                 string        // Unix domain socket path listener (overrides TCP port)
	Port                       int           // Port to bind (default: 8080, 0 = ephemeral)
	StrictPort                 bool          // If true, fail instead of auto-switching port
	PortFile                   string        // File path to write bound port number to on startup
	PidFile                    string        // File path to write process ID (PID) to on startup
	Host                       string        // Bind host (default: "127.0.0.1", Docker: "0.0.0.0")
	Watch                      bool          // Auto-reload on spec or child schema file modifications
	BasePath                   string        // Custom prefix (e.g. "/api/v1"), overrides spec
	ServerIndex                int           // Index of server in spec.Servers list
	ServerIndexSet             bool          // True if --server-index or MOCKCTL_SERVER_INDEX explicitly set
	DryRun                     bool          // Validate spec, print routes, and exit without starting server
	NoCORS                     bool          // Disable permissive CORS headers (default: false)
	CORSCredentials            bool          // Allow credentials by reflecting request Origin
	DelayMs                    int           // Artificial latency in milliseconds
	JitterMs                   int           // Artificial jitter in milliseconds (±range)
	Throttle                   string        // Standardized network throttling preset
	ErrorRate                  int           // Error simulation percentage (0-100)
	ErrorCode                  int           // HTTP status code returned on error simulation
	ErrorCodeSet               bool          // True if --error-code or MOCKCTL_ERROR_CODE explicitly set
	Seed                       int64         // Deterministic fake data seed (0 = random)
	Strict                     bool          // Strict schema, header, format, auth & param validation
	StaticMode                 bool          // Purely static responses; bypasses state writes
	EmptyStore                 bool          // Start collections with 0 records
	StateFile                  string        // Path to state JSON file to preload on boot
	SeedFile                   string        // Path to pristine immutable seed JSON fixture
	EnvFile                    string        // Path to custom .env file
	MaxBodyBytes               int64         // Maximum request body size (default: 10MB)
	NoGzip                     bool          // Disable automatic gzip compression
	CustomHeaders              []string      // Global static headers to inject (e.g. "Key: Value")
	Verbose                    bool          // Print request headers, body, and all routes
	LogFormat                  string        // "pretty" or "json"
	Quiet                      bool          // Suppress startup banner
	ProxyFallback              string        // Upstream target URL for reverse proxying unmatched routes
	WebhookTarget              string        // Default target URL to dispatch simulated callbacks/webhooks
	WebhookDelay               time.Duration // Delay duration before dispatching simulated webhooks
	WebhookRetries             int           // Retry attempts for failed webhook dispatches
	WebhookSecret              string        // Shared HMAC secret for verifying inbound/outbound webhooks
	WebhookSecretOld           string        // Retiring HMAC secret for dual-signing rotation
	SSEHeartbeat               time.Duration // SSE proxy keep-alive comment heartbeat interval
	Docs                       bool          // Enable embedded interactive OpenAPI documentation UI
	StaticDir                  string        // Directory path to serve static assets from
	SPA                        bool          // Single Page Application HTML5 history fallback
	MaxDuration                time.Duration // Maximum execution duration before auto-shutdown
	CoverageFile               string        // File path to output coverage report JSON on shutdown
	MinCoverage                float64       // Minimum required spec coverage percentage
	ResetOnReload              bool          // Reset state store upon spec hot-reload
	CaseInsensitiveQuery       bool          // Match query parameters case-insensitively
	CORSMaxAge                 int           // Access-Control-Max-Age duration in seconds
	CORSOrigins                string        // Comma-separated whitelist of allowed CORS origins
	CACertPath                 string        // Path to custom enterprise root CA certificate bundle
	InsecureTLS                bool          // Bypass TLS certificate verification
	AdminToken                 string        // Local authorization token protecting /__mockctl/*
	AdminAllowRemote           bool          // EDL-058 opt-in: allow non-loopback admin access (valid token still required)
	Clock                      shared.Clock  // Injectable clock for deterministic timestamps (Batch 6; nil = real clock)
	SSEInterval                time.Duration // Interval between simulated SSE stream chunks
	SSECount                   int           // Number of chunks to emit in simulated SSE streams
	MaxCollectionRecords       int           // Maximum records permitted per in-memory collection (0 = unlimited when explicitly set)
	MaxCollectionRecordsSet    bool          // True if --max-collection-records or MOCKCTL_MAX_COLLECTION_RECORDS explicitly set
	MaxPageSize                int           // Maximum permitted page size limit for collection pagination
	MaxCascadeDepth            int           // Maximum recursive cascade delete/update traversal depth (default 8)
	MaxTreeDepth               int           // Maximum hierarchical ?_format=tree traversal depth (default 10)
	ServerTiming               bool          // Inject W3C Server-Timing headers
	CacheSimulation            bool          // Inject HTTP Age & Cache-Control headers from entity updatedAt
	ValidateFixtures           bool          // Validate preloaded state/seed JSON fixtures on boot
	LenientBasePath            bool          // Mount routes at both spec base path prefix and root
	Locale                     string        // Default locale for localized fake data generation
	TrustedProxies             []string      // CIDR blocks of trusted upstream proxies
	SecurityHeaders            bool          // Inject standard web security headers
	HSTS                       bool          // Inject Strict-Transport-Security header
	AllowedHosts               string        // Comma-separated allowed HTTP Host / :authority domain patterns
	SuppressHeaders            string        // Comma-separated list of response headers to strip
	RateLimit                  float64       // Max requests per second (0 = disabled)
	RateLimitBurst             int           // Max burst token capacity
	WebhookFormat              string        // Webhook signature format profile: stripe, github, shopify, twilio
	CaseInsensitiveRoutes      bool          // Match route paths case-insensitively
	RejectDeprecatedProperties bool          // Reject requests containing deprecated schema properties with 422
	ValidateMutations          bool          // Enforce schema validation exclusively on stateful mutations in non-strict mode
	ServerVariables            []string      // Server URL template variable overrides ("key=value")
}

// ServerVars parses ServerVariables ("key=val") into a key-value map.
func (o *ServeOptions) ServerVars() map[string]string {
	m := make(map[string]string)
	for _, pair := range o.ServerVariables {
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) == 2 {
			m[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	return m
}

// DefaultServeOptions returns baseline settings for headless server execution.
func DefaultServeOptions() ServeOptions {
	return ServeOptions{
		Port:                 8080,
		Host:                 "127.0.0.1",
		CORSCredentials:      true,
		ErrorCode:            500,
		MaxBodyBytes:         10 * 1024 * 1024, // 10MB
		LogFormat:            "pretty",
		CORSMaxAge:           86400,
		SSEInterval:          50 * time.Millisecond,
		SSECount:             5,
		MaxCollectionRecords: 10000,
		MaxPageSize:          100,
		Locale:               "en",
		WebhookRetries:       3,
		WebhookFormat:        "github",
	}
}

// Validate checks configuration parameters for bounds and consistency.
func (o *ServeOptions) Validate() error {
	if o.Port < 0 || o.Port > 65535 {
		return fmt.Errorf("invalid port %d: must be between 0 and 65535", o.Port)
	}
	if o.ErrorRate < 0 || o.ErrorRate > 100 {
		return fmt.Errorf("invalid error-rate %d: must be between 0 and 100", o.ErrorRate)
	}
	if o.ErrorCode < 0 || (o.ErrorCode > 0 && o.ErrorCode < 100) || o.ErrorCode > 599 {
		return fmt.Errorf("invalid error-code %d: must be a valid HTTP status code", o.ErrorCode)
	}
	if o.MinCoverage < 0.0 || o.MinCoverage > 100.0 {
		return fmt.Errorf("invalid min-coverage %.2f: must be between 0.0 and 100.0", o.MinCoverage)
	}
	if o.DelayMs < 0 {
		return fmt.Errorf("invalid delay %d: must be >= 0", o.DelayMs)
	}
	if o.JitterMs < 0 {
		return fmt.Errorf("invalid jitter %d: must be >= 0", o.JitterMs)
	}
	switch strings.ToLower(strings.TrimSpace(o.Throttle)) {
	case "", "slow-3g", "fast-3g", "lte", "offline":
	default:
		return fmt.Errorf("invalid throttle preset %q: must be one of slow-3g, fast-3g, lte, offline", o.Throttle)
	}
	if o.Host == "" {
		o.Host = "127.0.0.1"
	}
	if o.ErrorCode == 0 && !o.ErrorCodeSet {
		o.ErrorCode = 500
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = 10 * 1024 * 1024
	}
	if o.LogFormat == "" {
		o.LogFormat = "pretty"
	}
	if o.CORSMaxAge < 0 {
		o.CORSMaxAge = 0
	}
	return nil
}
