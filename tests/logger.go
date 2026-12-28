package tests

import (
	"io"
	"sync"
	"testing"

	"github.com/rs/zerolog"
)

// testWriter forwards the logs to a test until its end. The connections that the test closes
// (notifications, NATS) end in their own goroutines, and a log after the end of a test is a panic.
type testWriter struct {
	mutex sync.Mutex
	ended bool
	next  io.Writer
}

func newTestWriter(t *testing.T, next io.Writer) *testWriter {
	t.Helper()
	w := &testWriter{next: next}
	t.Cleanup(func() {
		w.mutex.Lock()
		defer w.mutex.Unlock()
		w.ended = true
	})
	return w
}

func (w *testWriter) Write(line []byte) (int, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.ended {
		return len(line), nil
	}
	return w.next.Write(line)
}

// untilTheEnd returns the same logger, that says nothing after the end of the test
func untilTheEnd(t *testing.T, log zerolog.Logger) *zerolog.Logger {
	t.Helper()
	quiet := log.Output(newTestWriter(t, zerolog.ConsoleWriter{Out: zerolog.NewTestWriter(t)}))
	return &quiet
}
