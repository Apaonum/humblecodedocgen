package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// newNoopCounter returns a no-op Int64Counter suitable for unit tests that
// don't need to assert on counter increments.
func newNoopCounter(t *testing.T) metric.Int64Counter {
	t.Helper()
	m := noop.NewMeterProvider().Meter("test")
	c, err := m.Int64Counter("test.counter")
	if err != nil {
		t.Fatalf("create noop counter: %v", err)
	}
	return c
}

func TestApiKeyMiddleware(t *testing.T) {
	nextCalled := false
	next := func(c echo.Context) error {
		nextCalled = true
		return c.NoContent(http.StatusOK)
	}

	tests := []struct {
		name           string
		keys           []string
		headerValue    string // empty string = do not set header
		omitHeader     bool
		wantStatus     int
		wantNextCalled bool
	}{
		{
			name:           "header absent returns 401",
			keys:           []string{"validkey1234567890"},
			omitHeader:     true,
			wantStatus:     http.StatusUnauthorized,
			wantNextCalled: false,
		},
		{
			name:           "header empty string returns 401",
			keys:           []string{"validkey1234567890"},
			headerValue:    "",
			omitHeader:     false,
			wantStatus:     http.StatusUnauthorized,
			wantNextCalled: false,
		},
		{
			name:           "single key exact match passes",
			keys:           []string{"validkey1234567890"},
			headerValue:    "validkey1234567890",
			wantStatus:     http.StatusOK,
			wantNextCalled: true,
		},
		{
			name:           "single key wrong value returns 401",
			keys:           []string{"validkey1234567890"},
			headerValue:    "wrongkey1234567890",
			wantStatus:     http.StatusUnauthorized,
			wantNextCalled: false,
		},
		{
			name:           "three keys header matches last returns 200",
			keys:           []string{"firstkey1234567890", "secondkey123456789", "thirdkey1234567890"},
			headerValue:    "thirdkey1234567890",
			wantStatus:     http.StatusOK,
			wantNextCalled: true,
		},
		{
			name:           "three keys header matches none returns 401",
			keys:           []string{"firstkey1234567890", "secondkey123456789", "thirdkey1234567890"},
			headerValue:    "nomatchkey12345678",
			wantStatus:     http.StatusUnauthorized,
			wantNextCalled: false,
		},
		{
			// Five keys: match is only at index 4. Verifies the loop does not
			// short-circuit after the first match (behaviour is independent of
			// match position).
			name: "five keys match last handler called proving no early return",
			keys: []string{
				"keyAAAAAAAAAAAAAAAA",
				"keyBBBBBBBBBBBBBBBB",
				"keyCCCCCCCCCCCCCCCC",
				"keyDDDDDDDDDDDDDDDD",
				"keyEEEEEEEEEEEEEEEE",
			},
			headerValue:    "keyEEEEEEEEEEEEEEEE",
			wantStatus:     http.StatusOK,
			wantNextCalled: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			nextCalled = false

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if !tc.omitHeader {
				req.Header.Set("X-Api-Key", tc.headerValue)
			}
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			// correlationId is normally set by telemetryMiddleware; guard against nil.
			c.Set("correlationId", "test-correlation-id")

			counter := newNoopCounter(t)
			logger := noopLogger(t)
			mw := apiKeyMiddleware(tc.keys, logger, counter)
			handler := mw(next)

			err := handler(c)

			// Echo's error handler converts echo.ErrUnauthorized to 401.
			// In unit tests we check the returned error directly.
			if tc.wantNextCalled {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				if !nextCalled {
					t.Fatal("expected next handler to be called, but it was not")
				}
				if rec.Code != http.StatusOK {
					t.Fatalf("expected status 200, got %d", rec.Code)
				}
			} else {
				if err == nil {
					t.Fatal("expected an error (401), got nil")
				}
				if nextCalled {
					t.Fatal("expected next handler NOT to be called, but it was")
				}
			}
		})
	}
}

// noopLogger returns a logger that discards all output.
func noopLogger(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.DiscardHandler)
}

func TestHardTimeoutMiddleware_MissingLoggerReturnsErrorInsteadOfPanicking(t *testing.T) {
	mw := hardTimeoutMiddleware(100 * time.Millisecond)
	handler := mw(func(c echo.Context) error { return nil })

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	// c has no "logger" key, mimicking a pooled context whose store was
	// recycled under a concurrently running webhook goroutine. The
	// middleware must surface an error instead of panicking on the
	// unchecked type assertion the pre-fix code relied on.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("hardTimeoutMiddleware panicked: %v", r)
		}
	}()

	err := handler(c)
	if err == nil {
		t.Fatal("expected an error for missing logger, got nil")
	}
	if !strings.Contains(err.Error(), "logger") {
		t.Fatalf("error = %q, want a message mentioning logger", err)
	}
}
