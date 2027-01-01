package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthHandler(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pingErr error
		status  int
		body    string
	}{
		{"ready", nil, http.StatusOK, `{"status":"ok"}`},
		{"unavailable", errors.New("private database diagnostic"), http.StatusServiceUnavailable, `{"status":"unavailable"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := healthHandler(func(ctx context.Context) error {
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > healthTimeout {
					t.Fatal("expected a short probe deadline")
				}
				return tc.pingErr
			})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if rec.Code != tc.status || rec.Body.String() != tc.body+"\n" || rec.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("got %d %q with content type %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
			}
		})
	}
}

func TestHealthHandlerTimeout(t *testing.T) {
	handler := healthHandler(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil).WithContext(ctx))
	if rec.Code != http.StatusServiceUnavailable || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("got status %d and context error %v", rec.Code, ctx.Err())
	}
}
