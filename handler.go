package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"time"
)

// maxMagnitude keeps inputs well inside the numeric(30,10) columns and away
// from the range where a toy demo would start rounding the sum.
const maxMagnitude = 1e12

// Store is the persistence the handler needs. It is an interface so the tests
// can prove the "no result unless the row landed" rule without a database.
type Store interface {
	InsertAdd(ctx context.Context, a, b float64) (Addition, error)
	Ping(ctx context.Context) error
}

// Addition is one row of the additions table.
type Addition struct {
	ID        int64     `json:"id"`
	A         float64   `json:"a"`
	B         float64   `json:"b"`
	Result    float64   `json:"result"`
	CreatedAt time.Time `json:"created_at"`
}

// Handler serves the public API.
type Handler struct {
	store     Store
	logger    *slog.Logger
	opTimeout time.Duration
}

// Routes returns the HTTP handler for the whole service.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /add", h.handleAdd)
	mux.HandleFunc("GET /healthz", h.handleHealthz)
	mux.HandleFunc("/", h.handleNotFound)
	return h.logRequests(mux)
}

type addRequest struct {
	A *float64 `json:"a"`
	B *float64 `json:"b"`
}

func (h *Handler) handleAdd(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()

	var req addRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `body must be JSON like {"a": 1, "b": 2}: `+err.Error())
		return
	}
	if dec.More() {
		writeError(w, http.StatusBadRequest, "body must contain exactly one JSON object")
		return
	}
	if req.A == nil {
		writeError(w, http.StatusBadRequest, `"a" is required and must be a number`)
		return
	}
	if req.B == nil {
		writeError(w, http.StatusBadRequest, `"b" is required and must be a number`)
		return
	}
	if err := validateNumber("a", *req.A); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateNumber("b", *req.B); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.opTimeout)
	defer cancel()

	row, err := h.store.InsertAdd(ctx, *req.A, *req.B)
	if err != nil {
		// The row did not land, so there is no sum to report. Answer with an
		// error and no result field at all.
		h.logger.Error("insert failed", "err", err, "a", *req.A, "b", *req.B)
		writeError(w, http.StatusInternalServerError, "database write failed, so no result was recorded")
		return
	}

	h.logger.Info("addition stored", "id", row.ID, "a", row.A, "b", row.B, "result", row.Result)
	writeJSON(w, http.StatusCreated, row)
}

func (h *Handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := h.store.Ping(ctx); err != nil {
		h.logger.Warn("health check failed", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "unavailable",
			"error":  "database ping failed",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleNotFound answers everything the mux did not match. A known path with
// the wrong method gets 405 with an Allow header, which the mux cannot produce
// on its own once a catch-all pattern is registered.
func (h *Handler) handleNotFound(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/add":
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, r.Method+" is not allowed on /add, use POST")
	case "/healthz":
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, r.Method+" is not allowed on /healthz, use GET")
	default:
		writeError(w, http.StatusNotFound, "no route for "+r.Method+" "+r.URL.Path)
	}
}

func validateNumber(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%q must be a finite number", name)
	}
	if math.Abs(v) > maxMagnitude {
		return fmt.Errorf("%q must be between -1e12 and 1e12", name)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The status line is already on the wire; nothing useful left to do.
		return
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// statusRecorder lets the request log carry the status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (h *Handler) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		h.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
