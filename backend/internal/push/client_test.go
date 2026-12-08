package push

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestPublicAddressRejectsInternalDestinations(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "0.0.0.0", "255.255.255.255", "224.0.0.1", "198.18.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd12:3456::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "2001:db8::1",
	}
	for _, raw := range blocked {
		if publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("%s must not be treated as a public push destination", raw)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	for _, raw := range allowed {
		if !publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("%s should be a public push destination", raw)
		}
	}
}

func TestControlPublicDestinationRejectsUnresolvedOrMalformedAddresses(t *testing.T) {
	for _, address := range []string{"db:5432", "localhost:443", "not-an-address", "[fe80::1%eth0]:443"} {
		if err := controlPublicDestination("tcp", address, nil); !errors.Is(err, ErrDisallowedDestination) {
			t.Errorf("%q: got %v, want ErrDisallowedDestination", address, err)
		}
	}
	if err := controlPublicDestination("tcp", "8.8.8.8:443", nil); err != nil {
		t.Fatalf("public address rejected: %v", err)
	}
}

func TestDeliveryHTTPClientRefusesLoopbackServer(t *testing.T) {
	var hits int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	client := NewDeliveryHTTPClient()
	response, err := client.Post(server.URL, "application/octet-stream", nil)
	if response != nil {
		_ = response.Body.Close()
	}
	if !errors.Is(err, ErrDisallowedDestination) {
		t.Fatalf("loopback delivery error = %v, want ErrDisallowedDestination", err)
	}
	if hits != 0 {
		t.Fatalf("loopback server received %d requests", hits)
	}
}

func TestDeliveryHTTPClientDoesNotFollowRedirectsOrUseProxy(t *testing.T) {
	client := NewDeliveryHTTPClient()
	if client.CheckRedirect == nil || client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("push delivery must not follow redirects")
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatal("push delivery must not route through an environment proxy")
	}
	if client.Timeout <= 0 {
		t.Fatal("push delivery needs an overall timeout")
	}
}

func TestNewWebPushAdapterDefaultsToDeliveryClient(t *testing.T) {
	adapter, err := NewWebPushAdapter(fakeSubscriptionSource{}, validTestConfig(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	client, ok := adapter.client.(*http.Client)
	if !ok || client == http.DefaultClient || client.CheckRedirect == nil {
		t.Fatal("nil client must fall back to the SSRF-safe delivery client")
	}
}

func validTestConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		Subscriber:      "mailto:orbit@example.invalid",
		VAPIDPublicKey:  base64.RawURLEncoding.EncodeToString(make([]byte, 65)),
		VAPIDPrivateKey: base64.RawURLEncoding.EncodeToString(make([]byte, 32)),
	}
}
