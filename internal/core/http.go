package core

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// Storage is the Core's readiness dependency. It can be probed without mutating data.
type Storage interface {
	Ping(context.Context) error
}

func Handler(storage Storage) http.Handler {
	return apiHandler(storage, rejectProjectPatch)
}

func rejectProjectPatch(w http.ResponseWriter, _ *http.Request) {
	projectFailure(w, http.StatusUnauthorized, "UNAUTHENTICATED")
}

func projectFailure(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": code, "retryable": status == http.StatusServiceUnavailable}, "meta": map[string]string{"request_id": rand.Text()}})
}

func apiHandler(storage Storage, patch http.HandlerFunc) http.Handler {
	router := chi.NewRouter()
	router.Route("/api/v{version}", func(api chi.Router) {
		api.Use(requireVersionOne)
		api.Patch("/projects/{id}", patch)
		api.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) {
			status(w, http.StatusOK, "ok")
		})
		api.Get("/health/ready", func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), time.Second)
			defer cancel()
			if err := storage.Ping(ctx); err != nil {
				status(w, http.StatusServiceUnavailable, "not_ready")
				return
			}
			status(w, http.StatusOK, "ready")
		})
	})
	return router
}

func requireVersionOne(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if chi.URLParam(r, "version") == "1" {
			next.ServeHTTP(w, r)
			return
		}

		const code = "UNSUPPORTED_API_VERSION"
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": code, "message": code, "retryable": false},
			"meta":  map[string]string{"request_id": rand.Text()},
		})
	})
}

func status(w http.ResponseWriter, code int, value string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	fmt.Fprintf(w, "{\"status\":%q}\n", value)
}
