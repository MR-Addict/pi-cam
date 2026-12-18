package server

import (
	"context"
	"io/fs"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/MR-Addict/pi-cam/internal/auth"
	"github.com/MR-Addict/pi-cam/internal/camera"
	"github.com/MR-Addict/pi-cam/internal/config"
)

const contentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; media-src 'self' blob:; connect-src 'self'; worker-src 'self' blob:"

// Server wires the HTTP API, stream proxies and embedded web UI.
type Server struct {
	cfg    *config.Config
	auth   *auth.Manager
	mtx    *camera.Client
	static fs.FS
	index  []byte

	webrtcProxy http.Handler
	hlsProxy    http.Handler
	handler     http.Handler
}

func New(cfg *config.Config, authManager *auth.Manager, mtx *camera.Client, static fs.FS) (*Server, error) {
	index, err := fs.ReadFile(static, "index.html")
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:         cfg,
		auth:        authManager,
		mtx:         mtx,
		static:      static,
		index:       index,
		webrtcProxy: newReverseProxy(cfg.Upstream.WebRTC, http.MethodPost, http.MethodPatch, http.MethodDelete, http.MethodOptions),
		hlsProxy:    newReverseProxy(cfg.Upstream.HLS, http.MethodGet, http.MethodHead),
	}
	s.handler = s.buildHandler()
	return s, nil
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.Handle("GET /api/session", s.requireAuth(http.HandlerFunc(s.handleSession)))
	mux.Handle("GET /api/cameras", s.requireAuth(http.HandlerFunc(s.handleCameras)))
	mux.Handle("GET /api/system", s.requireAuth(http.HandlerFunc(s.handleSystem)))
	mux.HandleFunc("/api/", s.handleNotFound)

	for _, cam := range s.cfg.Cameras {
		base := "/" + cam.ID
		whep := s.requireAuth(s.webrtcProxy)
		mux.Handle(base+"/whep", whep)
		mux.Handle(base+"/whep/", whep)
		mux.Handle(base+"/", s.requireAuth(s.hlsProxy))
	}

	mux.Handle("/", s.staticHandler())
	return s.withSecurityHeaders(s.withAccessLog(mux))
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.CookieName)
		if err != nil || !s.auth.Validate(cookie.Value) {
			writeError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (s *Server) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		shouldLog := rec.status >= 400 || (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
			r.URL.Path == "/api/login" || r.URL.Path == "/api/logout"
		if shouldLog {
			log.Printf("%s %s %d %s %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond), clientIP(r))
		}
	})
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func requestContext(r *http.Request, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), timeout)
}
