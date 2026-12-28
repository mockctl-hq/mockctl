package app

import (
	"fmt"
	"io"
	"net/http"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mockctl-hq/mockctl/internal/runtime"
)

var defaultHistogramBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0}

type metricKey struct {
	method string
	path   string
	status int
}

// PrometheusEndpoint captures route method and path template for normalization.
type PrometheusEndpoint struct {
	Method string
	Path   string
}

// PrometheusMetrics maintains request counts and latency histograms with normalized route templates.
type PrometheusMetrics struct {
	mu        sync.RWMutex
	endpoints []PrometheusEndpoint
	requests  map[metricKey]int
	durations map[metricKey][]float64
}

// NewPrometheusMetrics initializes PrometheusMetrics with registered spec endpoints.
func NewPrometheusMetrics(endpoints []PrometheusEndpoint) *PrometheusMetrics {
	return &PrometheusMetrics{
		endpoints: endpoints,
		requests:  make(map[metricKey]int),
		durations: make(map[metricKey][]float64),
	}
}

// NormalizePath maps raw concrete request paths to normalized route templates or bounded categories.
func (pm *PrometheusMetrics) NormalizePath(method, path string) string {
	if strings.HasPrefix(path, "/__mockctl") {
		return "/__mockctl/*"
	}
	if pm == nil {
		return path
	}

	pm.mu.RLock()
	defer pm.mu.RUnlock()

	cleanPath := strings.Split(path, "?")[0]
	// First pass: exact method & path template match
	for _, ep := range pm.endpoints {
		if strings.EqualFold(ep.Method, method) && matchPattern(cleanPath, ep.Path) {
			return ep.Path
		}
	}
	// Second pass: path template match for cross-method or head/options
	for _, ep := range pm.endpoints {
		if matchPattern(cleanPath, ep.Path) {
			return ep.Path
		}
	}

	return "unmatched"
}

// Record observes an HTTP request transaction.
func (pm *PrometheusMetrics) Record(method, path string, status int, durationSec float64) {
	if pm == nil {
		return
	}
	normPath := pm.NormalizePath(method, path)
	key := metricKey{method: strings.ToUpper(method), path: normPath, status: status}

	pm.mu.Lock()
	defer pm.mu.Unlock()

	pm.requests[key]++
	const maxDurationSamples = 10000
	if len(pm.durations[key]) < maxDurationSamples {
		pm.durations[key] = append(pm.durations[key], durationSec)
	}
}

// prometheusMetricsMiddleware captures metrics for every request passing through Mockctl.
func prometheusMetricsMiddleware(pm *PrometheusMetrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if pm == nil {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			durationSec := time.Since(start).Seconds()
			pm.Record(r.Method, r.URL.Path, rec.status, durationSec)
		})
	}
}

// UpdateEndpoints refreshes registered spec endpoints after hot reload.
func (pm *PrometheusMetrics) UpdateEndpoints(endpoints []PrometheusEndpoint) {
	if pm == nil {
		return
	}
	pm.mu.Lock()
	pm.endpoints = endpoints
	pm.mu.Unlock()
}

// WriteMetrics renders all Prometheus exposition formatted metrics to the output writer.
func (pm *PrometheusMetrics) WriteMetrics(w io.Writer, journalReqCount, memoryStoreCount int) {
	pm.WriteMetricsWithUptime(w, journalReqCount, memoryStoreCount, 0)
}

// WriteMetricsWithUptime renders Prometheus metrics including Go runtime gauges and server uptime.
func (pm *PrometheusMetrics) WriteMetricsWithUptime(w io.Writer, journalReqCount, memoryStoreCount int, uptimeSec float64) {
	buf := runtime.AcquireTelemetryBuffer()
	defer buf.Decref()
	out := buf.Buffer

	var ms goruntime.MemStats
	goruntime.ReadMemStats(&ms)

	_, _ = fmt.Fprintf(out, "# HELP mockctl_requests_total Total number of simulated HTTP requests processed\n")
	_, _ = fmt.Fprintf(out, "# TYPE mockctl_requests_total counter\nmockctl_requests_total %d\n\n", journalReqCount)
	_, _ = fmt.Fprintf(out, "# HELP mockctl_collections_total Total number of active in-memory collections\n")
	_, _ = fmt.Fprintf(out, "# TYPE mockctl_collections_total gauge\nmockctl_collections_total %d\n\n", memoryStoreCount)
	_, _ = fmt.Fprintf(out, "# HELP mockctl_goroutines_active Current number of active goroutines\n")
	_, _ = fmt.Fprintf(out, "# TYPE mockctl_goroutines_active gauge\nmockctl_goroutines_active %d\n\n", goruntime.NumGoroutine())
	_, _ = fmt.Fprintf(out, "# HELP mockctl_memory_alloc_bytes Current heap memory allocated in bytes\n")
	_, _ = fmt.Fprintf(out, "# TYPE mockctl_memory_alloc_bytes gauge\nmockctl_memory_alloc_bytes %d\n\n", ms.Alloc)
	_, _ = fmt.Fprintf(out, "# HELP mockctl_uptime_seconds Server uptime in seconds\n")
	_, _ = fmt.Fprintf(out, "# TYPE mockctl_uptime_seconds gauge\nmockctl_uptime_seconds %.3f\n\n", uptimeSec)

	if pm == nil {
		_, _ = w.Write(out.Bytes())
		return
	}

	pm.mu.RLock()
	keys := make([]metricKey, 0, len(pm.requests))
	for k := range pm.requests {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].path != keys[j].path {
			return keys[i].path < keys[j].path
		}
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		return keys[i].status < keys[j].status
	})

	if len(keys) > 0 {
		_, _ = fmt.Fprintf(out, "# HELP http_requests_total Total number of simulated HTTP requests processed\n")
		_, _ = fmt.Fprintf(out, "# TYPE http_requests_total counter\n")
		for _, k := range keys {
			_, _ = fmt.Fprintf(out, "http_requests_total{method=%q,path=%q,status=%q} %d\n",
				k.method, k.path, strconv.Itoa(k.status), pm.requests[k])
		}
		_, _ = fmt.Fprintf(out, "\n")

		_, _ = fmt.Fprintf(out, "# HELP http_request_duration_seconds HTTP request latencies in seconds\n")
		_, _ = fmt.Fprintf(out, "# TYPE http_request_duration_seconds histogram\n")
		for _, k := range keys {
			durs := pm.durations[k]
			sum := 0.0
			for _, d := range durs {
				sum += d
			}
			for _, bucket := range defaultHistogramBuckets {
				count := 0
				for _, d := range durs {
					if d <= bucket {
						count++
					}
				}
				_, _ = fmt.Fprintf(out, "http_request_duration_seconds_bucket{method=%q,path=%q,status=%q,le=%q} %d\n",
					k.method, k.path, strconv.Itoa(k.status), strconv.FormatFloat(bucket, 'f', -1, 64), count)
			}
			_, _ = fmt.Fprintf(out, "http_request_duration_seconds_bucket{method=%q,path=%q,status=%q,le=\"+Inf\"} %d\n",
				k.method, k.path, strconv.Itoa(k.status), len(durs))
			_, _ = fmt.Fprintf(out, "http_request_duration_seconds_sum{method=%q,path=%q,status=%q} %f\n",
				k.method, k.path, strconv.Itoa(k.status), sum)
			_, _ = fmt.Fprintf(out, "http_request_duration_seconds_count{method=%q,path=%q,status=%q} %d\n",
				k.method, k.path, strconv.Itoa(k.status), len(durs))
		}
	}
	pm.mu.RUnlock()
	_, _ = w.Write(out.Bytes())
}
