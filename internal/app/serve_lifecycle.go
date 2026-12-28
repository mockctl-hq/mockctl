package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

// Start runs the HTTP server listener and blocks until context cancellation or error.
func (s *HeadlessServer) Start(ctx context.Context) error {
	if s.opts.DryRun || s.server == nil || s.listener == nil {
		return nil
	}

	if s.watcher != nil {
		go s.watcher.Start(ctx)
	}

	errCh := make(chan error, 1)
	go func() {
		if err := s.server.Serve(s.listener); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	if s.opts.MaxDuration > 0 {
		time.AfterFunc(s.opts.MaxDuration, func() {
			_ = s.Shutdown(context.Background())
		})
	}

	select {
	case <-ctx.Done():
		return s.Shutdown(context.Background())
	case <-s.stopCh:
		return nil
	case err := <-errCh:
		return err
	}
}

// Shutdown gracefully terminates the HTTP server and performs cleanup.
func (s *HeadlessServer) Shutdown(ctx context.Context) error {
	var shutdownErr error
	s.shutdownOnce.Do(func() {
		s.draining.Store(true)
		close(s.stopCh)
		if s.watcher != nil {
			s.watcher.Stop()
		}
		if s.server != nil {
			sCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			shutdownErr = s.server.Shutdown(sCtx)
		}
		if s.opts.PortFile != "" {
			_ = os.Remove(s.opts.PortFile)
		}
		if s.opts.PidFile != "" {
			_ = os.Remove(s.opts.PidFile)
		}
		if s.opts.SocketPath != "" {
			_ = os.Remove(s.opts.SocketPath)
		}
		if s.opts.StateFile != "" && s.memoryStore != nil {
			_ = SaveStateFixture(s.opts.StateFile, s.memoryStore)
		}
		if s.coverageTracker != nil {
			rep := s.coverageTracker.Report()
			if !s.opts.Quiet {
				s.log().Info("Contract Coverage", "percentage", rep.CoveragePercentage, "operations_hit", rep.CoveredOperations, "total_operations", rep.TotalOperations)
			}
			if s.opts.CoverageFile != "" {
				if data, err := json.MarshalIndent(rep, "", "  "); err == nil {
					_ = os.WriteFile(s.opts.CoverageFile, data, 0600)
				}
			}
		}
		if s.eventBroker != nil {
			s.eventBroker.Stop()
		}
	})
	return shutdownErr
}

// AssignedPort returns the bound TCP port.
func (s *HeadlessServer) AssignedPort() int {
	return s.assignedPort
}

// Endpoints returns the list of generated endpoints.
func (s *HeadlessServer) Endpoints() []project.EndpointHandler {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.endpoints
}

// Gateway returns the internal project gateway.
func (s *HeadlessServer) Gateway() *runtime.ProjectGateway {
	return s.gateway
}

// Coverage returns the coverage tracker instance.
func (s *HeadlessServer) Coverage() *CoverageTracker {
	return s.coverageTracker
}

// Journal returns the request journal buffer.
func (s *HeadlessServer) Journal() *RequestJournal {
	return s.journal
}

// MemoryStore returns the in-memory state store.
func (s *HeadlessServer) MemoryStore() *storage.MemoryStateStore {
	return s.memoryStore
}

// Chaos returns the chaos evaluator instance.
func (s *HeadlessServer) Chaos() shared.ChaosEvaluator {
	return s.chaos
}

// Webhooks returns the webhook dispatcher instance.
func (s *HeadlessServer) Webhooks() *WebhookDispatcher {
	return s.webhooks
}

// IsDraining reports whether the server is draining in-flight connections during shutdown (RFC 6.152).
func (s *HeadlessServer) IsDraining() bool {
	return s.draining.Load()
}

// SetDraining toggles the readiness drain state for container health check probing.
func (s *HeadlessServer) SetDraining(draining bool) {
	s.draining.Store(draining)
}
