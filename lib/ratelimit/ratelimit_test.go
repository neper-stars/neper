package ratelimit

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLimiter(t *testing.T) {
	limiter := New(0, 2)
	defer limiter.Close()
	for _, test := range []struct {
		address string
		allowed bool
	}{
		{"203.0.113.5", true},
		{"203.0.113.5", true},
		{"203.0.113.5", false},
		{"203.0.113.6", true}, // somebody else
		{"2001:db8::1", true},
		{"2001:db8::2", true},
		{"2001:db8::3", false}, // the same home
		{"2001:db8:0:1::1", true},
	} {
		require.Equal(t, test.allowed, limiter.Allow(test.address), test.address)
	}
	var none *Limiter
	require.True(t, none.Allow("203.0.113.5"))
}
