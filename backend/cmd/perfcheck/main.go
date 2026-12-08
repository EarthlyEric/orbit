package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/invitation"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/notification"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	syntheticUserID     = "11111111-1111-4111-8111-111111111111"
	syntheticSession    = "22222222-2222-4222-8222-222222222222"
	sampleCount         = 400
	operationsPerSample = 1_000
)

type report struct {
	Name  string  `json:"name"`
	Kind  string  `json:"kind"`
	N     int     `json:"n"`
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
	P99MS float64 `json:"p99_ms"`
	Note  string  `json:"note"`
}

func main() {
	ctx := context.Background()
	restClient := &http.Client{Transport: syntheticRoundTripper{}}
	restRequest := func() {
		request, err := http.NewRequest(http.MethodGet, "https://synthetic.invalid/api/v1/locations/latest", nil)
		if err != nil {
			panic(err)
		}
		response, err := restClient.Do(request)
		if err != nil {
			panic(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
	}
	reports := []report{
		measure("rest_json", "synthetic_in_process", sampleCount, restRequest),
		measure("location_latest", "synthetic_in_process", sampleCount, locationLatest),
		measure("notification_list", "synthetic_in_process", sampleCount, notificationList),
		measure("invitation_create", "synthetic_in_process", sampleCount, invitationCreate),
		measure("ws_fanout_128", "synthetic_in_process", sampleCount, func() {
			wsFanout(128)
		}),
	}

	dsn := os.Getenv("ORBIT_TEST_DATABASE_URL")
	if dsn == "" {
		reports = append(reports, report{
			Name: "postgis_latest_spatial_query",
			Kind: "disposable_postgis",
			Note: "skipped: ORBIT_TEST_DATABASE_URL is not set",
		})
	} else {
		postgisReport, err := measurePostGIS(ctx, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "postgis benchmark failed: %v\n", err)
			os.Exit(1)
		}
		reports = append(reports, postgisReport)
	}

	encoded, err := json.MarshalIndent(reports, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(encoded))
}

type syntheticRoundTripper struct{}

func (syntheticRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"items":[]}`)),
		Request:    request,
	}, nil
}

func measure(name, kind string, n int, operation func()) report {
	durations := make([]time.Duration, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		for j := 0; j < operationsPerSample; j++ {
			operation()
		}
		durations = append(durations, time.Since(start))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	return report{
		Name:  name,
		Kind:  kind,
		N:     n,
		P50MS: durationAt(durations, 0.50),
		P95MS: durationAt(durations, 0.95),
		P99MS: durationAt(durations, 0.99),
		Note:  "single-process synthetic workload; p-values are batch latency for 1,000 repeated operations per sample",
	}
}

func durationAt(values []time.Duration, percentile float64) float64 {
	if len(values) == 0 {
		return 0
	}
	index := int(float64(len(values))*percentile) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return float64(values[index].Nanoseconds()) / float64(time.Millisecond)
}

func locationLatest() {
	service := location.NewService(perfLocationRepository{}, time.Now)
	_, err := service.LatestForOwner(context.Background(), syntheticUserID)
	if err != nil {
		panic(err)
	}
}

func notificationList() {
	service := notification.NewService(perfNotificationRepository{}, time.Now, nil)
	_, err := service.List(context.Background(), syntheticUserID, notification.DefaultPageSize)
	if err != nil {
		panic(err)
	}
}

func invitationCreate() {
	service := invitation.NewService(perfInvitationRepository{}, time.Now)
	_, err := service.Create(
		context.Background(),
		auth.Principal{SessionID: syntheticSession, UserID: syntheticUserID},
		invitation.CreateInput{Lifetime: invitation.MinLifetime},
	)
	if err != nil {
		panic(err)
	}
}

func wsFanout(clientCount int) {
	queues := make([]chan struct{}, clientCount)
	for i := range queues {
		queues[i] = make(chan struct{}, 1)
	}
	for _, queue := range queues {
		select {
		case queue <- struct{}{}:
		default:
		}
		<-queue
	}
}

func measurePostGIS(ctx context.Context, dsn string) (report, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return report{}, err
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return report{}, err
	}
	defer conn.Release()

	_, err = conn.Exec(ctx, `
		CREATE TEMP TABLE perf_locations (
			id integer PRIMARY KEY,
			recorded_at timestamptz NOT NULL,
			geom geography(Point, 4326) NOT NULL
		) ON COMMIT PRESERVE ROWS;
		INSERT INTO perf_locations (id, recorded_at, geom)
		SELECT value, now() - (value || ' seconds')::interval,
			ST_SetSRID(ST_Point((value % 10)::double precision, (value % 10)::double precision), 4326)::geography
		FROM generate_series(1, 5000) AS value;
		CREATE INDEX perf_locations_geom_idx ON perf_locations USING gist (geom);
		ANALYZE perf_locations;
	`)
	if err != nil {
		return report{}, err
	}

	durations := make([]time.Duration, 0, sampleCount)
	for i := 0; i < sampleCount; i++ {
		start := time.Now()
		var id int
		err := conn.QueryRow(ctx, `
			SELECT candidate.id
			FROM perf_locations AS candidate
			WHERE ST_DWithin(
				candidate.geom,
				(SELECT geom FROM perf_locations WHERE id = 1),
				20000
			)
			ORDER BY candidate.recorded_at DESC
			LIMIT 1
		`).Scan(&id)
		if err != nil {
			return report{}, err
		}
		if id == 0 {
			return report{}, errors.New("postgis benchmark returned no row")
		}
		durations = append(durations, time.Since(start))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	return report{
		Name:  "postgis_latest_spatial_query",
		Kind:  "disposable_postgis",
		N:     sampleCount,
		P50MS: durationAt(durations, 0.50),
		P95MS: durationAt(durations, 0.95),
		P99MS: durationAt(durations, 0.99),
		Note:  "temporary synthetic 5,000-row table; no application location data",
	}, nil
}

type perfLocationRepository struct{}

func (perfLocationRepository) IngestLocation(context.Context, string, location.IngestInput, time.Time, int, int) (location.IngestReceipt, error) {
	return location.IngestReceipt{}, nil
}

func (perfLocationRepository) CleanupExpiredLocations(context.Context, time.Time) error {
	return nil
}

func (perfLocationRepository) LatestForOwner(context.Context, string, time.Time) (*location.LatestRecord, error) {
	return &location.LatestRecord{
		OwnerID:     syntheticUserID,
		RecordedAt:  time.Now().UTC(),
		ReceivedAt:  time.Now().UTC(),
		MotionState: location.MotionStationary,
		AccuracyM:   10,
	}, nil
}

func (perfLocationRepository) LatestForFriends(context.Context, string, time.Time) ([]location.LatestRecord, error) {
	return nil, nil
}

func (perfLocationRepository) CanViewOwner(context.Context, string, string) (bool, error) {
	return true, nil
}

type perfNotificationRepository struct{}

func (perfNotificationRepository) ListNotifications(context.Context, string, int) (notification.Page, error) {
	return notification.Page{Items: []notification.Item{}}, nil
}

func (perfNotificationRepository) MarkNotificationRead(context.Context, string, string, time.Time) (notification.Item, error) {
	return notification.Item{}, nil
}

func (perfNotificationRepository) CreateSOS(context.Context, string, notification.SOSInput, time.Time) (notification.SOSReceipt, error) {
	return notification.SOSReceipt{}, nil
}

func (perfNotificationRepository) GetSOSStatus(context.Context, string, string) (notification.SOSReceipt, error) {
	return notification.SOSReceipt{}, nil
}

func (perfNotificationRepository) SendQuickMessage(context.Context, string, string, notification.QuickMessageInput, time.Time) (notification.Item, error) {
	return notification.Item{}, nil
}

func (perfNotificationRepository) CleanupExpiredNotifications(context.Context, time.Time) error {
	return nil
}

type perfInvitationRepository struct{}

func (perfInvitationRepository) CreateInvitation(context.Context, string, []byte, time.Time, time.Time) (invitation.Invitation, error) {
	return invitation.Invitation{
		ID:        "33333333-3333-4333-8333-333333333333",
		CreatorID: syntheticUserID,
	}, nil
}

func (perfInvitationRepository) ListInvitations(context.Context, string, int) ([]invitation.Invitation, error) {
	return nil, nil
}

func (perfInvitationRepository) RevokeInvitation(context.Context, string, string, time.Time) error {
	return nil
}

func (perfInvitationRepository) SetInvitePermission(context.Context, auth.AdminMutationPrincipal, string, bool, string, string, time.Time) error {
	return nil
}

func (perfInvitationRepository) LoadRegistrationPolicy(context.Context) (auth.RegistrationPolicy, error) {
	return auth.RegistrationPolicy{
		RegistrationMode:   auth.RegistrationInviteOnly,
		InvitationCreators: auth.InvitationCreatorsAllowlist,
	}, nil
}

func (perfInvitationRepository) UpdateRegistrationPolicy(
	context.Context, auth.AdminMutationPrincipal, auth.RegistrationPolicy, string, string, time.Time,
) (auth.RegistrationPolicy, error) {
	return auth.RegistrationPolicy{}, auth.ErrForbidden
}
