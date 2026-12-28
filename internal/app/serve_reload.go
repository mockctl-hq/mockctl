package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/data"
	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

// ResetToSeed clears all volatile state, secondary indexes, and restores seed/state fixtures.
func (s *HeadlessServer) ResetToSeed(ctx context.Context) error {
	if s.memoryStore == nil {
		return fmt.Errorf("state store unavailable")
	}
	if sess := shared.SessionFromContext(ctx); sess != "" {
		s.memoryStore.ResetSession(sess, s.seedSnapshot)
		if s.journal != nil {
			s.journal.ClearSession(sess)
		}
		return nil
	}
	s.macroState().ResetSequences()
	if err := s.memoryStore.Reset(ctx); err != nil {
		return err
	}
	s.history().Reset()
	if len(s.seedSnapshot) > 0 {
		s.memoryStore.LoadSnapshot(s.seedSnapshot)
	} else if s.opts.SeedFile != "" {
		if err := LoadStateFixtureWithState(ctx, s.macroState(), s.opts.SeedFile, s.memoryStore); err != nil {
			return err
		}
	} else if s.opts.StateFile != "" {
		if err := LoadStateFixtureWithState(ctx, s.macroState(), s.opts.StateFile, s.memoryStore); err != nil {
			return err
		}
	}
	if s.opts.Seed != 0 {
		s.macroState().Seed(s.opts.Seed)
		// The primary-key value provider is intentionally not rewound: the
		// restored seed snapshot already holds its earlier UUIDs, so restarting
		// that sequence would generate duplicate primary keys.
	}
	return nil
}

// ResetCollectionToSeed clears a single collection and restores its initial seeded records.
func (s *HeadlessServer) ResetCollectionToSeed(ctx context.Context, targetCol string) error {
	if s.memoryStore == nil {
		return fmt.Errorf("state store unavailable")
	}
	s.memoryStore.ResetCollectionWithContext(ctx, targetCol)
	if s.opts.EmptyStore {
		return nil
	}
	src := s.seedSnapshot
	if len(src) == 0 && s.opts.SeedFile != "" {
		tmp := storage.NewMemoryStateStore()
		if err := LoadStateFixtureWithState(ctx, s.macroState(), s.opts.SeedFile, tmp); err == nil {
			src = tmp.GetSnapshot()
		}
	}
	for col, docs := range src {
		if col == targetCol || (!strings.Contains(targetCol, "/") && strings.HasSuffix(col, "/"+targetCol)) {
			for id, doc := range docs {
				_ = s.memoryStore.Insert(ctx, col, id, storage.DeepCloneDoc(doc))
			}
		}
	}
	return nil
}

