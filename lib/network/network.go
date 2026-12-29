// Package network tells who sends a request, also behind a reverse proxy
package network

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Options holds network-related configuration
type Options struct {
	Trusted string `long:"trusted-networks" env:"TRUSTED_NETWORKS" ini-name:"trusted-networks" description:"Networks of your reverse proxies and monitoring, separated by commas, or 'none'. Their header X-Forwarded-For is believed, and /metrics only answers them" default:"127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7"`
}

// NewOptions creates a new Options with defaults
func NewOptions() *Options {
	return &Options{}
}

// Trust knows the networks of our own machines
type Trust struct {
	networks []netip.Prefix
}

// NewTrust reads the networks of the options
func NewTrust(options *Options) (*Trust, error) {
	trust := &Trust{}
	if strings.TrimSpace(options.Trusted) == "none" {
		return trust, nil
	}
	for text := range strings.SplitSeq(options.Trusted, ",") {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		network, err := netip.ParsePrefix(text)
		if err != nil {
			address, addressErr := netip.ParseAddr(text)
			if addressErr != nil {
				return nil, fmt.Errorf("trusted-networks: %w", err)
			}
			network = netip.PrefixFrom(address, address.BitLen())
		}
		trust.networks = append(trust.networks, network.Masked())
	}
	return trust, nil
}

func (t *Trust) trusts(address netip.Addr) bool {
	for _, network := range t.networks {
		if network.Contains(address) {
			return true
		}
	}
	return false
}

// client gives the address of who sent the request, and if it is one of ours. Each proxy adds at the end of
// X-Forwarded-For the address that it saw, and anybody can write what comes before: the client is the last address that
// is not ours.
func (t *Trust) client(r *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	address, err := netip.ParseAddr(host)
	if err == nil {
		address = address.Unmap()
		host = address.WithZone("").String()
		if !t.trusts(address) {
			return host, false
		}
	} // else a unix socket: a program of this machine

	seen := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(seen) - 1; i >= 0; i-- {
		address, err := netip.ParseAddr(strings.TrimSpace(seen[i]))
		if err != nil {
			// The header is absent, or a client wrote this: the address after it is the last one that we know
			return host, strings.TrimSpace(strings.Join(seen, "")) == ""
		}
		address = address.Unmap()
		host = address.WithZone("").String()
		if !t.trusts(address) {
			return host, false
		}
	}
	return host, true
}

// RealClient puts the address of the client in RemoteAddr, instead of the one of our proxy
func (t *Trust) RealClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		client, _ := t.client(r)
		r.RemoteAddr = net.JoinHostPort(client, "0")
		next.ServeHTTP(rw, r)
	})
}

// ProtectMetrics refuses /metrics to those who are not in our networks
func (t *Trust) ProtectMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/metrics") {
			if _, ours := t.client(r); !ours {
				http.Error(rw, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(rw, r)
	})
}
