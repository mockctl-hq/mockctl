package app

import (
	"os"
	"strings"
)

// Apply12FactorEnv populates ServeOptions from MOCKCTL_* environment variables
// following 12-factor precedence: CLI flags > Shell Environment > .env files > Defaults.
// If isFlagChanged returns true for a flag name, the environment variable is bypassed.
func Apply12FactorEnv(o *ServeOptions, isFlagChanged func(string) bool) {
	if isFlagChanged == nil {
		isFlagChanged = func(string) bool { return false }
	}

	applyNumericEnvs(o, isFlagChanged)
	applyStringEnvs(o, isFlagChanged)
	applyBooleanEnvs(o, isFlagChanged)
	applyAdvancedEnvs(o, isFlagChanged)
}

func applyNumericEnvs(o *ServeOptions, isFlagChanged func(string) bool) {
	if !isFlagChanged("port") {
		o.Port = getEnvInt("MOCKCTL_PORT", o.Port)
	}
	if !isFlagChanged("server-index") {
		o.ServerIndex = getEnvInt("MOCKCTL_SERVER_INDEX", o.ServerIndex)
	}
	if !isFlagChanged("delay") {
		o.DelayMs = getEnvInt("MOCKCTL_DELAY", o.DelayMs)
	}
	if !isFlagChanged("jitter") {
		o.JitterMs = getEnvInt("MOCKCTL_JITTER", o.JitterMs)
	}
	if !isFlagChanged("error-rate") {
		o.ErrorRate = getEnvInt("MOCKCTL_ERROR_RATE", o.ErrorRate)
	}
	if !isFlagChanged("error-code") {
		o.ErrorCode = getEnvInt("MOCKCTL_ERROR_CODE", o.ErrorCode)
	}
	if !isFlagChanged("seed") {
		o.Seed = getEnvInt64("MOCKCTL_SEED", o.Seed)
	}
	if !isFlagChanged("max-body-bytes") {
		o.MaxBodyBytes = getEnvInt64("MOCKCTL_MAX_BODY_BYTES", o.MaxBodyBytes)
	}
	if !isFlagChanged("min-coverage") {
		o.MinCoverage = getEnvFloat64("MOCKCTL_MIN_COVERAGE", o.MinCoverage)
	}
	if !isFlagChanged("cors-max-age") {
		o.CORSMaxAge = getEnvInt("MOCKCTL_CORS_MAX_AGE", o.CORSMaxAge)
	}
	if !isFlagChanged("sse-count") {
		o.SSECount = getEnvInt("MOCKCTL_SSE_COUNT", o.SSECount)
	}
	if !isFlagChanged("max-collection-records") {
		o.MaxCollectionRecords = getEnvInt("MOCKCTL_MAX_COLLECTION_RECORDS", o.MaxCollectionRecords)
	}
	if !isFlagChanged("rate-limit") {
		o.RateLimit = getEnvFloat64("MOCKCTL_RATE_LIMIT", o.RateLimit)
	}
	if !isFlagChanged("rate-limit-burst") {
		o.RateLimitBurst = getEnvInt("MOCKCTL_RATE_LIMIT_BURST", o.RateLimitBurst)
	}
	if !isFlagChanged("webhook-retries") {
		o.WebhookRetries = getEnvInt("MOCKCTL_WEBHOOK_RETRIES", o.WebhookRetries)
	}
}

