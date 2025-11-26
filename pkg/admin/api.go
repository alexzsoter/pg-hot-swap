package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// API is the HTTP admin interface
type API struct {
	proxy     ProxyController
	authToken string
	logger    *zap.Logger
	server    *http.Server
}

// ProxyController defines the interface for controlling the proxy
type ProxyController interface {
	Pause()
	Resume()
	SwitchBackend(newBackendAddr string)
	GetBackend() string
	IsMigrating() bool
	QueuedCount() int
}

type Response struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

// New creates a new admin API
func New(proxy ProxyController, authToken string, logger *zap.Logger) *API {
	return &API{
		proxy:     proxy,
		authToken: authToken,
		logger:    logger,
	}
}

// requireAuth checks Bearer token authentication
func (a *API) requireAuth(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		expectedAuth := "Bearer " + a.authToken
		
		if authHeader != expectedAuth {
			a.logger.Warn("Unauthorized API request",
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.String("remote", r.RemoteAddr),
				zap.String("got_auth", authHeader),
				zap.String("expected_auth", expectedAuth),
			)
			a.jsonResponse(w, http.StatusUnauthorized, Response{
				Success: false,
				Message: "Unauthorized - valid Bearer token required",
			})
			return
		}
		
		handler(w, r)
	}
}

// Start begins serving the HTTP API
func (a *API) Start(addr string) error {
	mux := http.NewServeMux()
	
	mux.HandleFunc("/health", a.handleHealth)
	mux.HandleFunc("/status", a.handleStatus)
	
	mux.HandleFunc("/pause", a.requireAuth(a.handlePause))
	mux.HandleFunc("/resume", a.requireAuth(a.handleResume))
	
	a.server = &http.Server{
		Addr:    addr,
		Handler: mux,
	}
	
	a.logger.Info("Admin API listening", zap.String("addr", addr))
	return a.server.ListenAndServe()
}

// handleHealth returns basic health check
func (a *API) handleHealth(w http.ResponseWriter, r *http.Request) {
	a.jsonResponse(w, http.StatusOK, Response{
		Success: true,
		Message: "healthy",
	})
}

// handleStatus returns current proxy status
func (a *API) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := map[string]any{
		"migrating": a.proxy.IsMigrating(),
		"queued":    a.proxy.QueuedCount(),
	}
	
	a.jsonResponse(w, http.StatusOK, Response{
		Success: true,
		Data:    status,
	})
}

// handlePause enables migration mode
func (a *API) handlePause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		a.jsonResponse(w, http.StatusMethodNotAllowed, Response{
			Success: false,
			Message: "Method not allowed",
		})
		return
	}
	
	a.proxy.Pause()
	a.logger.Info("Pause requested via API")
	
	a.jsonResponse(w, http.StatusOK, Response{
		Success: true,
		Message: "Migration mode enabled",
	})
}

// ResumeRequest is the optional request body for /resume endpoint
type ResumeRequest struct {
	NewBackend string `json:"new_backend,omitempty"`
}

// handleResume disables migration mode and optionally switches backend
func (a *API) handleResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		a.jsonResponse(w, http.StatusMethodNotAllowed, Response{
			Success: false,
			Message: "Method not allowed",
		})
		return
	}
	
	var req ResumeRequest
	if r.Body != nil {
		json.NewDecoder(r.Body).Decode(&req)
	}
	
	oldBackend := a.proxy.GetBackend()
	
	if req.NewBackend != "" {
		a.proxy.SwitchBackend(req.NewBackend)
		a.logger.Info("Backend switched during resume",
			zap.String("old", oldBackend),
			zap.String("new", req.NewBackend))
	}
	
	a.proxy.Resume()
	a.logger.Info("Resume requested via API", zap.Int("queued", a.proxy.QueuedCount()))
	
	responseData := map[string]any{
		"queued": a.proxy.QueuedCount(),
	}
	
	message := "Migration mode disabled, processing queue"
	if req.NewBackend != "" {
		message = "Backend switched and queue processing"
		responseData["old_backend"] = oldBackend
		responseData["new_backend"] = req.NewBackend
	}
	
	a.jsonResponse(w, http.StatusOK, Response{
		Success: true,
		Message: message,
		Data:    responseData,
	})
}

// jsonResponse writes a JSON response
func (a *API) jsonResponse(w http.ResponseWriter, status int, resp Response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(resp)
}

// Shutdown gracefully stops the API server
func (a *API) Shutdown() error {
	if a.server == nil {
		return nil
	}
	
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	
	return a.server.Shutdown(ctx)
}
