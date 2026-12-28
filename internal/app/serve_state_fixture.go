package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

const maxDecompressedFixtureBytes = 50 * 1024 * 1024

// ReadFixtureBytes reads and transparently decompresses gzip fixture files (RFC 6.247).
func ReadFixtureBytes(filePath string) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(filePath)
	if err != nil {
		resolved = filepath.Clean(filePath)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(resolved, ".gz") || (len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b) {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to decompress gzip fixture %s: %w", filePath, err)
		}
		defer func() { _ = gz.Close() }()
		return io.ReadAll(io.LimitReader(gz, maxDecompressedFixtureBytes))
	}
	return data, nil
}

// WriteFixtureBytes writes data and transparently compresses with gzip if .gz extension is present (RFC 6.247).
func WriteFixtureBytes(filePath string, data []byte) error {
	if strings.HasSuffix(filePath, ".gz") {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(data); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		data = buf.Bytes()
	}
	return shared.WriteFileAtomic(filePath, data, 0600)
}

// WriteStateJSON writes JSON data, streaming gzip if Accept-Encoding includes gzip.
func WriteStateJSON(w http.ResponseWriter, r *http.Request, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		runtime.MergeVaryHeader(w, "Accept-Encoding")
		w.WriteHeader(status)
		gz := gzip.NewWriter(w)
		_ = json.NewEncoder(gz).Encode(data)
		_ = gz.Close()
		return
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

type maxBytesLimitReader struct {
	r     io.Reader
	limit int64
	read  int64
}

func (l *maxBytesLimitReader) Read(p []byte) (int, error) {
	if l.read >= l.limit {
		var tmp [1]byte
		if n, err := l.r.Read(tmp[:]); n > 0 || (err == nil && n > 0) {
			return 0, &http.MaxBytesError{Limit: l.limit}
		}
		return 0, io.EOF
	}
	rem := l.limit - l.read
	if int64(len(p)) > rem {
		p = p[:rem]
	}
	n, err := l.r.Read(p)
	l.read += int64(n)
	return n, err
}

// ReadStateBody returns an io.Reader, decompressing gzip if Content-Encoding is gzip and enforcing max bytes.
func ReadStateBody(r *http.Request, maxBytes ...int64) (io.Reader, error) {
	limit := int64(maxDecompressedFixtureBytes)
	if len(maxBytes) > 0 && maxBytes[0] > 0 && maxBytes[0] < limit {
		limit = maxBytes[0]
	}
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, err
		}
		return &maxBytesLimitReader{r: gz, limit: limit}, nil
	}
	return &maxBytesLimitReader{r: r.Body, limit: limit}, nil
}

// LoadStateFixture reads a state JSON file and populates the in-memory store.
func LoadStateFixture(filePath string, store *storage.MemoryStateStore) error {
	return LoadStateFixtureWithState(context.Background(), nil, filePath, store)
}

