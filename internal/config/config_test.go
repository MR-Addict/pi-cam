package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := writeConfig(t, "username: admin\npassword_hash: $2a$10$hash\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Fatalf("listen = %q", cfg.Listen)
	}
	if cfg.SessionTTL.Duration != 168*time.Hour {
		t.Fatalf("session_ttl = %v", cfg.SessionTTL.Duration)
	}
	if len(cfg.Cameras) != 1 || cfg.Cameras[0].ID != "cam" || cfg.Cameras[0].Width != 1920 {
		t.Fatalf("unexpected default cameras: %+v", cfg.Cameras)
	}
	if cfg.Upstream.API != "http://127.0.0.1:9997" {
		t.Fatalf("unexpected upstream: %+v", cfg.Upstream)
	}
}

func TestLoadCustomConfig(t *testing.T) {
	path := writeConfig(t, `listen: ":9090"
username: viewer
password_hash: $2a$10$hash
session_ttl: 24h
cameras:
  - id: gate
    name: 大门
    width: 1280
    height: 720
    fps: 25
    bitrate: 2000000
upstream:
  webrtc: http://127.0.0.1:18889
  hls: http://127.0.0.1:18888
  api: http://127.0.0.1:19997
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != ":9090" || cfg.SessionTTL.Duration != 24*time.Hour {
		t.Fatalf("unexpected globals: %+v", cfg)
	}
	if len(cfg.Cameras) != 1 || cfg.Cameras[0].ID != "gate" || cfg.Cameras[0].Name != "大门" {
		t.Fatalf("unexpected cameras: %+v", cfg.Cameras)
	}
}

func TestValidateRejectsBadConfig(t *testing.T) {
	cases := map[string]string{
		"missing username": "password_hash: x\n",
		"missing hash":     "username: admin\n",
		"bad camera id":    "username: admin\npassword_hash: x\ncameras:\n  - id: \"bad/id\"\n",
		"duplicate id":     "username: admin\npassword_hash: x\ncameras:\n  - id: cam\n  - id: cam\n",
		"bad upstream":     "username: admin\npassword_hash: x\nupstream:\n  hls: not-a-url\n",
		"bad ttl":          "username: admin\npassword_hash: x\nsession_ttl: soon\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, content)); err == nil {
				t.Fatalf("expected error, got nil")
			} else if strings.TrimSpace(err.Error()) == "" {
				t.Fatal("empty error message")
			}
		})
	}
}