// Reload parses the specification from disk and atomically swaps the router without downtime.
func (s *HeadlessServer) Reload(ctx context.Context) error {
	startReload := time.Now()
	s.reloading.Store(true)
	defer s.reloading.Store(false)
	loader := NewSpecLoader()
	loader.ServerVars = s.opts.ServerVars()
	loader.ServerIndex = s.opts.ServerIndex
	loader.ServerIndexSet = s.opts.ServerIndexSet
	loader.BasePathOverride = s.opts.BasePath
	loader.Strict = s.opts.Strict
	loader.CACertFile = s.opts.CACertPath
	loader.InsecureTLS = s.opts.InsecureTLS
	loader.ExtraPaths = s.opts.ExtraSpecPaths

	loaded, err := loader.Load(ctx, s.opts.SpecPath)
	if err != nil {
		return fmt.Errorf("failed to reload specification: %w", err)
	}

	if s.opts.Seed != 0 {
		s.macroState().Seed(s.opts.Seed)
	}
	vp := s.vp
	if vp == nil {
		vp = data.NewSeededFakeValueProvider(s.opts.Seed)
	}
	clock := shared.NewRealClock()
	chaos := s.chaos
	if chaos == nil {
		std := runtime.NewStandardChaosEvaluator(clock)
		if s.opts.ErrorCodeSet && s.opts.ErrorCode == 0 {
			std.SetDisconnectOnZero(true)
		}
		if s.opts.ErrorRate > 0 || s.opts.DelayMs > 0 || s.opts.JitterMs > 0 {
			std.UpdateConfigWithJitter(ctx, true, s.opts.ErrorRate, s.opts.DelayMs, s.opts.JitterMs, s.opts.ErrorCode)
		}
		chaos = std
		s.chaos = std
	}

	logger := &slogLogger{}
	gen := generator.NewMockGenerator(logger, vp)
	def, err := gen.Generate(ctx, loaded.Model, nil)
	if err != nil {
		return fmt.Errorf("failed to generate definition on reload: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.memoryStore != nil {
		RegisterDocIndexes(s.memoryStore, loaded.Doc)
	}
	if s.opts.ResetOnReload && s.memoryStore != nil {
		_ = s.memoryStore.RunTransaction(ctx, func(staged map[string]map[string]map[string]any) error {
			for k := range staged {
				delete(staged, k)
			}
			src := s.seedSnapshot
			if len(src) == 0 && s.opts.SeedFile != "" {
				tmp := storage.NewMemoryStateStore()
				if err := LoadStateFixtureWithState(ctx, s.macroState(), s.opts.SeedFile, tmp); err != nil {
					return err
				}
				src = tmp.GetSnapshot()
			}
			for coll, docs := range src {
				staged[coll] = make(map[string]map[string]any, len(docs))
				for id, doc := range docs {
					staged[coll][id] = storage.DeepCloneDoc(doc)
				}
			}
			return nil
		})
		if !s.opts.EmptyStore && s.opts.SeedFile == "" {
			preSeedCollections(ctx, loaded, def, s.memoryStore, vp, s.opts)
			s.seedSnapshot = s.memoryStore.GetSnapshot()
		}
		if !s.opts.Quiet {
			s.log().Info("Reset-on-Reload: in-memory database cleanly reset and re-seeded")
		}
	}

	engine := runtime.NewRuntimeEngine(logger, def, s.stateStore, chaos, vp, clock, s.eventBroker, "headless")
	configureRuntimeEngine(engine, s.opts)
	s.specWebhooks = def.Webhooks
	s.rawSpecBytes = loaded.RawData
	s.multiSpecs = loaded.MultiSpecs
	s.gateway.SetStrictValidation(s.opts.Strict)
	s.gateway.SetValidateMutations(s.opts.ValidateMutations)
	s.gateway.SetLenientBasePath(s.opts.LenientBasePath)
	s.gateway.SetDefaultEngine("headless", engine, loaded.BasePath)
	syncGatewayOAuthMirrorPaths(s.gateway, def)
	s.runtimeDef = def
	s.oauthFlows = def.OAuthFlows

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
	beforeEndpoints := append([]project.EndpointHandler(nil), s.endpoints...)
	s.endpoints = epList
	if len(beforeEndpoints) > 0 && !s.opts.Quiet {
		added, modified, removed := computeRouteDelta(beforeEndpoints, epList)
		if added > 0 || modified > 0 || removed > 0 || s.IsVerbose() {
			s.log().Info("Hot-Reload: spec updated", "added", added, "modified", modified, "removed", removed, "reload_ms", time.Since(startReload).Milliseconds())
		}
	}

	if s.promMetrics != nil && loaded.Model != nil {
		promEps := make([]PrometheusEndpoint, 0, len(loaded.Model.Routes))
		for _, r := range loaded.Model.Routes {
			promEps = append(promEps, PrometheusEndpoint{Method: r.Method, Path: r.Path})
		}
		s.promMetrics.UpdateEndpoints(promEps)
	}

	if s.watcher != nil {
		s.watcher.UpdateDependencies(loaded.Dependencies)
	}

	return nil
}

func configureRuntimeEngine(engine *runtime.RuntimeEngine, opts ServeOptions) {
	if engine == nil {
		return
	}
	engine.SetSSEConfig(opts.SSECount, opts.SSEInterval)
	engine.SetSSEHeartbeat(opts.SSEHeartbeat)
	engine.SetMaxPageSize(opts.MaxPageSize)
	engine.SetMaxBodyBytes(opts.MaxBodyBytes)
	engine.SetStaticMode(opts.StaticMode)
	engine.SetEmptyStore(opts.EmptyStore)
	if opts.RejectDeprecatedProperties {
		engine.SetRejectDeprecated(true)
	}
	if opts.CaseInsensitiveQuery {
		engine.SetCaseInsensitiveQuery(true)
	}
	if opts.MaxCascadeDepth > 0 {
		shared.SetMaxCascadeDepth(opts.MaxCascadeDepth)
	}
	if opts.MaxTreeDepth > 0 {
		runtime.SetMaxTreeDepth(opts.MaxTreeDepth)
	}
}
