package runtime

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// StandardChaosEvaluator implements shared.ChaosEvaluator.
type StandardChaosEvaluator struct {
	mu               sync.RWMutex
	enabled          bool
	errorRate        int
	latencyMs        int
	jitterMs         int
	statusCode       int
	disconnectOnZero bool
	clock            shared.Clock
}

var _ shared.ChaosEvaluator = (*StandardChaosEvaluator)(nil)

// NewStandardChaosEvaluator initializes a new chaos evaluator.
func NewStandardChaosEvaluator(clock shared.Clock) *StandardChaosEvaluator {
	return &StandardChaosEvaluator{
		clock:      clock,
		statusCode: 500,
	}
}

// UpdateConfig updates the chaos rules dynamically with default 500 status.
func (c *StandardChaosEvaluator) UpdateConfig(ctx context.Context, errorRate int, latencyMs int) {
	c.UpdateConfigWithStatus(ctx, errorRate > 0 || latencyMs > 0, errorRate, latencyMs, 500)
}

// UpdateConfigWithStatus updates chaos rules dynamically including enabled flag and custom status code.
func (c *StandardChaosEvaluator) UpdateConfigWithStatus(ctx context.Context, enabled bool, errorRate int, latencyMs int, statusCode int) {
	c.UpdateConfigWithJitter(ctx, enabled, errorRate, latencyMs, 0, statusCode)
}

// SetDisconnectOnZero enables raw TCP disconnect when statusCode is explicitly 0 (--error-code 0).
func (c *StandardChaosEvaluator) SetDisconnectOnZero(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disconnectOnZero = enabled
	if enabled {
		c.statusCode = 0
	}
}

// UpdateConfigWithJitter updates chaos rules dynamically including latency jitter variance (±jitterMs).
func (c *StandardChaosEvaluator) UpdateConfigWithJitter(ctx context.Context, enabled bool, errorRate int, latencyMs int, jitterMs int, statusCode int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enabled = enabled
	c.errorRate = errorRate
	c.latencyMs = latencyMs
	c.jitterMs = jitterMs
	if statusCode == 0 && c.disconnectOnZero {
		c.statusCode = 0
		return
	}
	if statusCode <= 0 {
		statusCode = 500
	}
	c.statusCode = statusCode
}

// Config returns the active chaos settings (enabled, errorRate, latencyMs, statusCode).
func (c *StandardChaosEvaluator) Config() (bool, int, int, int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	status := c.statusCode
	if status <= 0 && !c.disconnectOnZero {
		status = 500
	}
	return c.enabled, c.errorRate, c.latencyMs, status
}

// Evaluate applies latency and returns an error status code if chaos strikes.
func (c *StandardChaosEvaluator) Evaluate(ctx context.Context) (int, error) {
	c.mu.RLock()
	enabled := c.enabled
	latency := c.latencyMs
	jitter := c.jitterMs
	errRate := c.errorRate
	status := c.statusCode
	discZero := c.disconnectOnZero
	if status <= 0 && !discZero {
		status = 500
	}
	c.mu.RUnlock()

	if !enabled {
		return 0, nil
	}

	actualLatency := latency
	if jitter > 0 {
		if latency > 0 {
			actualLatency = latency + rand.Intn(jitter*2+1) - jitter // #nosec G404 -- non-cryptographic jitter simulation
		} else {
			actualLatency = rand.Intn(jitter + 1) // #nosec G404 -- non-cryptographic jitter simulation
		}
		if actualLatency < 0 {
			actualLatency = 0
		}
	}
	if actualLatency > 0 {
		select {
		case <-c.clock.After(time.Duration(actualLatency) * time.Millisecond):
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}

	if errRate > 0 {
		// #nosec G404 -- non-cryptographic RNG is perfectly fine for simulated chaos
		if rand.Intn(100) < errRate {
			if status == 0 && discZero {
				return -1, nil
			}
			return status, fmt.Errorf("simulated chaos failure (HTTP %d)", status)
		}
	}

	return 0, nil
}
