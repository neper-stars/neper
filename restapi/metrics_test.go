package restapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi"

	"github.com/neper-stars/neper/lib/network"
)

func TestProtectMetrics(t *testing.T) {
	trust, err := network.NewTrust(&network.Options{Trusted: "10.0.0.0/8"})
	require.NoError(t, err)
	server := &orusapi.Server{Prometheus: true}
	protectMetrics(server, http.NotFoundHandler(), trust)
	for address, status := range map[string]int{"10.0.0.7:4000": http.StatusOK, "203.0.113.5:4000": http.StatusForbidden} {
		request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		request.RemoteAddr = address
		answer := httptest.NewRecorder()
		server.GetHandler().ServeHTTP(answer, request)
		require.Equal(t, status, answer.Code, address)
	}
}
