package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mockctl-hq/mockctl/internal/app"
	"github.com/spf13/cobra"
)

var serveOpts = app.DefaultServeOptions()

var serveCmd = &cobra.Command{
	Use:     "serve [spec-path]",
	Aliases: []string{"run"},
	Short:   "Run a headless mock server for an OpenAPI contract",
	Long: `Starts a standalone headless mock HTTP server based on an OpenAPI or Swagger specification.
If [spec-path] is omitted, it auto-discovers specs in the current working directory.`,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if serveOpts.EnvFile == "" && !cmd.Flags().Changed("env-file") {
			if envPath := os.Getenv("MOCKCTL_ENV_FILE"); envPath != "" {
				serveOpts.EnvFile = envPath
			}
		}
		if serveOpts.EnvFile != "" {
			if err := app.LoadCustomEnvFile(cmd.Context(), serveOpts.EnvFile); err != nil {
				if !serveOpts.DryRun {
					return fmt.Errorf("failed to load env file %q: %w", serveOpts.EnvFile, err)
				}
				fmt.Fprintf(os.Stderr, "⚠️  Warning: env file %q could not be loaded: %v\n", serveOpts.EnvFile, err)
			}
		}
		_ = app.LoadLocalEnv(cmd.Context(), ".")
		app.Apply12FactorEnv(&serveOpts, cmd.Flags().Changed)
		serveOpts.ServerIndexSet = cmd.Flags().Changed("server-index") || os.Getenv("MOCKCTL_SERVER_INDEX") != ""
		serveOpts.ErrorCodeSet = cmd.Flags().Changed("error-code") || os.Getenv("MOCKCTL_ERROR_CODE") != ""
		serveOpts.MaxCollectionRecordsSet = cmd.Flags().Changed("max-collection-records") || os.Getenv("MOCKCTL_MAX_COLLECTION_RECORDS") != ""

		if len(args) > 0 {
			serveOpts.SpecPath = args[0]
			serveOpts.ExtraSpecPaths = args[1:]
		}

		// Watching only makes sense for local files.
		if serveOpts.Watch {
			switch {
			case serveOpts.SpecPath == "-":
				fmt.Fprintln(os.Stderr, "ℹ️  Spec read from standard input (stdin). Live file watching is disabled.")
				serveOpts.Watch = false
			case strings.HasPrefix(serveOpts.SpecPath, "http://") || strings.HasPrefix(serveOpts.SpecPath, "https://"):
				fmt.Fprintln(os.Stderr, "ℹ️  Remote spec loaded from URL. Live file watching is disabled.")
				serveOpts.Watch = false
			}
		}

		if serveOpts.DryRun {
			hs, err := app.NewHeadlessServer(cmd.Context(), serveOpts)
			if err != nil {
				return err
			}
			fmt.Println("Routes defined in specification:")
			for _, ep := range hs.Endpoints() {
				fmt.Printf("  %-7s %s\n", ep.Method, ep.Path)
			}
			return nil
		}

		defer func() {
			if serveOpts.PidFile != "" {
				_ = os.Remove(serveOpts.PidFile)
			}
			if serveOpts.PortFile != "" {
				_ = os.Remove(serveOpts.PortFile)
			}
			if serveOpts.SocketPath != "" {
				_ = os.Remove(serveOpts.SocketPath)
			}
		}()

		hs, err := app.NewHeadlessServer(cmd.Context(), serveOpts)
		if err != nil {
			return err
		}

		printBanner(serveOpts, hs.AssignedPort(), hs.Endpoints())

		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		go func() {
			select {
			case <-sigCh:
				cancel()
			case <-ctx.Done():
			}
		}()

		restoreTTY := setupTTYRestore()
		defer restoreTTY()
		go runInteractiveTTY(ctx, hs, serveOpts, cancel)

		if err := hs.Start(ctx); err != nil {
			return err
		}
		if serveOpts.MinCoverage > 0 {
			rep := hs.Coverage().Report()
			if rep.CoveragePercentage < serveOpts.MinCoverage {
				return fmt.Errorf("API contract coverage %.1f%% is below required --min-coverage threshold %.1f%%", rep.CoveragePercentage, serveOpts.MinCoverage)
			}
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(serveCmd)
	serveCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return app.WrapExitCode(app.ExitFlagError, err)
	})

	flags := serveCmd.Flags()
	flags.IntVarP(&serveOpts.Port, "port", "p", 8080, "Port to bind (0 for random ephemeral port)")
	flags.BoolVar(&serveOpts.StrictPort, "strict-port", false, "Fail instead of auto-switching port if busy")
	flags.StringVarP(&serveOpts.Host, "host", "H", "127.0.0.1", "Host address to bind to")
	flags.BoolVarP(&serveOpts.Watch, "watch", "w", false, "Auto-reload on spec or child schema modifications")
	flags.StringVarP(&serveOpts.BasePath, "base-path", "b", "", "Custom prefix path override (e.g. /api/v1)")
	flags.IntVar(&serveOpts.ServerIndex, "server-index", 0, "Index of server in spec.servers list")
	flags.BoolVar(&serveOpts.DryRun, "dry-run", false, "Validate spec and print routes without starting server")
	flags.BoolVar(&serveOpts.NoCORS, "no-cors", false, "Disable permissive CORS headers")
	flags.IntVarP(&serveOpts.DelayMs, "delay", "d", 0, "Simulated latency in milliseconds")
	flags.IntVarP(&serveOpts.JitterMs, "jitter", "j", 0, "Latency jitter variance in milliseconds")
	flags.IntVarP(&serveOpts.ErrorRate, "error-rate", "e", 0, "Simulated error rate percentage (0-100)")
	flags.IntVar(&serveOpts.ErrorCode, "error-code", 500, "HTTP status code returned on simulated errors")
	flags.Int64Var(&serveOpts.Seed, "seed", 0, "Deterministic fake data seed")
	flags.BoolVar(&serveOpts.Strict, "strict", false, "Strict OpenAPI schema validation")
	flags.BoolVarP(&serveOpts.Quiet, "quiet", "q", false, "Suppress startup banner")
	flags.BoolVarP(&serveOpts.Verbose, "verbose", "v", false, "Print detailed logs and all routes")
	flags.StringVar(&serveOpts.PortFile, "port-file", "", "File path to write bound port number to on startup")
	flags.StringVar(&serveOpts.PidFile, "pid-file", "", "File path to write process ID to on startup")
	flags.StringVar(&serveOpts.CoverageFile, "coverage-file", "", "File path to output coverage report JSON")
	flags.Float64Var(&serveOpts.MinCoverage, "min-coverage", 0.0, "Minimum required contract test coverage percentage")
	flags.BoolVar(&serveOpts.ResetOnReload, "reset-on-reload", false, "Reset state store upon spec hot-reload")
	flags.StringVar(&serveOpts.LogFormat, "log-format", "pretty", "Log output format (pretty or json)")
	flags.StringVarP(&serveOpts.StateFile, "state-file", "s", "", "Path to state JSON file to preload on boot and auto-save on shutdown")
	flags.StringVar(&serveOpts.SeedFile, "seed-file", "", "Path to pristine immutable seed JSON fixture")
	flags.BoolVar(&serveOpts.ValidateFixtures, "validate-fixtures", false, "Validate preloaded fixtures against schemas on boot")
	flags.StringVar(&serveOpts.ProxyFallback, "proxy-fallback", "", "Upstream target URL for reverse proxying unmatched routes")
	flags.StringVar(&serveOpts.StaticDir, "static-dir", "", "Directory path to serve static assets from")
	flags.BoolVar(&serveOpts.SPA, "spa", false, "Enable Single Page Application HTML5 history rewrite fallback")
	flags.BoolVar(&serveOpts.Docs, "docs", false, "Enable embedded interactive OpenAPI documentation explorer")
	flags.StringVar(&serveOpts.WebhookTarget, "webhook-target", "", "Target URL to dispatch simulated callbacks/webhooks")
	flags.DurationVar(&serveOpts.WebhookDelay, "webhook-delay", 0, "Delay duration before dispatching simulated webhooks")
	flags.IntVar(&serveOpts.WebhookRetries, "webhook-retries", 3, "Retry attempts for failed webhook dispatches")
	flags.StringVar(&serveOpts.WebhookFormat, "webhook-format", "github", "Outbound webhook signature format profile (stripe, github, shopify, twilio)")
	flags.StringVar(&serveOpts.WebhookSecret, "webhook-secret", "", "Shared HMAC secret for verifying inbound webhooks")
	flags.StringVar(&serveOpts.WebhookSecretOld, "webhook-secret-old", "", "Retiring HMAC secret for dual-signing rotation")
	flags.DurationVar(&serveOpts.SSEHeartbeat, "sse-heartbeat", 15*time.Second, "SSE proxy keep-alive comment heartbeat interval")
	flags.Float64Var(&serveOpts.RateLimit, "rate-limit", 0, "Max requests per second rate limit (0 = disabled)")
	flags.IntVar(&serveOpts.RateLimitBurst, "rate-limit-burst", 0, "Max burst token capacity for rate limiting")
	flags.IntVar(&serveOpts.MaxPageSize, "max-page-size", 100, "Maximum allowed page size for collection pagination limit")
	flags.IntVar(&serveOpts.MaxCascadeDepth, "max-cascade-depth", 8, "Maximum traversal depth for cascading relational mutations")
	flags.IntVar(&serveOpts.MaxTreeDepth, "max-tree-depth", 10, "Maximum hierarchy depth for ?_format=tree responses")
	flags.BoolVar(&serveOpts.CaseInsensitiveRoutes, "case-insensitive-routes", false, "Match route paths case-insensitively")
	flags.BoolVar(&serveOpts.RejectDeprecatedProperties, "reject-deprecated-properties", false, "Reject requests with deprecated schema properties with 422")
	flags.BoolVar(&serveOpts.ValidateMutations, "validate-mutations", false, "Validate request bodies on stateful mutations in non-strict mode")
	flags.StringVar(&serveOpts.AllowedHosts, "allowed-hosts", "", "Comma-separated allowed HTTP Host / domain patterns")
	flags.StringVar(&serveOpts.SocketPath, "socket", "", "Unix domain socket file path to listen on (overrides TCP port)")
	flags.StringVar(&serveOpts.SuppressHeaders, "suppress-headers", "", "Comma-separated list of response headers to strip")
	flags.StringVar(&serveOpts.Throttle, "throttle", "", "Standardized network throttling preset (slow-3g, fast-3g, lte, offline)")
	flags.BoolVar(&serveOpts.StaticMode, "static", false, "Disable stateful mutations (idempotent mode)")
	flags.BoolVar(&serveOpts.EmptyStore, "empty", false, "Start collections with 0 records")
	flags.StringVar(&serveOpts.EnvFile, "env-file", "", "Path to custom .env file to load")
	flags.Int64Var(&serveOpts.MaxBodyBytes, "max-body-bytes", 10*1024*1024, "Max request body size in bytes")
	flags.BoolVar(&serveOpts.NoGzip, "no-gzip", false, "Disable automatic Gzip response compression")
	flags.StringSliceVar(&serveOpts.CustomHeaders, "header", nil, "Custom response header to inject (\"Key: Value\", repeatable)")
	flags.DurationVar(&serveOpts.MaxDuration, "max-duration", 0, "Max server run duration before auto-shutdown")
	flags.BoolVar(&serveOpts.CaseInsensitiveQuery, "case-insensitive-query", false, "Match URL query parameters case-insensitively")
	flags.IntVar(&serveOpts.CORSMaxAge, "cors-max-age", 86400, "Access-Control-Max-Age preflight cache duration in seconds")
	flags.StringVar(&serveOpts.CORSOrigins, "cors-origins", "", "Comma-separated whitelist of allowed CORS origins")
	flags.BoolVar(&serveOpts.CORSCredentials, "cors-credentials", true, "Reflect request Origin header for credentials")
	flags.StringVar(&serveOpts.CACertPath, "cacert", "", "Path to custom enterprise root CA certificate bundle file")
	flags.BoolVarP(&serveOpts.InsecureTLS, "insecure", "k", false, "Bypass TLS certificate verification")
	flags.StringVar(&serveOpts.AdminToken, "admin-token", "", "Local authorization token protecting /__mockctl/*")
	flags.BoolVar(&serveOpts.AdminAllowRemote, "admin-allow-remote", false, "Opt-in: allow non-loopback admin access (valid admin token still required, EDL-058)")
	flags.DurationVar(&serveOpts.SSEInterval, "sse-interval", 50*time.Millisecond, "Interval between simulated SSE stream chunks")
	flags.IntVar(&serveOpts.SSECount, "sse-count", 5, "Number of chunks to emit in simulated SSE streams before [DONE]")
	flags.IntVar(&serveOpts.MaxCollectionRecords, "max-collection-records", 10000, "Maximum entities per in-memory collection")
	flags.BoolVar(&serveOpts.ServerTiming, "server-timing", false, "Inject W3C Server-Timing headers")
	flags.BoolVar(&serveOpts.CacheSimulation, "cache-simulation", false, "Simulate HTTP cache Age headers from entity timestamps")
	flags.BoolVar(&serveOpts.LenientBasePath, "lenient-base-path", false, "Mount API routes at both spec base path prefix and root")
	flags.StringVar(&serveOpts.Locale, "locale", "en", "Default locale for localized fake data synthesis")
	flags.StringSliceVar(&serveOpts.TrustedProxies, "trusted-proxies", nil, "Comma-separated CIDR blocks of trusted reverse proxies")
	flags.BoolVar(&serveOpts.SecurityHeaders, "security-headers", false, "Inject standard web security headers")
	flags.BoolVar(&serveOpts.HSTS, "hsts", false, "Inject Strict-Transport-Security header")
	flags.StringSliceVar(&serveOpts.ServerVariables, "server-var", nil, "Template variable override for server URLs (\"key=value\", repeatable)")
}
