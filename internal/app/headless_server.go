package app

import (
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

// HeadlessServer manages the runtime lifecycle of a standalone mock instance.
type HeadlessServer struct {
	logger          shared.Logger
	opts            ServeOptions
	listener        net.Listener
	assignedPort    int
	server          *http.Server
	gateway         *runtime.ProjectGateway
	stateStore      shared.StateStore
	memoryStore     *storage.MemoryStateStore
	seedSnapshot    map[string]map[string]map[string]any
	specWebhooks    map[string]spec.SchemaValidator
	journal         *RequestJournal
	chaos           shared.ChaosEvaluator
	coverageTracker *CoverageTracker
	promMetrics     *PrometheusMetrics
	eventBroker     *runtime.EventBroker
	vp              shared.ValueProvider
	watcher         *SpecWatcher
	endpoints       []project.EndpointHandler
	runtimeDef      *generator.RuntimeDefinition
	oauthFlows      []spec.OAuthFlowMeta
	webhooks        *WebhookDispatcher
	webhookSubs     *WebhookSubscriptionManager
	inboundWebhooks *InboundWebhookJournal
	overrideMgr     *OverrideManager
	webhookDLQ      *WebhookDLQ
	historyStore    *runtime.HistoryStore
	oauthTokenStore *runtime.OAuthTokenStore
	macroStateStore *runtime.MacroState
	clock           shared.Clock
	snapshotsMu     sync.RWMutex
	snapshots       map[string]NamedSnapshot
	rawSpecBytes    []byte
	multiSpecs      map[string][]byte
	stopCh          chan struct{}
	shutdownOnce    sync.Once
	startTime       time.Time
	draining        atomic.Bool
	reloading       atomic.Bool
	verbose         atomic.Bool
	mu              sync.RWMutex
}
