package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	insertErr error
	pingErr   error
	calls     int
	lastA     float64
	lastB     float64
}

func (f *fakeStore) InsertAdd(_ context.Context, a, b float64) (Addition, error) {
	f.calls++
	f.lastA, f.lastB = a, b
	if f.insertErr != nil {
		return Addition{}, f.insertErr
	}
	return Addition{
		ID:        7,
		A:         a,
		B:         b,
		Result:    a + b,
		CreatedAt: time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC),
	}, nil
}

func (f *fakeStore) Ping(_ context.Context) error { return f.pingErr }

func newTestHandler(store Store) http.Handler {
	return (&Handler{
		store:     store,
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		opTimeout: time.Second,
	}).Routes()
}

func post(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/add", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAddStoresRowAndReturnsSum(t *testing.T) {
	store := &fakeStore{}
	rec := post(t, newTestHandler(store), `{"a": 2, "b": 3.5}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if store.calls != 1 {
		t.Fatalf("store calls = %d, want 1", store.calls)
	}
	if store.lastA != 2 || store.lastB != 3.5 {
		t.Fatalf("stored a,b = %v,%v, want 2,3.5", store.lastA, store.lastB)
	}

	var got Addition
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Result != 5.5 {
		t.Fatalf("result = %v, want 5.5", got.Result)
	}
	if got.ID != 7 {
		t.Fatalf("id = %d, want 7", got.ID)
	}
}

// The whole point of the service: if the insert fails, the response must not
// claim success and must not carry a result.
func TestAddReturnsErrorWhenInsertFails(t *testing.T) {
	store := &fakeStore{insertErr: errors.New("connection refused")}
	rec := post(t, newTestHandler(store), `{"a": 1, "b": 1}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if _, ok := body["result"]; ok {
		t.Fatalf("response carries a result after a failed insert: %s", rec.Body.String())
	}
	if msg, _ := body["error"].(string); msg == "" {
		t.Fatalf("response has no error message: %s", rec.Body.String())
	}
}

func TestAddRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"not json", `nope`},
		{"missing a", `{"b": 1}`},
		{"missing b", `{"a": 1}`},
		{"string a", `{"a": "1", "b": 2}`},
		{"null b", `{"a": 1, "b": null}`},
		{"unknown field", `{"a": 1, "b": 2, "c": 3}`},
		{"too large", `{"a": 1e13, "b": 1}`},
		{"two objects", `{"a": 1, "b": 2}{"a": 3, "b": 4}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			rec := post(t, newTestHandler(store), tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if store.calls != 0 {
				t.Fatalf("store was called %d times for invalid input", store.calls)
			}
		})
	}
}

func TestHealthz(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		rec := httptest.NewRecorder()
		newTestHandler(&fakeStore{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("database down", func(t *testing.T) {
		rec := httptest.NewRecorder()
		store := &fakeStore{pingErr: errors.New("dial tcp: connection refused")}
		newTestHandler(store).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})
}

func TestRouting(t *testing.T) {
	h := newTestHandler(&fakeStore{})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /nope status = %d, want 404", rec.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	h := newTestHandler(&fakeStore{})
	cases := []struct{ method, path string }{
		{http.MethodGet, "/add"},
		{http.MethodDelete, "/add"},
		{http.MethodPost, "/healthz"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s status = %d, want 405", tc.method, tc.path, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow == "" {
			t.Fatalf("%s %s has no Allow header", tc.method, tc.path)
		}
	}
}