func applyStringEnvs(o *ServeOptions, isFlagChanged func(string) bool) {
	if !isFlagChanged("host") {
		o.Host = getEnvString("MOCKCTL_HOST", o.Host)
	}
	if !isFlagChanged("port-file") {
		o.PortFile = getEnvString("MOCKCTL_PORT_FILE", o.PortFile)
	}
	if !isFlagChanged("pid-file") {
		o.PidFile = getEnvString("MOCKCTL_PID_FILE", o.PidFile)
	}
	if !isFlagChanged("base-path") {
		o.BasePath = getEnvString("MOCKCTL_BASE_PATH", o.BasePath)
	}
	if !isFlagChanged("throttle") {
		o.Throttle = getEnvString("MOCKCTL_THROTTLE", o.Throttle)
	}
	if !isFlagChanged("state-file") {
		o.StateFile = getEnvString("MOCKCTL_STATE_FILE", o.StateFile)
	}
	if !isFlagChanged("seed-file") {
		o.SeedFile = getEnvString("MOCKCTL_SEED_FILE", o.SeedFile)
	}
	if !isFlagChanged("env-file") {
		o.EnvFile = getEnvString("MOCKCTL_ENV_FILE", o.EnvFile)
	}
	if !isFlagChanged("log-format") {
		o.LogFormat = getEnvString("MOCKCTL_LOG_FORMAT", o.LogFormat)
	}
	if !isFlagChanged("proxy-fallback") {
		o.ProxyFallback = getEnvString("MOCKCTL_PROXY_FALLBACK", o.ProxyFallback)
	}
	if !isFlagChanged("webhook-target") {
		o.WebhookTarget = getEnvString("MOCKCTL_WEBHOOK_TARGET", o.WebhookTarget)
	}
	if !isFlagChanged("webhook-format") {
		o.WebhookFormat = getEnvString("MOCKCTL_WEBHOOK_FORMAT", o.WebhookFormat)
	}
	if !isFlagChanged("static-dir") {
		o.StaticDir = getEnvString("MOCKCTL_STATIC_DIR", o.StaticDir)
	}
	if !isFlagChanged("coverage-file") {
		o.CoverageFile = getEnvString("MOCKCTL_COVERAGE_FILE", o.CoverageFile)
	}
	if !isFlagChanged("cors-origins") {
		o.CORSOrigins = getEnvString("MOCKCTL_CORS_ORIGINS", o.CORSOrigins)
	}
	if !isFlagChanged("cacert") {
		o.CACertPath = getEnvString("MOCKCTL_CACERT", o.CACertPath)
	}
	if !isFlagChanged("admin-token") {
		o.AdminToken = getEnvString("MOCKCTL_ADMIN_TOKEN", o.AdminToken)
	}
	if !isFlagChanged("locale") {
		o.Locale = getEnvString("MOCKCTL_LOCALE", o.Locale)
	}
	if !isFlagChanged("allowed-hosts") {
		o.AllowedHosts = getEnvString("MOCKCTL_ALLOWED_HOSTS", o.AllowedHosts)
	}
	if !isFlagChanged("socket") {
		o.SocketPath = getEnvString("MOCKCTL_SOCKET", o.SocketPath)
	}
	if !isFlagChanged("suppress-headers") {
		o.SuppressHeaders = getEnvString("MOCKCTL_SUPPRESS_HEADERS", o.SuppressHeaders)
	}
}

func applyBooleanEnvs(o *ServeOptions, isFlagChanged func(string) bool) {
	if !isFlagChanged("strict-port") {
		o.StrictPort = getEnvBool("MOCKCTL_STRICT_PORT", o.StrictPort)
	}
	if !isFlagChanged("watch") {
		o.Watch = getEnvBool("MOCKCTL_WATCH", o.Watch)
	}
	if !isFlagChanged("dry-run") {
		o.DryRun = getEnvBool("MOCKCTL_DRY_RUN", o.DryRun)
	}
	if !isFlagChanged("no-cors") {
		o.NoCORS = getEnvBool("MOCKCTL_NO_CORS", o.NoCORS)
	}
	if !isFlagChanged("cors-credentials") {
		o.CORSCredentials = getEnvBool("MOCKCTL_CORS_CREDENTIALS", o.CORSCredentials)
	}
	if !isFlagChanged("strict") {
		o.Strict = getEnvBool("MOCKCTL_STRICT", o.Strict)
	}
	if !isFlagChanged("static") {
		o.StaticMode = getEnvBool("MOCKCTL_STATIC", o.StaticMode)
	}
	if !isFlagChanged("empty") {
		o.EmptyStore = getEnvBool("MOCKCTL_EMPTY", o.EmptyStore)
	}
	if !isFlagChanged("no-gzip") {
		o.NoGzip = getEnvBool("MOCKCTL_NO_GZIP", o.NoGzip)
	}
	if !isFlagChanged("verbose") {
		o.Verbose = getEnvBool("MOCKCTL_VERBOSE", o.Verbose)
	}
	if !isFlagChanged("quiet") {
		o.Quiet = getEnvBool("MOCKCTL_QUIET", o.Quiet)
	}
	if !isFlagChanged("docs") {
		o.Docs = getEnvBool("MOCKCTL_DOCS", o.Docs)
	}
	if !isFlagChanged("spa") {
		o.SPA = getEnvBool("MOCKCTL_SPA", o.SPA)
	}
	if !isFlagChanged("reset-on-reload") {
		o.ResetOnReload = getEnvBool("MOCKCTL_RESET_ON_RELOAD", o.ResetOnReload)
	}
	if !isFlagChanged("admin-allow-remote") {
		o.AdminAllowRemote = getEnvBool("MOCKCTL_ADMIN_ALLOW_REMOTE", o.AdminAllowRemote)
	}
	if !isFlagChanged("case-insensitive-query") {
		o.CaseInsensitiveQuery = getEnvBool("MOCKCTL_CASE_INSENSITIVE_QUERY", o.CaseInsensitiveQuery)
	}
	if !isFlagChanged("insecure") {
		o.InsecureTLS = getEnvBool("MOCKCTL_INSECURE", o.InsecureTLS)
	}
	if !isFlagChanged("server-timing") {
		o.ServerTiming = getEnvBool("MOCKCTL_SERVER_TIMING", o.ServerTiming)
	}
	if !isFlagChanged("cache-simulation") {
		o.CacheSimulation = getEnvBool("MOCKCTL_CACHE_SIMULATION", o.CacheSimulation)
	}
	if !isFlagChanged("validate-fixtures") {
		o.ValidateFixtures = getEnvBool("MOCKCTL_VALIDATE_FIXTURES", o.ValidateFixtures)
	}
	if !isFlagChanged("lenient-base-path") {
		o.LenientBasePath = getEnvBool("MOCKCTL_LENIENT_BASE_PATH", o.LenientBasePath)
	}
	if !isFlagChanged("security-headers") {
		o.SecurityHeaders = getEnvBool("MOCKCTL_SECURITY_HEADERS", o.SecurityHeaders)
	}
	if !isFlagChanged("hsts") {
		o.HSTS = getEnvBool("MOCKCTL_HSTS", o.HSTS)
	}
	if !isFlagChanged("case-insensitive-routes") {
		o.CaseInsensitiveRoutes = getEnvBool("MOCKCTL_CASE_INSENSITIVE_ROUTES", o.CaseInsensitiveRoutes)
	}
	if !isFlagChanged("reject-deprecated-properties") {
		o.RejectDeprecatedProperties = getEnvBool("MOCKCTL_REJECT_DEPRECATED_PROPERTIES", o.RejectDeprecatedProperties)
	}
	if !isFlagChanged("validate-mutations") {
		o.ValidateMutations = getEnvBool("MOCKCTL_VALIDATE_MUTATIONS", o.ValidateMutations)
	}
}

