package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/brutella/hap"
	"gopkg.in/yaml.v3"
)

const (
	defaultListen     = ":8080"
	defaultSessionTTL = 30 * 24 * time.Hour
)

var (
	cameraIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// Duration wraps time.Duration so YAML strings such as "720h" can be decoded.
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var raw string
	if err := value.Decode(&raw); err != nil {
		return fmt.Errorf("session_ttl must be a duration string: %w", err)
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil {
		return fmt.Errorf("invalid session_ttl %q: %w", raw, err)
	}
	d.Duration = parsed
	return nil
}

// User is a local login account. All users share the same permissions.
type User struct {
	Username     string `yaml:"username"`
	PasswordHash string `yaml:"password_hash"`
}

type Camera struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Width   int    `yaml:"width"`
	Height  int    `yaml:"height"`
	FPS     int    `yaml:"fps"`
	Bitrate int    `yaml:"bitrate"`
}

type Upstream struct {
	WebRTC string `yaml:"webrtc"`
	HLS    string `yaml:"hls"`
	API    string `yaml:"api"`
}

type HomeKit struct {
	Enabled bool   `yaml:"enabled"`
	PIN     string `yaml:"pin"`
}

type Config struct {
	Listen     string   `yaml:"listen"`
	SessionTTL Duration `yaml:"session_ttl"`
	HomeKit    HomeKit  `yaml:"homekit"`
	Users      []User   `yaml:"users"`
	Cameras    []Camera `yaml:"cameras"`
	Upstream   Upstream `yaml:"upstream"`
}

func defaults() Config {
	return Config{
		Listen:     defaultListen,
		SessionTTL: Duration{Duration: defaultSessionTTL},
		Cameras: []Camera{{
			ID:      "rpi_cam",
			Name:    "树莓派摄像头",
			Width:   1920,
			Height:  1080,
			FPS:     30,
			Bitrate: 4000000,
		}},
		Upstream: Upstream{
			WebRTC: "http://127.0.0.1:8889",
			HLS:    "http://127.0.0.1:8888",
			API:    "http://127.0.0.1:9997",
		},
	}
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg := defaults()
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.Listen) == "" {
		return errors.New("listen must not be empty")
	}
	if c.SessionTTL.Duration <= 0 {
		return errors.New("session_ttl must be positive")
	}
	if len(c.Users) == 0 {
		return errors.New("at least one user is required")
	}
	seenUsers := make(map[string]struct{}, len(c.Users))
	for i := range c.Users {
		user := &c.Users[i]
		user.Username = strings.TrimSpace(user.Username)
		if user.Username == "" {
			return fmt.Errorf("users[%d].username must not be empty", i)
		}
		if !usernamePattern.MatchString(user.Username) {
			return fmt.Errorf("users[%d].username %q must match %s", i, user.Username, usernamePattern.String())
		}
		if strings.TrimSpace(user.PasswordHash) == "" {
			return fmt.Errorf("users[%d].password_hash must not be empty", i)
		}
		if _, dup := seenUsers[user.Username]; dup {
			return fmt.Errorf("duplicate username %q", user.Username)
		}
		seenUsers[user.Username] = struct{}{}
	}
	if len(c.Cameras) == 0 {
		return errors.New("at least one camera is required")
	}
	if c.HomeKit.Enabled {
		pin := c.HomeKit.PIN
		if len(pin) != 8 || strings.Trim(pin, "0123456789") != "" || hap.InvalidPins[pin] {
			return errors.New("homekit.pin must be a valid 8-digit pairing code")
		}
		cam := c.Cameras[0]
		if cam.Width < 1 || cam.Width > 1920 || cam.Height < 1 || cam.Height > 1080 || cam.FPS < 1 || cam.FPS > 30 {
			return errors.New("HomeKit requires a valid camera resolution and frame rate up to 1920x1080@30")
		}
	}
	seenCameras := make(map[string]struct{}, len(c.Cameras))
	for i, cam := range c.Cameras {
		if !cameraIDPattern.MatchString(cam.ID) {
			return fmt.Errorf("cameras[%d].id %q must match %s", i, cam.ID, cameraIDPattern.String())
		}
		if _, dup := seenCameras[cam.ID]; dup {
			return fmt.Errorf("duplicate camera id %q", cam.ID)
		}
		seenCameras[cam.ID] = struct{}{}
		if strings.TrimSpace(cam.Name) == "" {
			c.Cameras[i].Name = cam.ID
		}
	}
	for name, target := range map[string]string{
		"upstream.webrtc": c.Upstream.WebRTC,
		"upstream.hls":    c.Upstream.HLS,
		"upstream.api":    c.Upstream.API,
	} {
		u, err := url.Parse(target)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("%s must be an absolute URL", name)
		}
	}
	return nil
}
