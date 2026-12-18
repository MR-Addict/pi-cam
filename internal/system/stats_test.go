package system

import (
	"math"
	"testing"
)

func TestParseLoadavg(t *testing.T) {
	l1, l5, l15 := parseLoadavg("0.12 0.34 0.56 1/234 5678\n")
	if l1 != 0.12 || l5 != 0.34 || l15 != 0.56 {
		t.Fatalf("unexpected load: %v %v %v", l1, l5, l15)
	}
	if a, b, c := parseLoadavg("garbage"); a != 0 || b != 0 || c != 0 {
		t.Fatalf("expected zeroes for malformed input, got %v %v %v", a, b, c)
	}
}

func TestParseMeminfo(t *testing.T) {
	raw := "MemTotal:        3891234 kB\nMemFree:          123456 kB\nMemAvailable:    3456789 kB\n"
	total, available := parseMeminfo(raw)
	if total != 3891234 || available != 3456789 {
		t.Fatalf("unexpected meminfo: total=%d available=%d", total, available)
	}
}

func TestParseUptime(t *testing.T) {
	if got := parseUptime("7179.67 28448.08\n"); got != 7179 {
		t.Fatalf("uptime = %d", got)
	}
}

func TestParseMilliCelsius(t *testing.T) {
	value, ok := parseMilliCelsius("41300\n")
	if !ok || math.Abs(value-41.3) > 1e-9 {
		t.Fatalf("temperature = %v ok=%v", value, ok)
	}
	if _, ok := parseMilliCelsius("nope"); ok {
		t.Fatal("expected parse failure")
	}
}
