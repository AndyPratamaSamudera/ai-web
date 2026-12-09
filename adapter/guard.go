package adapter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

// Accounts other than the owner may only reach providers on the public
// internet: their Base URL must never let them make the server call its own
// network (the database, the owner's local AI box, cloud metadata, ...).

type publicOnlyKey struct{}

// PublicOnly marks ctx so every provider request made with it may only reach
// public IP addresses.
func PublicOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, publicOnlyKey{}, true)
}

func isPublicOnly(ctx context.Context) bool {
	v, _ := ctx.Value(publicOnlyKey{}).(bool)
	return v
}

// ErrPrivateAddress is returned when a public-only request resolves to a
// private, loopback or otherwise internal address.
var ErrPrivateAddress = errors.New("this Base URL points to a private or local network address; only public addresses are allowed")

var cgnat = mustCIDR("100.64.0.0/10") // carrier-grade NAT, also Tailscale

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// IsPublicIP reports whether ip is a globally routable unicast address.
func IsPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		return !cgnat.Contains(ip4) && !ip4.Equal(net.IPv4bcast) && ip4[0] != 0
	}
	return true
}

// guardedClient checks the address actually dialed (after DNS and redirects),
// so a hostname that resolves to an internal IP is refused too.
var guardedClient = &http.Client{
	Timeout: 0, // managed by context
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
			Control: func(network, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				ip := net.ParseIP(host)
				if ip == nil || !IsPublicIP(ip) {
					return fmt.Errorf("%w (%s)", ErrPrivateAddress, host)
				}
				return nil
			},
		}).DialContext,
		MaxIdleConns:        50,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
	},
}

// doRequest sends a provider request with the client the request's context allows.
func doRequest(req *http.Request) (*http.Response, error) {
	if isPublicOnly(req.Context()) {
		return guardedClient.Do(req)
	}
	return sharedClient.Do(req)
}