// LoadStateFixtureWithState is LoadStateFixture evaluating macros on an
// explicit per-server macro state (Batch 4; nil = default state).
func LoadStateFixtureWithState(ctx context.Context, state *runtime.MacroState, filePath string, store *storage.MemoryStateStore) error {
	if filePath == "" || store == nil {
		return nil
	}

	data, err := ReadFixtureBytes(filePath)
	if err != nil {
		return fmt.Errorf("failed to read state fixture %s: %w", filePath, err)
	}

	// Try format 1: map[collection]map[id]document
	var mapFormat map[string]map[string]map[string]any
	decMap := json.NewDecoder(bytes.NewReader(data))
	decMap.UseNumber()
	if err := decMap.Decode(&mapFormat); err == nil && len(mapFormat) > 0 {
		for col, docs := range mapFormat {
			for id, doc := range docs {
				if evaluated, ok := runtime.EvaluateMacrosWithState(state, doc, nil).(map[string]any); ok {
					mapFormat[col][id] = evaluated
				}
			}
		}
		store.LoadSnapshot(mapFormat)
		return nil
	}

	// Try format 2: map[collection][]document
	var listFormat map[string][]map[string]any
	decList := json.NewDecoder(bytes.NewReader(data))
	decList.UseNumber()
	if err := decList.Decode(&listFormat); err == nil {
		snapshot := make(map[string]map[string]map[string]any)
		for col, docs := range listFormat {
			snapshot[col] = make(map[string]map[string]any)
			for idx, doc := range docs {
				if evaluated, ok := runtime.EvaluateMacrosWithState(state, doc, nil).(map[string]any); ok {
					doc = evaluated
				}
				var rawID any
				if v, exists := doc["id"]; exists && v != nil {
					rawID = v
				} else {
					for k, v := range doc {
						if strings.HasSuffix(strings.ToLower(k), "id") && v != nil {
							rawID = v
							break
						}
					}
				}
				var idStr string
				if rawID != nil {
					switch v := rawID.(type) {
					case string:
						idStr = v
					case json.Number:
						idStr = v.String()
					case float64:
						if v == float64(int64(v)) {
							idStr = strconv.FormatInt(int64(v), 10)
						} else {
							idStr = strconv.FormatFloat(v, 'f', -1, 64)
						}
					default:
						idStr = fmt.Sprint(v)
					}
				}
				if idStr == "" {
					idStr = fmt.Sprintf("rec_%d", idx+1)
				}
				if _, ok := doc["id"]; !ok {
					doc["id"] = idStr
				}
				snapshot[col][idStr] = doc
			}
		}
		store.LoadSnapshot(snapshot)
		return nil
	}

	return fmt.Errorf("unrecognized fixture format in %s", filePath)
}

// SaveStateFixture writes active in-memory collections to a JSON file.
func SaveStateFixture(filePath string, store *storage.MemoryStateStore) error {
	if filePath == "" || store == nil {
		return nil
	}

	snapshot := store.GetSnapshot()
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal state snapshot: %w", err)
	}
	return WriteFixtureBytes(filePath, data)
}

// DumpSnapshot creates an instant on-disk snapshot of in-memory collections.
func DumpSnapshot(store *storage.MemoryStateStore, outDir string) (string, error) {
	if store == nil {
		return "", fmt.Errorf("store is nil")
	}

	if outDir == "" {
		outDir = "."
	}

	timestamp := time.Now().UTC().Format("20060102-150405")
	filename := fmt.Sprintf("mockctl-snapshot-%s.json", timestamp)
	targetPath := filepath.Join(outDir, filename)

	if err := SaveStateFixture(targetPath, store); err != nil {
		return "", err
	}
	return targetPath, nil
}

// ValidateStateFixtures validates all records in memory state store against matching endpoint schemas (RFC 6.230).
func ValidateStateFixtures(store *storage.MemoryStateStore, def *generator.RuntimeDefinition, strict bool) error {
	if store == nil || def == nil {
		return nil
	}
	snapshot := store.GetSnapshot()
	if len(snapshot) == 0 {
		return nil
	}

	for col, records := range snapshot {
		var validator spec.SchemaValidator
		for _, ep := range def.Endpoints {
			normPath := strings.TrimPrefix(ep.Path, "/")
			if (strings.HasSuffix(normPath, col) || strings.HasSuffix(col, normPath)) && ep.RequestValidator != nil {
				validator = ep.RequestValidator
				break
			}
		}
		if validator == nil {
			continue
		}

		idx := 0
		for _, doc := range records {
			idx++
			docBytes, err := json.Marshal(doc)
			if err != nil {
				continue
			}
			if valErr := validator.ValidateJSON(docBytes); valErr != nil {
				if strict {
					return fmt.Errorf("❌ [Fixture Validation Error] Corrupted initial fixture in collection '%s' [Index %d]: %w\nAborting startup. Fix fixtures or start without --strict.", col, idx, valErr)
				}
				(&slogLogger{}).Warn("Fixture Warning: record violates contract schema", "collection", col, "index", idx, "error", valErr)
			}
		}
	}
	return nil
}
