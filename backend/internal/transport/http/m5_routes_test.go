package httptransport

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orbit/backend/internal/notification"
	"example.com/orbit/backend/internal/place"
)

type fakePlacesAPI struct {
	listOwner   string
	createOwner string
	createInput place.CreateInput
}

func (f *fakePlacesAPI) ListOwned(_ context.Context, ownerID string) ([]place.Place, error) {
	f.listOwner = ownerID
	return []place.Place{}, nil
}

func (f *fakePlacesAPI) Create(_ context.Context, ownerID string, input place.CreateInput) (place.Place, error) {
	f.createOwner, f.createInput = ownerID, input
	return place.Place{ID: "11111111-1111-4111-8111-111111111111", Name: input.Name, IconKey: input.IconKey}, nil
}

func (*fakePlacesAPI) Update(context.Context, string, string, place.UpdateInput) (place.Place, error) {
	return place.Place{}, place.ErrNotFound
}

func (*fakePlacesAPI) Delete(context.Context, string, string) error { return place.ErrNotFound }

func (*fakePlacesAPI) GeofenceOptions(context.Context, string, string) ([]place.GeofenceOption, error) {
	return []place.GeofenceOption{}, nil
}

func (*fakePlacesAPI) GeofenceSubscriptions(context.Context, string, string) ([]place.GeofenceSubscription, error) {
	return []place.GeofenceSubscription{}, nil
}

func (*fakePlacesAPI) SubscribeGeofence(context.Context, string, string, string, place.SubscriptionInput) (place.GeofenceSubscription, error) {
	return place.GeofenceSubscription{}, place.ErrNotFound
}

func (*fakePlacesAPI) UnsubscribeGeofence(context.Context, string, string, string) error {
	return place.ErrNotFound
}

type fakeUserNotificationsAPI struct {
	listRecipient string
	readRecipient string
	readID        string
}

func (f *fakeUserNotificationsAPI) List(_ context.Context, recipientID string, _ int) (notification.Page, error) {
	f.listRecipient = recipientID
	return notification.Page{Items: []notification.Item{}}, nil
}

func (f *fakeUserNotificationsAPI) MarkRead(_ context.Context, recipientID, notificationID string) (notification.Item, error) {
	f.readRecipient, f.readID = recipientID, notificationID
	return notification.Item{ID: notificationID}, nil
}

func (*fakeUserNotificationsAPI) Acknowledge(context.Context, string, string) error { return nil }

func (*fakeUserNotificationsAPI) SendSOS(context.Context, string, notification.SOSInput) (notification.SOSReceipt, error) {
	return notification.SOSReceipt{}, nil
}

func (*fakeUserNotificationsAPI) SOSStatus(_ context.Context, _ string, _ string) (notification.SOSReceipt, error) {
	return notification.SOSReceipt{}, nil
}

func (*fakeUserNotificationsAPI) SendQuickMessage(context.Context, string, string, notification.QuickMessageInput) (notification.Item, error) {
	return notification.Item{}, nil
}

func TestM5PlaceAndNotificationRoutesBindIdentityToBearerPrincipal(t *testing.T) {
	places := &fakePlacesAPI{}
	notifications := &fakeUserNotificationsAPI{}
	authService := &fakeAuthService{}
	handler := NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetricsAndM5Services(
		"", "c72afe01-00b0-4000-8000-000000000001", "", "",
		func(context.Context) error { return nil }, func(context.Context) error { return nil },
		slog.Default(), nil, nil, nil, nil, nil, nil, nil,
		M5Services{Places: places, Notifications: notifications}, authService,
	)

	unauthenticatedRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/places"},
		{http.MethodGet, "/api/v1/users/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/geofence-options"},
		{http.MethodGet, "/api/v1/notifications?limit=10"},
		{http.MethodPost, "/api/v1/notifications/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/ack"},
		{http.MethodPost, "/api/v1/sos"},
		{http.MethodPost, "/api/v1/friends/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb/quick-messages"},
	}
	for _, route := range unauthenticatedRoutes {
		request := httptest.NewRequest(route.method, route.path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("unauthenticated %s %s status=%d body=%s", route.method, route.path, response.Code, response.Body.String())
		}
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v1/places", nil)
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || places.listOwner != "synthetic-user" {
		t.Fatalf("place list status=%d owner=%q body=%s", response.Code, places.listOwner, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/places", strings.NewReader(
		`{"owner_id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Synthetic home","icon_key":"home","lat":25,"lon":121,"radius_m":100,"priority":0}`,
	))
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || places.createOwner != "" {
		t.Fatalf("client-selected Place owner was accepted: status=%d owner=%q", response.Code, places.createOwner)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/places", strings.NewReader(
		`{"name":"Synthetic home","icon_key":"home","lat":25,"lon":121,"radius_m":100,"priority":0}`,
	))
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || places.createOwner != "synthetic-user" {
		t.Fatalf("Place create status=%d owner=%q body=%s", response.Code, places.createOwner, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/sos/33333333-3333-4333-8333-333333333333", nil)
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("SOS status lookup status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/notifications?limit=10", nil)
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || notifications.listRecipient != "synthetic-user" {
		t.Fatalf("inbox list status=%d recipient=%q", response.Code, notifications.listRecipient)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/notifications/22222222-2222-4222-8222-222222222222/read", nil)
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK ||
		notifications.readRecipient != "synthetic-user" ||
		notifications.readID != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("notification read status=%d recipient=%q id=%q", response.Code, notifications.readRecipient, notifications.readID)
	}
}
