package observability

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var histogramBuckets = [...]float64{
	0.005,
	0.01,
	0.025,
	0.05,
	0.1,
	0.25,
	0.5,
	1,
	2.5,
	5,
	10,
}

const maxRequestSeries = 512

var overflowRequestKey = requestKey{route: "other", method: "OTHER", status: http.StatusInternalServerError}

type requestKey struct {
	route  string
	method string
	status int
}

type requestSeries struct {
	count   uint64
	sum     float64
	buckets [len(histogramBuckets)]uint64
}

type cleanupKey struct {
	job    string
	result string
}

// Metrics stores only bounded route-template, method, and status aggregates.
// It intentionally has no user, device, coordinate, query, or raw-URL labels.
type Metrics struct {
	mu                   sync.RWMutex
	requests             map[requestKey]*requestSeries
	locationIngest       map[string]uint64
	retention            map[cleanupKey]uint64
	retentionLastSuccess map[string]int64
	websocketCount       func() int
}

func NewMetrics() *Metrics {
	overflow := &requestSeries{}
	return &Metrics{
		requests:             map[requestKey]*requestSeries{overflowRequestKey: overflow},
		locationIngest:       make(map[string]uint64),
		retention:            make(map[cleanupKey]uint64),
		retentionLastSuccess: make(map[string]int64),
	}
}

func (m *Metrics) SetWebSocketConnectionSource(source func() int) {
	m.mu.Lock()
	m.websocketCount = source
	m.mu.Unlock()
}

func (m *Metrics) RecordHTTPRequest(route, method string, status int, duration time.Duration) {
	route = safeRouteTemplate(route)
	method = safeMethod(method)
	if status < 100 || status > 599 {
		status = http.StatusInternalServerError
	}
	seconds := duration.Seconds()
	if seconds < 0 {
		seconds = 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	key := requestKey{route: route, method: method, status: status}
	series := m.requests[key]
	if series == nil {
		if len(m.requests) >= maxRequestSeries {
			key = overflowRequestKey
			series = m.requests[key]
		}
		if series == nil {
			series = &requestSeries{}
			m.requests[key] = series
		}
	}
	series.count++
	series.sum += seconds
	for i, bound := range histogramBuckets {
		if seconds <= bound {
			series.buckets[i]++
			break
		}
	}
}

func (m *Metrics) RecordLocationIngest(accepted bool) {
	result := "rejected"
	if accepted {
		result = "accepted"
	}
	m.mu.Lock()
	m.locationIngest[result]++
	m.mu.Unlock()
}

func (m *Metrics) RecordRetentionCleanup(job string, succeeded bool) {
	switch job {
	case "location_records", "location_history", "user_notifications", "sessions":
	default:
		job = "other"
	}
	result := "failure"
	if succeeded {
		result = "success"
	}
	m.mu.Lock()
	m.retention[cleanupKey{job: job, result: result}]++
	if succeeded {
		m.retentionLastSuccess[job] = time.Now().UTC().Unix()
	}
	m.mu.Unlock()
}

func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write([]byte(m.PrometheusText()))
	})
}

func (m *Metrics) PrometheusText() string {
	m.mu.RLock()
	keys := make([]requestKey, 0, len(m.requests))
	for key := range m.requests {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].route != keys[j].route {
			return keys[i].route < keys[j].route
		}
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		return keys[i].status < keys[j].status
	})
	copies := make(map[requestKey]requestSeries, len(keys))
	for _, key := range keys {
		copies[key] = *m.requests[key]
	}
	locationIngest := make(map[string]uint64, len(m.locationIngest))
	for result, count := range m.locationIngest {
		locationIngest[result] = count
	}
	retention := make(map[cleanupKey]uint64, len(m.retention))
	for key, count := range m.retention {
		retention[key] = count
	}
	retentionLastSuccess := make(map[string]int64, len(m.retentionLastSuccess))
	for job, timestamp := range m.retentionLastSuccess {
		retentionLastSuccess[job] = timestamp
	}
	source := m.websocketCount
	m.mu.RUnlock()

	var out strings.Builder
	out.WriteString("# HELP orbit_http_requests_total Completed HTTP requests by bounded route template, method, and status.\n")
	out.WriteString("# TYPE orbit_http_requests_total counter\n")
	out.WriteString("# HELP orbit_http_request_duration_seconds HTTP request duration in seconds.\n")
	out.WriteString("# TYPE orbit_http_request_duration_seconds histogram\n")
	for _, key := range keys {
		series := copies[key]
		labels := fmt.Sprintf(`route="%s",method="%s",status="%d"`,
			escapeLabel(key.route), escapeLabel(key.method), key.status)
		fmt.Fprintf(&out, "orbit_http_requests_total{%s} %d\n", labels, series.count)
		cumulative := uint64(0)
		for i, bound := range histogramBuckets {
			cumulative += series.buckets[i]
			fmt.Fprintf(&out, "orbit_http_request_duration_seconds_bucket{%s,le=%q} %d\n",
				labels, strconv.FormatFloat(bound, 'g', -1, 64), cumulative)
		}
		fmt.Fprintf(&out, "orbit_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n",
			labels, series.count)
		fmt.Fprintf(&out, "orbit_http_request_duration_seconds_sum{%s} %s\n",
			labels, strconv.FormatFloat(series.sum, 'g', -1, 64))
		fmt.Fprintf(&out, "orbit_http_request_duration_seconds_count{%s} %d\n",
			labels, series.count)
	}
	out.WriteString("# HELP orbit_location_ingest_total Location ingest HTTP requests by accepted/rejected result.\n")
	out.WriteString("# TYPE orbit_location_ingest_total counter\n")
	for _, result := range []string{"accepted", "rejected"} {
		fmt.Fprintf(&out, "orbit_location_ingest_total{result=%q} %d\n",
			result, locationIngest[result])
	}
	out.WriteString("# HELP orbit_retention_cleanup_total Completed retention cleanup runs by bounded job and result.\n")
	out.WriteString("# TYPE orbit_retention_cleanup_total counter\n")
	for _, job := range []string{"location_records", "location_history", "user_notifications", "sessions", "other"} {
		for _, result := range []string{"success", "failure"} {
			fmt.Fprintf(&out, "orbit_retention_cleanup_total{cleanup_job=%q,result=%q} %d\n",
				job, result, retention[cleanupKey{job: job, result: result}])
		}
	}
	out.WriteString("# HELP orbit_retention_cleanup_last_success_timestamp_seconds Unix timestamp of last successful cleanup run.\n")
	out.WriteString("# TYPE orbit_retention_cleanup_last_success_timestamp_seconds gauge\n")
	for _, job := range []string{"location_records", "location_history", "user_notifications", "sessions"} {
		fmt.Fprintf(&out, "orbit_retention_cleanup_last_success_timestamp_seconds{cleanup_job=%q} %d\n",
			job, retentionLastSuccess[job])
	}
	websocketConnections := 0
	if source != nil {
		websocketConnections = source()
		if websocketConnections < 0 {
			websocketConnections = 0
		}
	}
	out.WriteString("# HELP orbit_ws_connections_active Current active WebSocket connections.\n")
	out.WriteString("# TYPE orbit_ws_connections_active gauge\n")
	fmt.Fprintf(&out, "orbit_ws_connections_active %d\n", websocketConnections)
	return out.String()
}

func safeRouteTemplate(route string) string {
	if route == "" || len(route) > 256 {
		return "unmatched"
	}
	for _, r := range route {
		if (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			strings.ContainsRune("/{}_.-", r) {
			continue
		}
		return "other"
	}
	return route
}

func safeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

func escapeLabel(value string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(value)
}
