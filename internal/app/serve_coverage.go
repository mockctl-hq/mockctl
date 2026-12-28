package app

import (
	"sort"
	"strings"
	"sync"
)

// CoverageReport summarizes OpenAPI operation test coverage metrics.
type CoverageReport struct {
	TotalOperations    int      `json:"total_operations"`
	CoveredOperations  int      `json:"covered_operations"`
	CoveragePercentage float64  `json:"coverage_percentage"`
	Covered            []string `json:"covered"`
	Uncovered          []string `json:"uncovered"`
}

// CoverageTracker tracks invoked OpenAPI operations for CI contract testing metrics.
type CoverageTracker struct {
	mu         sync.RWMutex
	totalOps   map[string]struct{}
	invokedOps map[string]int
}

// NewCoverageTracker initializes a thread-safe coverage tracker.
func NewCoverageTracker(totalOps []string) *CoverageTracker {
	t := &CoverageTracker{
		totalOps:   make(map[string]struct{}, len(totalOps)),
		invokedOps: make(map[string]int),
	}
	for _, op := range totalOps {
		t.totalOps[op] = struct{}{}
	}
	return t
}

// RecordHit registers an invocation of the specified OpenAPI operation (ignores undeclared 404 paths).
func (c *CoverageTracker) RecordHit(operationKey string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.totalOps[operationKey]; ok {
		c.invokedOps[operationKey]++
		return
	}
	if parts := strings.SplitN(operationKey, " ", 2); len(parts) == 2 {
		reqMethod, reqPath := parts[0], parts[1]
		for op := range c.totalOps {
			opParts := strings.SplitN(op, " ", 2)
			if len(opParts) == 2 && strings.EqualFold(opParts[0], reqMethod) && matchEndpointPath(opParts[1], reqPath) {
				c.invokedOps[op]++
				return
			}
		}
	}
}

// Report calculates the coverage report and sorted list of covered and uncovered operations.
func (c *CoverageTracker) Report() CoverageReport {
	if c == nil {
		return CoverageReport{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	var covered, uncovered []string
	for op := range c.totalOps {
		if c.invokedOps[op] > 0 {
			covered = append(covered, op)
		} else {
			uncovered = append(uncovered, op)
		}
	}

	sort.Strings(covered)
	sort.Strings(uncovered)

	pct := 0.0
	if len(c.totalOps) > 0 {
		pct = (float64(len(covered)) / float64(len(c.totalOps))) * 100.0
	}

	return CoverageReport{
		TotalOperations:    len(c.totalOps),
		CoveredOperations:  len(covered),
		CoveragePercentage: pct,
		Covered:            covered,
		Uncovered:          uncovered,
	}
}
