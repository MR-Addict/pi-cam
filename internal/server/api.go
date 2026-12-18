package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/MR-Addict/pi-cam/internal/auth"
	"github.com/MR-Addict/pi-cam/internal/system"
)

const maxLoginBody = 8 << 10

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if payload != nil {
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			log.Printf("encode json response: %v", err)
		}
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, maxLoginBody)
	defer body.Close()
	var req loginRequest
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "请求过大")
			return
		}
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "请输入用户名和密码")
		return
	}

	token, ok, retryAfter := s.auth.Login(clientIP(r), req.Username, req.Password)
	if !ok {
		if retryAfter > 0 {
			seconds := int(retryAfter.Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
			return
		}
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}

	ttl := s.cfg.SessionTTL.Duration
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(ttl),
		MaxAge:   int(ttl.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]string{"username": req.Username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.CookieName); err == nil {
		s.auth.Logout(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	username, _ := r.Context().Value(usernameKey).(string)
	writeJSON(w, http.StatusOK, map[string]string{"username": username})
}

type cameraView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Online  bool     `json:"online"`
	Tracks  []string `json:"tracks"`
	Readers int      `json:"readers"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
	FPS     int      `json:"fps"`
	Bitrate int      `json:"bitrate"`
}

func (s *Server) handleCameras(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := requestContext(r, 2*time.Second)
	defer cancel()

	views := make([]cameraView, 0, len(s.cfg.Cameras))
	for _, cam := range s.cfg.Cameras {
		view := cameraView{
			ID:      cam.ID,
			Name:    cam.Name,
			Tracks:  []string{},
			Width:   cam.Width,
			Height:  cam.Height,
			FPS:     cam.FPS,
			Bitrate: cam.Bitrate,
		}
		status, err := s.mtx.PathStatus(ctx, cam.ID)
		if err != nil {
			log.Printf("mediamtx path status %s: %v", cam.ID, err)
		} else {
			view.Online = status.Ready
			view.Tracks = status.Tracks
			view.Readers = status.Readers
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"cameras": views})
}

func (s *Server) handleSystem(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, system.Collect())
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	writeError(w, http.StatusNotFound, "接口不存在")
}
