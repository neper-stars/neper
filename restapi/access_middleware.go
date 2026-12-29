package restapi

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"github.com/rs/zerolog"

	"github.com/neper-stars/neper/lib/ratelimit"
	"github.com/neper-stars/neper/models"
)

const authenticatePath = "/api/v1/auth/authenticate"

func refuse(rw http.ResponseWriter, r *http.Request, status int, message string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	if err := json.NewEncoder(rw).Encode(models.Error{Code: int64(status), Message: &message}); err != nil {
		zerolog.Ctx(r.Context()).Debug().Err(err).Msg("could not send an error")
	}
}

// LimitSignIns refuses the addresses that try too many API keys
func LimitSignIns(limiter *ratelimit.Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			signsIn := r.URL.Path == authenticatePath || strings.HasPrefix(r.Header.Get("Authorization"), "Basic ")
			if signsIn {
				client, _, err := net.SplitHostPort(r.RemoteAddr)
				if err != nil {
					client = r.RemoteAddr
				}
				if !limiter.Allow(client) {
					refuse(rw, r, http.StatusTooManyRequests, "too many sign in attempts, please try again later")
					return
				}
			}
			next.ServeHTTP(rw, r)
		})
	}
}
