package network

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

func defaults(t *testing.T) string {
	t.Helper()
	field, ok := reflect.TypeFor[Options]().FieldByName("Trusted")
	require.True(t, ok)
	return field.Tag.Get("default")
}

func TestClient(t *testing.T) {
	for name, test := range map[string]struct {
		peer, forwarded string
		client          string
		metrics         int
	}{
		"direct":                     {"203.0.113.5:4000", "", "203.0.113.5", http.StatusForbidden},
		"direct, with a lie":         {"203.0.113.5:4000", "10.0.0.1", "203.0.113.5", http.StatusForbidden},
		"behind a proxy":             {"172.18.0.2:4000", "203.0.113.5", "203.0.113.5", http.StatusForbidden},
		"behind a proxy, with a lie": {"172.18.0.2:4000", "10.0.0.1, 203.0.113.5", "203.0.113.5", http.StatusForbidden},
		"behind two proxies":         {"127.0.0.1:4000", "1.2.3.4, 203.0.113.5, 10.0.0.7", "203.0.113.5", http.StatusForbidden},
		"what is not an address":     {"127.0.0.1:4000", "nonsense", "127.0.0.1", http.StatusForbidden},
		"IPv6 behind a unix socket":  {"@", "2001:db8::1", "2001:db8::1", http.StatusForbidden},
		"IPv4 written as IPv6":       {"[::ffff:127.0.0.1]:4000", "", "127.0.0.1", http.StatusOK},
		"monitoring":                 {"172.18.0.9:4000", "", "172.18.0.9", http.StatusOK},
		"monitoring behind a proxy":  {"172.18.0.2:4000", "192.168.1.4", "192.168.1.4", http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			trust, err := NewTrust(&Options{Trusted: defaults(t)})
			require.NoError(t, err)
			var client string
			handler := trust.ProtectMetrics(trust.RealClient(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				client = r.RemoteAddr
			})))
			for path, status := range map[string]int{"/api/healthz": http.StatusOK, "/metrics": test.metrics} {
				request := httptest.NewRequest(http.MethodGet, path, nil)
				request.RemoteAddr = test.peer
				if test.forwarded != "" {
					request.Header.Set("X-Forwarded-For", test.forwarded)
				}
				answer := httptest.NewRecorder()
				handler.ServeHTTP(answer, request)
				require.Equal(t, status, answer.Code, path)
				if status == http.StatusOK {
					require.Contains(t, []string{test.client + ":0", "[" + test.client + "]:0"}, client)
				}
			}
		})
	}
}

func TestNewTrust(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "127.0.0.1:4000"
	request.Header.Set("X-Forwarded-For", "203.0.113.5")
	for trusted, client := range map[string]string{"none": "127.0.0.1", "127.0.0.1": "203.0.113.5", "10.0.0.0/8, 127.0.0.1/8": "203.0.113.5"} {
		trust, err := NewTrust(&Options{Trusted: trusted})
		require.NoError(t, err)
		found, _ := trust.client(request)
		require.Equal(t, client, found, trusted)
	}
	_, err := NewTrust(&Options{Trusted: "my-proxy"})
	require.Error(t, err)
}
