package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/MR-Addict/pi-cam/internal/auth"
	"github.com/MR-Addict/pi-cam/internal/camera"
	"github.com/MR-Addict/pi-cam/internal/config"
)

const (
	adminPassword = "admin-password"
	alicePassword = "alice-password"
)

type testEnv struct {
	server      *httptest.Server
	client      *http.Client
	webrtcCalls []string
	hlsCalls    []string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := &testEnv{}

	webrtcUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.webrtcCalls = append(env.webrtcCalls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/cam/whep":
			if ct := r.Header.Get("Content-Type"); ct != "application/sdp" {
				t.Errorf("unexpected content type %q", ct)
			}
			w.Header().Set("Location", "/cam/whep/session-1")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("answer-sdp"))
		case r.Method == http.MethodDelete && r.URL.Path == "/cam/whep/session-1":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(webrtcUpstream.Close)

	hlsUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.hlsCalls = append(env.hlsCalls, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/cam/index.m3u8" {
			_, _ = w.Write([]byte("#EXTM3U\n"))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(hlsUpstream.Close)

	apiUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/paths/list" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{{
				"name":          "cam",
				"ready":         true,
				"tracks":        []string{"H264"},
				"readers":       []map[string]any{{}, {}},
				"bytesReceived": 12345,
			}},
		})
	}))
	t.Cleanup(apiUpstream.Close)

	adminHash, err := auth.HashPassword(adminPassword)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	aliceHash, err := auth.HashPassword(alicePassword)
	if err != nil {
		t.Fatalf("hash alice password: %v", err)
	}
	cfg := &config.Config{
		SessionTTL: config.Duration{Duration: time.Hour},
		Users: []config.User{
			{Username: "admin", PasswordHash: adminHash},
			{Username: "alice", PasswordHash: aliceHash},
		},
		Cameras: []config.Camera{{ID: "cam", Name: "摄像头", Width: 1920, Height: 1080, FPS: 30, Bitrate: 4000000}},
		Upstream: config.Upstream{
			WebRTC: webrtcUpstream.URL,
			HLS:    hlsUpstream.URL,
			API:    apiUpstream.URL,
		},
	}
	static := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>pi-cam</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('ok')")},
	}
	users := map[string]string{"admin": adminHash, "alice": aliceHash}
	srv, err := New(cfg, auth.New(users, cfg.SessionTTL.Duration), camera.NewClient(cfg.Upstream.API), static)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	env.server = httptest.NewServer(srv.Handler())
	t.Cleanup(env.server.Close)

	jar, _ := cookiejar.New(nil)
	env.client = &http.Client{Jar: jar}
	return env
}

func (e *testEnv) do(t *testing.T, method, path string, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

func (e *testEnv) login(t *testing.T) {
	t.Helper()
	e.loginAs(t, "admin", adminPassword)
}

func (e *testEnv) loginAs(t *testing.T, username, password string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"username": username, "password": password})
	resp, body := e.do(t, http.MethodPost, "/api/login", string(payload), map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"`+username+`"`) {
		t.Fatalf("login %s failed: status=%d body=%s", username, resp.StatusCode, body)
	}
}

func TestUnauthenticatedRequestsAreRejected(t *testing.T) {
	env := newTestEnv(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/session"},
		{http.MethodGet, "/api/cameras"},
		{http.MethodGet, "/api/system"},
		{http.MethodPost, "/cam/whep"},
		{http.MethodGet, "/cam/index.m3u8"},
	} {
		resp, _ := env.do(t, tc.method, tc.path, "", nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s: status=%d, want 401", tc.method, tc.path, resp.StatusCode)
		}
	}
	if len(env.webrtcCalls) != 0 || len(env.hlsCalls) != 0 {
		t.Fatal("upstreams must not be contacted before authentication")
	}
}

func TestLoginFailureAndSuccess(t *testing.T) {
	env := newTestEnv(t)
	resp, _ := env.do(t, http.MethodPost, "/api/login", `{"username":"admin","password":"wrong"}`, map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status=%d", resp.StatusCode)
	}
	env.login(t)

	resp, body := env.do(t, http.MethodGet, "/api/session", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"username":"admin"`) {
		t.Fatalf("session status=%d body=%s", resp.StatusCode, body)
	}

	resp, _ = env.do(t, http.MethodPost, "/api/logout", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout status=%d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/session", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session after logout status=%d", resp.StatusCode)
	}
}

