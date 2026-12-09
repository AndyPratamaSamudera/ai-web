package adapter

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true,
		"127.0.0.1": false, "10.0.0.5": false, "192.168.1.1": false, "172.16.0.1": false,
		"169.254.169.254": false, "100.97.96.118": false, "0.0.0.0": false, "::1": false, "fd00::1": false, "fe80::1": false,
	} {
		if got := IsPublicIP(net.ParseIP(ip)); got != want {
			t.Errorf("IsPublicIP(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestPublicOnlyRefusesLocalServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	req, _ := http.NewRequestWithContext(PublicOnly(context.Background()), "GET", srv.URL, nil)
	if _, err := doRequest(req); !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("public-only request to %s: err = %v, want ErrPrivateAddress", srv.URL, err)
	}

	req, _ = http.NewRequestWithContext(context.Background(), "GET", srv.URL, nil)
	res, err := doRequest(req)
	if err != nil {
		t.Fatalf("owner request: %v", err)
	}
	res.Body.Close()
}