func applyAdvancedEnvs(o *ServeOptions, isFlagChanged func(string) bool) {
	if !isFlagChanged("webhook-delay") {
		o.WebhookDelay = getEnvDuration("MOCKCTL_WEBHOOK_DELAY", o.WebhookDelay)
	}
	if !isFlagChanged("sse-interval") {
		o.SSEInterval = getEnvDuration("MOCKCTL_SSE_INTERVAL", o.SSEInterval)
	}
	if !isFlagChanged("max-duration") {
		o.MaxDuration = getEnvDuration("MOCKCTL_MAX_DURATION", o.MaxDuration)
	}
	if !isFlagChanged("header") {
		if val := os.Getenv("MOCKCTL_HEADERS"); val != "" {
			o.CustomHeaders = append(o.CustomHeaders, strings.Split(val, ",")...)
		}
	}
	if !isFlagChanged("trusted-proxies") {
		if val := os.Getenv("MOCKCTL_TRUSTED_PROXIES"); val != "" {
			o.TrustedProxies = append(o.TrustedProxies, strings.Split(val, ",")...)
		}
	}
	if !isFlagChanged("server-var") {
		if val := os.Getenv("MOCKCTL_SERVER_VARS"); val != "" {
			o.ServerVariables = append(o.ServerVariables, strings.Split(val, ",")...)
		}
	}
	if !isFlagChanged("webhook-secret") {
		o.WebhookSecret = getEnvString("MOCKCTL_WEBHOOK_SECRET", o.WebhookSecret)
	}
	if !isFlagChanged("webhook-secret-old") {
		o.WebhookSecretOld = getEnvString("MOCKCTL_WEBHOOK_SECRET_OLD", o.WebhookSecretOld)
	}
	if !isFlagChanged("sse-heartbeat") {
		o.SSEHeartbeat = getEnvDuration("MOCKCTL_SSE_HEARTBEAT", o.SSEHeartbeat)
	}
	if !isFlagChanged("max-page-size") {
		o.MaxPageSize = getEnvInt("MOCKCTL_MAX_PAGE_SIZE", o.MaxPageSize)
	}
	if !isFlagChanged("max-cascade-depth") {
		o.MaxCascadeDepth = getEnvInt("MOCKCTL_MAX_CASCADE_DEPTH", o.MaxCascadeDepth)
	}
	if !isFlagChanged("max-tree-depth") {
		o.MaxTreeDepth = getEnvInt("MOCKCTL_MAX_TREE_DEPTH", o.MaxTreeDepth)
	}
	if !isFlagChanged("host") && getEnvString("MOCKCTL_HOST", "") == "" && IsRunningInContainer() {
		o.Host = "0.0.0.0"
	}
}
