package auth

import (
	"strings"
	"testing"
	"time"
)

func mustHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	return hash
}

func TestMultipleUsersShareOnePrivilegeLevel(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	mgr := New(map[string]string{
		"admin": mustHash(t, "admin-pass"),
		"alice": mustHash(t, "alice-pass"),
		"bob":   mustHash(t, "bob-pass"),
	}, time.Hour)
	mgr.now = func() time.Time { return now }

	for username, password := range map[string]string{
		"admin": "admin-pass",
		"alice": "alice-pass",
		"bob":   "bob-pass",
	} {
		token, ok, retry := mgr.Login("192.168.1.10", username, password)
		if !ok || retry != 0 || token == "" {
			t.Fatalf("%s login failed: ok=%v retry=%v", username, ok, retry)
		}
		got, valid := mgr.Validate(token)
		if !valid || got != username {
			t.Fatalf("%s session invalid: user=%q valid=%v", username, got, valid)
		}
	}

	if _, ok, _ := mgr.Login("192.168.1.10", "alice", "admin-pass"); ok {
		t.Fatal("alice must not authenticate with admin's password")
	}
	if _, ok, _ := mgr.Login("192.168.1.10", "nobody", "anything"); ok {
		t.Fatal("unknown user must not authenticate")
	}
}

func TestLoginAndSessionLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	mgr := New(map[string]string{"admin": mustHash(t, "correct horse")}, time.Hour)
	mgr.now = func() time.Time { return now }

	token, ok, retry := mgr.Login("192.168.1.10", "admin", "correct horse")
	if !ok || retry != 0 || token == "" {
		t.Fatalf("valid login failed: ok=%v retry=%v token=%q", ok, retry, token)
	}
	if user, valid := mgr.Validate(token); !valid || user != "admin" {
		t.Fatalf("fresh token invalid: user=%q valid=%v", user, valid)
	}

	now = now.Add(59 * time.Minute)
	if _, valid := mgr.Validate(token); !valid {
		t.Fatal("token should still be valid before expiry")
	}
	now = now.Add(2 * time.Minute)
	if _, valid := mgr.Validate(token); valid {
		t.Fatal("expired token should be rejected")
	}

	token2, ok, _ := mgr.Login("192.168.1.10", "admin", "correct horse")
	if !ok {
		t.Fatal("login after expiry failed")
	}
	mgr.Logout(token2)
	if _, valid := mgr.Validate(token2); valid {
		t.Fatal("logged out token should be rejected")
	}
}

func TestLoginThrottle(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	mgr := New(map[string]string{"admin": mustHash(t, "secret")}, time.Hour)
	mgr.now = func() time.Time { return now }

	for i := 0; i < maxFailures; i++ {
		if _, ok, retry := mgr.Login("10.0.0.5", "admin", "bad"); ok || retry != 0 {
			t.Fatalf("attempt %d: ok=%v retry=%v", i+1, ok, retry)
		}
	}
	if _, ok, retry := mgr.Login("10.0.0.5", "admin", "secret"); ok || retry <= 0 {
		t.Fatalf("blocked client should get retryAfter: ok=%v retry=%v", ok, retry)
	}
	if _, ok, _ := mgr.Login("10.0.0.6", "admin", "secret"); !ok {
		t.Fatal("other clients must not be blocked")
	}

	now = now.Add(blockDuration + time.Second)
	if _, ok, _ := mgr.Login("10.0.0.5", "admin", "secret"); !ok {
		t.Fatal("client should be unblocked after blockDuration")
	}
}

func TestHashPasswordRejectsOverlongInput(t *testing.T) {
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("expected error for password longer than 72 bytes")
	}
}
