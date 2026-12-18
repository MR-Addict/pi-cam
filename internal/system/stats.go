package system

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Stats is a small snapshot of host health, collected from procfs/sysfs.
type Stats struct {
	Hostname       string   `json:"hostname"`
	TemperatureC   *float64 `json:"temperature_c,omitempty"`
	Load1          float64  `json:"load1"`
	Load5          float64  `json:"load5"`
	Load15         float64  `json:"load15"`
	MemTotalKB     uint64   `json:"mem_total_kb"`
	MemAvailableKB uint64   `json:"mem_available_kb"`
	UptimeSeconds  uint64   `json:"uptime_seconds"`
}

// Collect reads current host metrics. Individual metrics are omitted or zero when unavailable.
func Collect() Stats {
	hostname, _ := os.Hostname()
	stats := Stats{Hostname: hostname}

	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		stats.Load1, stats.Load5, stats.Load15 = parseLoadavg(string(raw))
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		stats.MemTotalKB, stats.MemAvailableKB = parseMeminfo(string(raw))
	}
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		stats.UptimeSeconds = parseUptime(string(raw))
	}
	if raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if value, ok := parseMilliCelsius(string(raw)); ok {
			stats.TemperatureC = &value
		}
	}
	return stats
}

func parseLoadavg(raw string) (load1, load5, load15 float64) {
	fields := strings.Fields(raw)
	if len(fields) < 3 {
		return 0, 0, 0
	}
	load1, _ = strconv.ParseFloat(fields[0], 64)
	load5, _ = strconv.ParseFloat(fields[1], 64)
	load15, _ = strconv.ParseFloat(fields[2], 64)
	return load1, load5, load15
}

func parseMeminfo(raw string) (totalKB, availableKB uint64) {
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			continue
		}
		amount, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			totalKB = amount
		case "MemAvailable":
			availableKB = amount
		}
	}
	return totalKB, availableKB
}

func parseUptime(raw string) uint64 {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 {
		return 0
	}
	return uint64(seconds)
}

func parseMilliCelsius(raw string) (float64, bool) {
	milli, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0, false
	}
	return milli / 1000, true
}
