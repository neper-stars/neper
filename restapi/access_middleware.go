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

// RestrictPending only lets the users that wait for an approval look around, and prepare their own account and races.
// Handlers check who can do what in a session, and could forget these users.
func RestrictPending(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if principal := GetPrincipal(r); principal != nil && principal.IsPending && !allowedToPending(r, principal.Subject) {
			refuse(rw, r, http.StatusForbidden, "your account must be approved first")
			return
		}
		next.ServeHTTP(rw, r)
	})
}

func allowedToPending(r *http.Request, userID string) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	return strings.HasPrefix(r.URL.Path, "/api/v1/auth/") ||
		strings.HasPrefix(r.URL.Path+"/", "/api/v1/user_profiles/"+userID+"/")
}