func TestMultipleUsersHaveEqualAccess(t *testing.T) {
	env := newTestEnv(t)
	env.loginAs(t, "alice", alicePassword)

	resp, body := env.do(t, http.MethodGet, "/api/session", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"username":"alice"`) {
		t.Fatalf("alice session status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/cameras", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"online":true`) {
		t.Fatalf("alice cameras status=%d body=%s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, "/cam/whep", "offer", map[string]string{"Content-Type": "application/sdp"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("alice whep status=%d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/cam/index.m3u8", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice hls status=%d", resp.StatusCode)
	}
}

func TestCamerasEndpointMergesMediaMTXStatus(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)
	resp, body := env.do(t, http.MethodGet, "/api/cameras", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	var payload struct {
		Cameras []cameraView `json:"cameras"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Cameras) != 1 {
		t.Fatalf("cameras = %+v", payload.Cameras)
	}
	cam := payload.Cameras[0]
	if !cam.Online || cam.Readers != 2 || len(cam.Tracks) != 1 || cam.Tracks[0] != "H264" {
		t.Fatalf("unexpected camera view: %+v", cam)
	}
	if cam.Width != 1920 || cam.FPS != 30 {
		t.Fatalf("camera config not merged: %+v", cam)
	}
}

func TestStreamProxiesForwardWithAuth(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	resp, body := env.do(t, http.MethodPost, "/cam/whep", "offer-sdp", map[string]string{"Content-Type": "application/sdp"})
	if resp.StatusCode != http.StatusCreated || body != "answer-sdp" {
		t.Fatalf("whep post status=%d body=%q", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Location"); got != "/cam/whep/session-1" {
		t.Fatalf("location header = %q", got)
	}
	resp, _ = env.do(t, http.MethodDelete, "/cam/whep/session-1", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("whep delete status=%d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/cam/whep", "", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("whep get status=%d, want 405", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/cam/index.m3u8", "", nil)
	if resp.StatusCode != http.StatusOK || body != "#EXTM3U\n" {
		t.Fatalf("hls status=%d body=%q", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, "/cam/index.m3u8", "", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("hls post status=%d, want 405", resp.StatusCode)
	}

	wantWebRTC := []string{"POST /cam/whep", "DELETE /cam/whep/session-1"}
	if strings.Join(env.webrtcCalls, ",") != strings.Join(wantWebRTC, ",") {
		t.Fatalf("webrtc upstream calls = %v", env.webrtcCalls)
	}
	if len(env.hlsCalls) != 1 || env.hlsCalls[0] != "GET /cam/index.m3u8" {
		t.Fatalf("hls upstream calls = %v", env.hlsCalls)
	}
}

func TestStaticRoutesAndUnknownAPI(t *testing.T) {
	env := newTestEnv(t)

	resp, body := env.do(t, http.MethodGet, "/", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "pi-cam") {
		t.Fatalf("index status=%d body=%q", resp.StatusCode, body)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("index cache-control = %q", cc)
	}

	resp, _ = env.do(t, http.MethodGet, "/assets/app.js", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("asset status=%d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("asset cache-control = %q", cc)
	}

	resp, _ = env.do(t, http.MethodGet, "/assets/missing.js", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset status=%d, want 404", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/some/spa/route", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "pi-cam") {
		t.Fatalf("spa fallback status=%d body=%q", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/unknown", "", nil)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, `"error"`) {
		t.Fatalf("unknown api status=%d body=%q", resp.StatusCode, body)
	}
}

func TestLoginRejectsMalformedJSON(t *testing.T) {
	env := newTestEnv(t)
	resp, _ := env.do(t, http.MethodPost, "/api/login", "{", map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/login", strings.Repeat("a", maxLoginBody+16), nil)
	if resp.StatusCode != http.StatusRequestEntityTooLarge && resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized body status=%d", resp.StatusCode)
	}
}

func TestClientIPBehindLocalProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	if got := clientIP(req); got != "203.0.113.9" {
		t.Fatalf("loopback X-Forwarded-For client IP = %q", got)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Real-IP", "198.51.100.7")
	if got := clientIP(req); got != "198.51.100.7" {
		t.Fatalf("loopback X-Real-IP client IP = %q", got)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "192.168.8.50:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := clientIP(req); got != "192.168.8.50" {
		t.Fatalf("non-loopback client IP must ignore forwarded header, got %q", got)
	}
}
