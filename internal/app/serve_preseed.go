package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/data"
	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

func initServeStateStore(ctx context.Context, loaded *LoadedSpec, def *generator.RuntimeDefinition, vp shared.ValueProvider, opts ServeOptions, macroState *runtime.MacroState) (*storage.MemoryStateStore, error) {
	stateStore := storage.NewMemoryStateStore()
	if opts.MaxCollectionRecordsSet || opts.MaxCollectionRecords > 0 {
		stateStore.SetMaxRecords(opts.MaxCollectionRecords)
	}
	RegisterDocIndexes(stateStore, loaded.Doc)
	stateLoaded := false
	if opts.StateFile != "" {
		if err := LoadStateFixtureWithState(ctx, macroState, opts.StateFile, stateStore); err != nil {
			if errors.Is(err, os.ErrNotExist) && !opts.Quiet {
				(&slogLogger{}).Warn("State file not found; initializing with default seed records", "file", opts.StateFile)
			}
		} else {
			stateLoaded = true
		}
	}
	if opts.SeedFile != "" {
		_ = LoadStateFixtureWithState(ctx, macroState, opts.SeedFile, stateStore)
	}
	if !opts.EmptyStore && !stateLoaded && opts.SeedFile == "" {
		preSeedCollections(context.Background(), loaded, def, stateStore, vp, opts)
	}
	if opts.ValidateFixtures || (opts.Strict && (opts.StateFile != "" || opts.SeedFile != "")) {
		if err := ValidateStateFixtures(stateStore, def, opts.Strict || opts.ValidateFixtures); err != nil {
			return nil, WrapExitCode(ExitGeneralError, err)
		}
	}
	return stateStore, nil
}

func preSeedCollections(ctx context.Context, loaded *LoadedSpec, def *generator.RuntimeDefinition, store *storage.MemoryStateStore, vp shared.ValueProvider, opts ServeOptions) {
	if def == nil || store == nil {
		return
	}
	seedVal := opts.Seed
	if seedVal == 0 {
		seedVal = time.Now().UnixNano()
	}
	rng := rand.New(rand.NewSource(seedVal)) // #nosec G404 -- deterministic seeded pre-seed data
	builder := data.NewDefaultPayloadBuilder(vp)

	var paths []string
	for _, ep := range def.Endpoints {
		if ep.Method == http.MethodGet && !strings.HasPrefix(ep.Path, "/__mockctl") && !strings.Contains(ep.Path, "{") {
			paths = append(paths, ep.Path)
		}
	}
	sort.Strings(paths)

	for _, p := range paths {
		ep := def.Endpoints[http.MethodGet+" "+p]
		collection := strings.Trim(p, "/")
		if collection == "" {
			continue
		}
		if existing, err := store.List(ctx, collection); err == nil && len(existing) > 0 {
			continue
		}
		itemSchema := findCollectionItemSchema(loaded, p)
		tmplItems, isCollection := extractTemplateSeedItems(ep)
		if !isCollection && itemSchema == nil {
			continue
		}

		pkField, pkType := resolveSeedPK(def, ep, p)
		targetCount := 3 + rng.Intn(3)
		records := buildSeedRecords(ctx, vp, builder, itemSchema, tmplItems, targetCount, pkField, pkType)
		for _, rec := range records {
			idStr := fmt.Sprint(rec[pkField])
			_ = store.Insert(ctx, collection, idStr, rec)
		}
	}
}

func findCollectionItemSchema(loaded *LoadedSpec, path string) *spec.NormalizedSchema {
	if loaded == nil || loaded.Model == nil {
		return nil
	}
	for _, r := range loaded.Model.Routes {
		if r.Method == http.MethodGet && r.Path == path && (r.Status == 0 || r.Status == http.StatusOK) {
			ns, _ := r.SchemaRef.(*spec.NormalizedSchema)
			if ns == nil {
				return nil
			}
			if ns.Type == "array" && ns.Items != nil {
				return ns.Items
			}
			for _, k := range []string{"data", "items", "results", "records"} {
				if sub, ok := ns.Properties[k]; ok && sub != nil && sub.Type == "array" && sub.Items != nil {
					return sub.Items
				}
			}
		}
	}
	return nil
}

func extractTemplateSeedItems(ep generator.EndpointHandler) ([]map[string]any, bool) {
	tmpl, ok := ep.Responses[http.StatusOK]
	if !ok {
		return nil, false
	}
	var rawSlice []any
	switch body := tmpl.Body.(type) {
	case []any:
		rawSlice = body
	case map[string]any:
		for _, k := range []string{"data", "items", "results", "records"} {
			if s, ok := body[k].([]any); ok {
				rawSlice = s
				break
			}
		}
	default:
		return nil, false
	}
	if rawSlice == nil {
		return nil, false
	}
	var out []map[string]any
	for _, item := range rawSlice {
		if m, ok := item.(map[string]any); ok {
			out = append(out, storage.DeepCloneDoc(m))
		}
	}
	return out, true
}

func resolveSeedPK(def *generator.RuntimeDefinition, ep generator.EndpointHandler, path string) (string, string) {
	pk, pkType := ep.PrimaryKeyField, ep.PrimaryKeyType
	prefix := strings.TrimSuffix(path, "/") + "/{"
	for _, candidate := range def.Endpoints {
		if strings.HasPrefix(candidate.Path, prefix) && !strings.Contains(strings.TrimPrefix(candidate.Path, prefix), "/") {
			if pk == "" && candidate.PrimaryKeyField != "" {
				pk = candidate.PrimaryKeyField
			}
			if pkType == "" && candidate.PrimaryKeyType != "" {
				pkType = candidate.PrimaryKeyType
			}
			break
		}
	}
	if pk == "" {
		pk = "id"
	}
	return pk, pkType
}

func buildSeedRecords(ctx context.Context, vp shared.ValueProvider, builder *data.DefaultPayloadBuilder, itemSchema *spec.NormalizedSchema, tmplItems []map[string]any, target int, pkField, pkType string) []map[string]any {
	var records []map[string]any
	seen := make(map[string]bool)

	addUnique := func(doc map[string]any, idx int) {
		if doc == nil {
			return
		}
		rawPK, exists := doc[pkField]
		pkStr := fmt.Sprint(rawPK)
		if !exists || rawPK == nil || pkStr == "" || pkStr == "<nil>" || seen[pkStr] {
			if pkType == "integer" || pkType == "number" {
				nextNum := 1001 + idx
				for seen[fmt.Sprint(nextNum)] {
					nextNum++
				}
				doc[pkField] = nextNum
				pkStr = fmt.Sprint(nextNum)
			} else {
				newID := vp.GenerateUUID(ctx)
				doc[pkField] = newID
				pkStr = newID
			}
		}
		seen[pkStr] = true
		records = append(records, doc)
	}

	for i, item := range tmplItems {
		if len(records) >= target {
			break
		}
		addUnique(item, i)
	}

	for i := len(records); i < target; i++ {
		var nextDoc map[string]any
		if itemSchema != nil {
			if built, err := builder.BuildFromSchema(ctx, itemSchema); err == nil {
				if m, ok := built.(map[string]any); ok {
					nextDoc = m
				}
			}
		}
		if nextDoc == nil && len(tmplItems) > 0 {
			nextDoc = storage.DeepCloneDoc(tmplItems[0])
			delete(nextDoc, pkField)
		}
		if nextDoc == nil {
			nextDoc = map[string]any{}
		}
		addUnique(nextDoc, i)
	}
	return records
}
