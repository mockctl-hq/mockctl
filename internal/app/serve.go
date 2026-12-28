package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/data"
	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// NewHeadlessServer initializes all mock components and binds the TCP port.
func NewHeadlessServer(ctx context.Context, opts ServeOptions) (*HeadlessServer, error) {
	if err := opts.Validate(); err != nil {
		return nil, WrapExitCode(ExitFlagError, err)
	}
	// EDL-058 token resolution: flag/env (in opts) > ~/.mockctl/admin.token.
	resolveServeAdminToken(&opts)
	// Resolve the rotated webhook secret once at startup (config edge);
	// request handlers must not read env per-request (PKS-028 §7).
	if opts.WebhookSecretOld == "" {
		opts.WebhookSecretOld = os.Getenv("MOCKCTL_WEBHOOK_SECRET_OLD")
	}

	loader := NewSpecLoader()
	loader.ServerVars = opts.ServerVars()
	loader.ServerIndex = opts.ServerIndex
	loader.ServerIndexSet = opts.ServerIndexSet
	loader.BasePathOverride = opts.BasePath
	loader.Strict = opts.Strict
	loader.CACertFile = opts.CACertPath
	loader.InsecureTLS = opts.InsecureTLS
	loader.ExtraPaths = opts.ExtraSpecPaths

	loaded, err := loader.Load(ctx, opts.SpecPath)
	if err != nil {
		return nil, err
	}

	if loaded.Doc != nil && len(loaded.Doc.Servers) > 0 {
		if selected := SelectSpecServer(loaded.Doc.Servers, opts.ServerIndex, opts.ServerIndexSet); selected != nil {
			if err := ValidateServerVariables(selected.Variables, opts.ServerVars()); err != nil {
				return nil, WrapExitCode(ExitFlagError, err)
			}
		}
	}

	sharedMacroState := runtime.NewMacroState()
	if opts.Seed != 0 {
		sharedMacroState.Seed(opts.Seed)
	}

	vp := data.NewSeededFakeValueProvider(opts.Seed)
	clock := opts.Clock
	if clock == nil {
		clock = shared.NewRealClock()
	}
	chaos := runtime.NewStandardChaosEvaluator(clock)
	if opts.ErrorCodeSet && opts.ErrorCode == 0 {
		chaos.SetDisconnectOnZero(true)
	}
	if opts.ErrorRate > 0 || opts.DelayMs > 0 || opts.JitterMs > 0 {
		chaos.UpdateConfigWithJitter(context.Background(), true, opts.ErrorRate, opts.DelayMs, opts.JitterMs, opts.ErrorCode)
	}

	logger := &slogLogger{}
	gen := generator.NewMockGenerator(logger, vp)
	def, err := gen.Generate(context.Background(), loaded.Model, nil)
	if err != nil {
		return nil, WrapExitCode(ExitSpecSyntaxError, fmt.Errorf("failed to generate mock definition: %w", err))
	}

	stateStore, err := initServeStateStore(ctx, loaded, def, vp, opts, sharedMacroState)
	if err != nil {
		return nil, err
	}

	eventBroker := runtime.NewEventBroker()
	engine := runtime.NewRuntimeEngine(logger, def, stateStore, chaos, vp, clock, eventBroker, "headless")
	sharedHistoryStore := runtime.NewHistoryStore()
	engine.SetHistoryStore(sharedHistoryStore)
	sharedOAuthTokens := runtime.NewOAuthTokenStore()
	sharedOAuthTokens.SetClock(clock)
	engine.SetOAuthTokens(sharedOAuthTokens)
	engine.SetMacroState(sharedMacroState)
	configureRuntimeEngine(engine, opts)
	gateway := runtime.NewProjectGateway()
	gateway.SetStrictValidation(opts.Strict)
	gateway.SetValidateMutations(opts.ValidateMutations)
	gateway.SetLenientBasePath(opts.LenientBasePath)
	gateway.SetDefaultEngine("headless", engine, loaded.BasePath)
	syncGatewayOAuthMirrorPaths(gateway, def)

	var ops []string
	if loaded.Model != nil {
		for _, r := range loaded.Model.Routes {
			ops = append(ops, r.Method+" "+r.Path)
		}
	}
	tracker := NewCoverageTracker(ops)

	var epList []project.EndpointHandler
	for _, ep := range def.Endpoints {
		epList = append(epList, project.EndpointHandler{
			Method:              ep.Method,
			Path:                ep.Path,
			OperationID:         ep.OperationID,
			Summary:             ep.Summary,
			Tags:                ep.Tags,
			ServiceName:         ep.ServiceName,
			Callbacks:           ep.Callbacks,
			CallbackSpecs:       buildProjectCallbacks(ep.CallbackSpecs),
			PrimaryKeyField:     ep.PrimaryKeyField,
			WebhookFormat:       ep.WebhookFormat,
			ForeignKeys:         ep.ForeignKeys,
			DeprecatedOperation: ep.DeprecatedOperation,
		})
	}

	journal := NewRequestJournal()

	var fallbackHandler http.Handler
	fuzzyFallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buildFuzzy404Response(w, r, epList)
	})

	if opts.ProxyFallback != "" {
		if proxyH, pErr := NewProxyFallbackHandler(opts.ProxyFallback, opts.InsecureTLS, opts.CACertPath); pErr == nil {
			fallbackHandler = proxyH
		}
	} else {
		fallbackHandler = fuzzyFallback
	}

	if opts.StaticDir != "" {
		fallbackHandler = NewStaticFallbackHandler(opts.StaticDir, opts.SPA, fallbackHandler)
	}

	if fallbackHandler != nil {
		gateway.SetFallbackHandler(fallbackHandler)
	}

	webhookDLQ := NewWebhookDLQ(100)
	webhookDLQ.SetClock(clock)
	webhooks := NewWebhookDispatcher(opts.WebhookTarget, opts.WebhookDelay, opts.WebhookRetries)
	webhooks.SetDLQ(webhookDLQ)
	webhooks.SetTLS(opts.InsecureTLS, opts.CACertPath)
	if opts.WebhookFormat != "" {
		webhooks.SetFormat(opts.WebhookFormat)
	}

	var handler http.Handler = gateway
	handler = webhookCallbackMiddleware(webhooks, epList)(handler)
	handler = methodOverrideMiddleware(handler)
	handler = caseInsensitiveRoutingMiddleware(opts, def.Endpoints)(handler)
	handler = slowDripMiddleware(handler)
	handler = sessionMiddleware(handler)
	handler = rateLimitMiddleware(opts.RateLimit, opts.RateLimitBurst)(handler)
	handler = operationRateLimitMiddleware(def.Endpoints)(handler)
	handler = dynamicCookieMiddleware(handler)
	handler = serverTimingMiddleware(opts.ServerTiming)(handler)
	handler = cacheSimulationMiddleware(opts.CacheSimulation)(handler)
	handler = tracingMiddleware(handler)
	handler = headMiddleware(handler)
	handler = cleanPathMiddleware(handler)
	handler = antiCacheMiddleware(handler)
	handler = keepAliveMiddleware(handler)
	handler = customHeadersMiddleware(opts.CustomHeaders)(handler)
	handler = securityHeadersMiddleware(opts)(handler)
	handler = corsMiddleware(opts, epList)(handler)
	overrideMgr := NewOverrideManager()
	handler = transientOverridesMiddleware(overrideMgr, sharedMacroState)(handler)
	handler = preferAndQueryMiddleware(handler)
	if !opts.NoGzip {
		handler = mockctlGzipMiddleware(5)(handler)
	} else {
		handler = rejectUnacceptableEncodingMiddleware()(handler)
	}
	handler = earlyHintsMiddleware(handler)
	handler = throttleMiddleware(opts)(handler)
	handler = redirectSimulationMiddleware()(handler)
	handler = digestValidationMiddleware(opts.Strict, handler)
	handler = allowedHostsMiddleware(opts.AllowedHosts, handler)
	if opts.Strict && loaded.Doc != nil && len(loaded.Doc.Servers) > 0 {
		selected := SelectSpecServer(loaded.Doc.Servers, opts.ServerIndex, opts.ServerIndexSet)
		rawURL := loaded.ServerURL
		if rawURL == "" && selected != nil {
			rawURL = selected.URL
		}
		if selected != nil && len(selected.Variables) > 0 && strings.Contains(rawURL, "{") {
			handler = hostVariableValidationMiddleware(rawURL, selected.Variables, handler)
		}
	}
	handler = suppressHeadersMiddleware(opts.SuppressHeaders, handler)
	handler = operationSuppressHeadersMiddleware(def.Endpoints, handler)
	var promEps []PrometheusEndpoint
	if loaded.Model != nil {
		for _, r := range loaded.Model.Routes {
			promEps = append(promEps, PrometheusEndpoint{Method: r.Method, Path: r.Path})
		}
	}
	promMetrics := NewPrometheusMetrics(promEps)
	handler = prometheusMetricsMiddleware(promMetrics)(handler)
	handler = coverageMiddleware(tracker)(handler)
	handler = journalMiddlewareWithEndpoints(journal, epList)(handler)
	handler = webSocketUpgradeMiddleware(handler)
	handler = smugglingGuardMiddleware(opts.Strict, handler)
	handler = uriLengthGuardMiddleware(8192)(handler)
	handler = methodValidationMiddleware(handler)
	handler = localeNegotiationMiddleware(opts.Locale, handler)
	handler = trustedProxyMiddleware(opts.TrustedProxies, logger, handler)
	handler = chaosFaultMiddleware(handler)

	stopCh := make(chan struct{})

	webhookSubs := NewWebhookSubscriptionManager()
	inboundWebhooks := NewInboundWebhookJournal()
	hs := &HeadlessServer{
		logger:          logger,
		opts:            opts,
		gateway:         gateway,
		stateStore:      stateStore,
		memoryStore:     stateStore,
		seedSnapshot:    stateStore.GetSnapshot(),
		specWebhooks:    def.Webhooks,
		journal:         journal,
		chaos:           chaos,
		coverageTracker: tracker,
		promMetrics:     promMetrics,
		eventBroker:     eventBroker,
		vp:              vp,
		endpoints:       epList,
		runtimeDef:      def,
		oauthFlows:      def.OAuthFlows,
		webhooks:        webhooks,
		webhookSubs:     webhookSubs,
		inboundWebhooks: inboundWebhooks,
		overrideMgr:     overrideMgr,
		webhookDLQ:      webhookDLQ,
		historyStore:    sharedHistoryStore,
		oauthTokenStore: sharedOAuthTokens,
		macroStateStore: sharedMacroState,
		clock:           clock,
		snapshots:       make(map[string]NamedSnapshot),
		rawSpecBytes:    loaded.RawData,
		multiSpecs:      loaded.MultiSpecs,
		stopCh:          stopCh,
		startTime:       time.Now(),
	}

	gateway.SetManagementHandler(buildManagementHandler(hs))
	// EDL-062: spec-defined OAuth mirror paths are mock surface — they get
	// their own handler with no admin guard (the app under test calls them).
	oauthMirrorMux := http.NewServeMux()
	registerOAuthMirrorRoutes(oauthMirrorMux, hs)
	gateway.SetOAuthMirrorHandler(oauthMirrorMux)
	hs.verbose.Store(opts.Verbose)
	handler = statefulWebhookTriggerMiddleware(hs)(handler)
	handler = decompressBodyMiddleware(opts.Strict, opts.MaxBodyBytes)(handler)
	handler = maxBodyBytesMiddleware(opts.MaxBodyBytes)(handler)
	handler = accessLogMiddleware(hs)(handler)
	handler = expect100ContinueMiddlewareWithLimit(opts.MaxBodyBytes, handler)
	// Top-level panic recovery (PKS-028 §3.5): outermost so any inner panic
	// (including telemetry re-panics) becomes a safe 500, never a crash.
	handler = recoveryMiddleware(handler, logger)

	if opts.Watch && !loaded.IsRemote && !loaded.IsStdin {
		hs.watcher = NewSpecWatcher(loaded.CanonicalPath, loaded.Dependencies, 150*time.Millisecond, func() {
			if err := hs.Reload(context.Background()); err != nil {
				logger.Error("Hot-Reload Error (keeping active routes)", err)
			}
		})
	}

	if opts.DryRun {
		return hs, nil
	}

	ln, port, err := acquireSocketOrTCPListener(opts.SocketPath, opts.Host, opts.Port, opts.StrictPort, os.Getenv("MOCKCTL_FD"))
	if err != nil {
		// Release resources created before the listener was bound.
		close(stopCh)
		eventBroker.Stop()
		return nil, err
	}
	hs.listener = newTLSSniffingListener(ln, port)
	hs.assignedPort = port
	webhooks.SetSelfPort(port)

	// Background workers start only once the server is actually going to serve.
	startSnapshotSignalListener(stopCh, stateStore)
	stateStore.StartTTLSweeper(stopCh, time.Second)
	startReloadSignalListener(hs, stopCh)
	startZeroDowntimeRestartListener(hs, stopCh)
	configureWebhookDispatcher(webhooks, opts, journal, stopCh, 0)

	if opts.PortFile != "" {
		_ = shared.WriteFileAtomic(opts.PortFile, []byte(fmt.Sprintf("%d\n", port)), 0600)
	}
	if opts.PidFile != "" {
		_ = shared.WriteFileAtomic(opts.PidFile, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0600)
	}

	writeTimeout := time.Duration(opts.DelayMs)*time.Millisecond + 30*time.Second
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true) // plaintext HTTP/2 (h2c) support
	hs.server = &http.Server{
		Handler:                      handler,
		Protocols:                    protocols,
		DisableGeneralOptionsHandler: true,             // let the gateway answer OPTIONS * with 204 + Allow
		ReadTimeout:                  30 * time.Second, // PKS-028 §14 (V3-028-01)
		ReadHeaderTimeout:            5 * time.Second,
		IdleTimeout:                  120 * time.Second,
		WriteTimeout:                 writeTimeout,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, rawConnContextKey, c)
		},
	}

	return hs, nil
}
