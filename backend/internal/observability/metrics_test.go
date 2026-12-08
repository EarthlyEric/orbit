package observability

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPrometheusTextUsesBoundedRouteLabelsAndCumulativeBuckets(t *testing.T) {
	metrics := NewMetrics()
	metrics.RecordHTTPRequest("/api/v1/users/{id}", http.MethodGet, http.StatusOK, 6*time.Millisecond)
	metrics.RecordHTTPRequest("/api/v1/users/{id}", http.MethodGet, http.StatusOK, 20*time.Millisecond)
	metrics.RecordHTTPRequest("/internal/metrics?token=never-export", "BREW", 999, time.Second)
	metrics.RecordLocationIngest(true)
	metrics.RecordLocationIngest(false)
	metrics.RecordRetentionCleanup("location_records", true)
	metrics.RecordRetentionCleanup("location_history", true)
	metrics.RecordRetentionCleanup("user_notifications", true)
	metrics.RecordRetentionCleanup("sessions", false)
	metrics.RecordRetentionCleanup("raw-user-label", true)
	connections := 3
	metrics.SetWebSocketConnectionSource(func() int { return connections })

	got := metrics.PrometheusText()
	for _, expected := range []string{
		`orbit_http_requests_total{route="/api/v1/users/{id}",method="GET",status="200"} 2`,
		`orbit_http_request_duration_seconds_bucket{route="/api/v1/users/{id}",method="GET",status="200",le="0.01"} 1`,
		`orbit_http_request_duration_seconds_bucket{route="/api/v1/users/{id}",method="GET",status="200",le="0.025"} 2`,
		`orbit_http_requests_total{route="other",method="OTHER",status="500"} 1`,
		`orbit_location_ingest_total{result="accepted"} 1`,
		`orbit_location_ingest_total{result="rejected"} 1`,
		`orbit_retention_cleanup_total{cleanup_job="location_records",result="success"} 1`,
		`orbit_retention_cleanup_total{cleanup_job="location_history",result="success"} 1`,
		`orbit_retention_cleanup_total{cleanup_job="user_notifications",result="success"} 1`,
		`orbit_retention_cleanup_total{cleanup_job="sessions",result="failure"} 1`,
		`orbit_retention_cleanup_total{cleanup_job="other",result="success"} 1`,
		`orbit_retention_cleanup_last_success_timestamp_seconds{cleanup_job="location_records"} `,
		`orbit_retention_cleanup_last_success_timestamp_seconds{cleanup_job="location_history"} `,
		"orbit_ws_connections_active 3",
	} {
		if !strings.Contains(got, expected) {
			t.Fatalf("metrics missing %q:\n%s", expected, got)
		}
	}
	for _, forbidden := range []string{"never-export", "token=", "/internal/metrics?"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("metrics leaked forbidden value %q:\n%s", forbidden, got)
		}
	}
}

func TestPrometheusRequestSeriesStayWithinConfiguredCap(t *testing.T) {
	metrics := NewMetrics()
	for i := 0; i < maxRequestSeries+100; i++ {
		metrics.RecordHTTPRequest("/synthetic/"+strconv.Itoa(i), http.MethodGet, http.StatusOK, time.Millisecond)
	}

	got := metrics.PrometheusText()
	if count := strings.Count(got, "orbit_http_requests_total{"); count != maxRequestSeries {
		t.Fatalf("exported request series = %d, want cap %d", count, maxRequestSeries)
	}
	if !strings.Contains(got, `orbit_http_requests_total{route="other",method="OTHER",status="500"} 101`) {
		t.Fatalf("overflow series did not aggregate excess requests:\n%s", got)
	}
}

func TestMetricsHandlerIsNoStoreAndReadOnly(t *testing.T) {
	metrics := NewMetrics()
	handler := metrics.Handler()

	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/internal/metrics", nil))
	if get.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", get.Code)
	}
	if got := get.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := get.Header().Get("Content-Type"); got != "text/plain; version=0.0.4; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}

	post := httptest.NewRecorder()
	handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/internal/metrics", nil))
	if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("POST status/Allow = %d/%q, want 405/GET", post.Code, post.Header().Get("Allow"))
	}
}
