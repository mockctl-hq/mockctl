package shared

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

// CompoundUniqueError reports a compound unique constraint conflict while matching ErrConflict.
type CompoundUniqueError struct {
	Fields []string
	Values map[string]any
}

func (e *CompoundUniqueError) Error() string {
	return fmt.Sprintf("compound unique constraint violation on (%s)", strings.Join(e.Fields, ", "))
}

func (e *CompoundUniqueError) Unwrap() error { return ErrConflict }

// RelationalConflictError reports a foreign key restrict violation with structured metadata.
type RelationalConflictError struct {
	Collection string
	Count      int
}

func (e *RelationalConflictError) Error() string {
	return fmt.Sprintf("cannot delete parent record: %d dependent child record(s) exist in %s", e.Count, e.Collection)
}

func (e *RelationalConflictError) Unwrap() error { return ErrConflict }

// CascadeCycleError reports a relational cascade cycle or depth limit overflow while matching ErrConflict.
type CascadeCycleError struct {
	Target   string
	Depth    int
	MaxDepth int
}

func (e *CascadeCycleError) Error() string {
	return fmt.Sprintf("cascading foreign key operation aborted at '%s': depth %d exceeds limit (max: %d) or circular dependency detected", e.Target, e.Depth, e.MaxDepth)
}

func (e *CascadeCycleError) Unwrap() error { return ErrConflict }

// Sentinel Errors (Error Boundaries)
var (
	ErrNotFound       = errors.New("record not found")
	ErrAlreadyExists  = errors.New("resource already exists")
	ErrConflict       = errors.New("conflict: dependent child records exist")
	ErrLimitReached   = errors.New("collection size limit reached (OOM protection)")
	ErrInvalidPayload = errors.New("invalid payload structure")
	ErrDatabaseLocked = errors.New("database is locked by another process (read-only mode active)")
)

// StateStore defines the operations for the in-memory ephemeral database.
type StateStore interface {
	Insert(ctx context.Context, collection string, id string, payload map[string]any) error
	Get(ctx context.Context, collection string, id string) (map[string]any, error)
	List(ctx context.Context, collection string) ([]map[string]any, error)
	Update(ctx context.Context, collection string, id string, payload map[string]any) error
	Patch(ctx context.Context, collection string, id string, partial map[string]any) error
	Delete(ctx context.Context, collection string, id string) error
	Reset(ctx context.Context) error
}

// IndexedStateStore provides O(1) secondary index lookup capabilities (RFC 6.294).
type IndexedStateStore interface {
	IsIndexedField(collection, field string) bool
	FindByIndex(ctx context.Context, collection, field, value string) ([]map[string]any, bool)
}

// AtomicStateStore provides single-lock atomic mutations, uniqueness checks, bulk ops, and transactions.
type AtomicStateStore interface {
	InsertChecked(ctx context.Context, collection, id string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string) error
	UpdateChecked(ctx context.Context, collection, id string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string) error
	UpsertByField(ctx context.Context, collection, field, val string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string, idGen func() string) (string, bool, error)
	MutateUnderLock(ctx context.Context, collection, id string, mutator func(doc map[string]any) error) (map[string]any, error)
	BulkDelete(ctx context.Context, collection string, ids []string) (int, error)
	BulkPatch(ctx context.Context, collection string, patches []map[string]any) ([]map[string]any, error)
	RunTransaction(ctx context.Context, fn func(staged map[string]map[string]map[string]any) error) error
}

// SystemStore defines the operations for the persistent bbolt database.
type SystemStore interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key string, value string) error
	SaveAuthToken(ctx context.Context, token string) error
	GetAuthToken(ctx context.Context) (string, error)
	LogTelemetry(ctx context.Context, event string, data map[string]any) error
	GetTelemetryHistory(ctx context.Context, limit int) ([]map[string]any, error)
	SaveProject(ctx context.Context, name string, projectData []byte) error
	GetProject(ctx context.Context, name string) ([]byte, error)
	ListProjects(ctx context.Context) (map[string][]byte, error)
	DeleteProject(ctx context.Context, name string) error
	Close(ctx context.Context) error
}

type sessionContextKey struct{}

// ContextWithSession injects an isolated tenant session ID into the context.
func ContextWithSession(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, sessionID)
}

// SessionFromContext extracts the isolated tenant session ID from the context.
func SessionFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(sessionContextKey{}).(string); ok {
		return v
	}
	return ""
}

type deletePolicyContextKey struct{}

// ContextWithDeletePolicy attaches an onDelete policy ("restrict" or "set-null") to context.
func ContextWithDeletePolicy(ctx context.Context, policy string) context.Context {
	return context.WithValue(ctx, deletePolicyContextKey{}, policy)
}

// DeletePolicyFromContext extracts the onDelete policy from context.
func DeletePolicyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(deletePolicyContextKey{}).(string); ok {
		return v
	}
	return ""
}

type updatePolicyContextKey struct{}

// ContextWithUpdatePolicy attaches an onUpdate policy ("cascade", "restrict", or "set-null") to context.
func ContextWithUpdatePolicy(ctx context.Context, policy string) context.Context {
	return context.WithValue(ctx, updatePolicyContextKey{}, policy)
}

// UpdatePolicyFromContext extracts the onUpdate policy from context.
func UpdatePolicyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(updatePolicyContextKey{}).(string); ok {
		return v
	}
	return ""
}

type foreignKeysContextKey struct{}

// ContextWithForeignKeys attaches declared endpoint x-foreign-key mappings to context.
func ContextWithForeignKeys(ctx context.Context, fks map[string]string) context.Context {
	if len(fks) == 0 {
		return ctx
	}
	return context.WithValue(ctx, foreignKeysContextKey{}, fks)
}

// ForeignKeysFromContext extracts declared x-foreign-key mappings from context.
func ForeignKeysFromContext(ctx context.Context) map[string]string {
	if ctx == nil {
		return nil
	}
	if v, ok := ctx.Value(foreignKeysContextKey{}).(map[string]string); ok {
		return v
	}
	return nil
}

var configuredMaxCascadeDepth atomic.Int64

// SetMaxCascadeDepth configures the runtime cascade traversal depth limit.
func SetMaxCascadeDepth(d int) {
	if d > 0 {
		configuredMaxCascadeDepth.Store(int64(d))
	}
}

// GetMaxCascadeDepth returns the effective cascade depth limit (default 8).
func GetMaxCascadeDepth() int {
	if d := configuredMaxCascadeDepth.Load(); d > 0 {
		return int(d)
	}
	return 8
}
