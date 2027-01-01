//go:build integration

package main

import (
	"net/http"
	"testing"

	"github.com/noppharat2784/nexus-crud/internal/testdb"
)

func TestPostgresHealthEndpoint(t *testing.T) {
	pool := testdb.Open(t, false)
	mux := newMux(pool)
	verificationRequest(t, mux, http.MethodGet, "/healthz", "", http.StatusOK, `"status":"ok"`)
	pool.Close()
	verificationRequest(t, mux, http.MethodGet, "/healthz", "", http.StatusServiceUnavailable, `"status":"unavailable"`)
	verificationRequest(t, mux, http.MethodPost, "/healthz", "", http.StatusMethodNotAllowed, "")
}
