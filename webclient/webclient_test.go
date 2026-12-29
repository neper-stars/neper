package webclient

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

func TestHandler(t *testing.T) {
	script := strings.Repeat("start();\n", 1000)
	handler, err := newHandler(fstest.MapFS{
		"index.html":  {Data: []byte("<!DOCTYPE html>")},
		"js/play.js":  {Data: []byte(script)},
		"engine.wasm": {Data: []byte("wasm")},

		"lobby/index.html": {Data: []byte("<!DOCTYPE html><title>lobby</title>")},
	})
	require.NoError(t, err)
	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i < len(headers); i += 2 {
			request.Header.Set(headers[i], headers[i+1])
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	page := get("/play/?session=abc")
	require.Equal(t, http.StatusOK, page.Code)
	require.Equal(t, "<!DOCTYPE html>", page.Body.String())
	require.Contains(t, page.Header().Get("Content-Type"), "text/html")
	require.NotEmpty(t, page.Header().Get("Content-Security-Policy"))
	require.Contains(t, page.Header().Get("Content-Security-Policy"), "style-src-attr 'unsafe-inline'", "the client places its panels with them")

	require.NotContains(t, page.Header().Get("Content-Security-Policy"), "frame-ancestors", "astrum shows it in a frame")

	lobby := get("/play/lobby/")
	require.Equal(t, http.StatusOK, lobby.Code)
	require.Contains(t, lobby.Body.String(), "lobby")
	require.Contains(t, lobby.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'")
	require.Equal(t, "/play/lobby/", get("/play/lobby").Header().Get("Location"))

	plain := get("/play/js/play.js")
	require.Equal(t, script, plain.Body.String())
	require.Contains(t, plain.Header().Get("Content-Type"), "javascript")
	require.Equal(t, http.StatusNotModified, get("/play/js/play.js", "If-None-Match", plain.Header().Get("ETag")).Code)

	small := get("/play/js/play.js", "Accept-Encoding", "gzip")
	require.Equal(t, "gzip", small.Header().Get("Content-Encoding"))
	require.Less(t, small.Body.Len(), len(script)/10)

	require.Equal(t, "application/wasm", get("/play/engine.wasm").Header().Get("Content-Type"))
	for _, path := range []string{"/play/js/", "/play/js", "/play/missing.js", "/play/../go.mod"} {
		require.Equal(t, http.StatusNotFound, get(path).Code, path)
	}
}

func TestHandlerWithoutClient(t *testing.T) {
	handler, err := newHandler(fstest.MapFS{"README.md": {Data: []byte("nothing yet")}})
	require.NoError(t, err)
	for _, path := range []string{"/play/", "/play/README.md"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, recorder.Code)
	}
}
