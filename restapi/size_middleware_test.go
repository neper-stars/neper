package restapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLimitBodies(t *testing.T) {
	var read int
	server := httptest.NewServer(LimitBodies(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		read = len(body)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			rw.WriteHeader(http.StatusBadRequest)
		}
	})))
	defer server.Close()
	large := strings.Repeat("x", maxBodySize+1)

	for name, sent := range map[string]struct {
		body         io.Reader
		status, read int
	}{
		"largest":                  {strings.NewReader(large[1:]), http.StatusOK, maxBodySize},
		"too large":                {strings.NewReader(large), http.StatusRequestEntityTooLarge, 0},
		"too large, length unsaid": {io.MultiReader(strings.NewReader(large)), http.StatusBadRequest, maxBodySize},
	} {
		read = 0
		response, err := http.Post(server.URL, "application/json", sent.body)
		require.NoError(t, err, name)
		require.NoError(t, response.Body.Close())
		require.Equal(t, sent.status, response.StatusCode, name)
		require.Equal(t, sent.read, read, name)
	}
}
