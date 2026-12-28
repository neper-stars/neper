package restapi

import (
	"net/http"
)

// maxBodySize is far above what a client sends: the largest are the orders of a big empire, some hundreds of kilobytes
const maxBodySize = 4 << 20

// LimitBodies refuses requests that would fill the memory
func LimitBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxBodySize {
			rw.Header().Set("Connection", "close")
			http.Error(rw, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		// The length is not always given
		if r.Body != nil {
			r.Body = http.MaxBytesReader(rw, r.Body, maxBodySize)
		}
		next.ServeHTTP(rw, r)
	})
}
