package homekit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/brutella/hap"
)

type snapshotRequest struct {
	Type   string `json:"resource-type"`
	Width  int    `json:"image-width"`
	Height int    `json:"image-height"`
}

func snapshotHandler(srv *hap.Server, source string) http.HandlerFunc {
	// Serialize captures and reuse a recent JPEG across concurrent requests.
	var mu sync.Mutex
	var last snapshotRequest
	var captured time.Time
	var jpeg []byte
	capture := func(ctx context.Context, req snapshotRequest) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if req == last && time.Since(captured) < 5*time.Second {
			return jpeg, nil
		}
		scale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", req.Width, req.Height)
		data, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-rtsp_transport", "tcp",
			"-analyzeduration", "100000", "-i", source, "-frames:v", "1", "-vf", scale, "-f", "mjpeg", "pipe:1").Output()
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, errors.New("ffmpeg returned no image")
		}
		last, captured, jpeg = req, time.Now(), data
		return data, nil
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !srv.IsAuthorized(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req snapshotRequest
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil ||
			req.Type != "image" || req.Width <= 0 || req.Height <= 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		req.Width, req.Height = min(req.Width, 1920), min(req.Height, 1080)
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		data, err := capture(ctx, req)
		if err != nil {
			log.Printf("HomeKit snapshot: %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	}
}
