// Package config reads the backend's environment variables, as Python's modules do: when they are used, not once at
// the start, so a test can change them. Nothing is trimmed unless the Python code stripped it.
package config

import (
	"os"
	"strings"

	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

// HubEnabled: with HUB_URL the family hub says who is playing (hub.py enabled(): any non-empty value counts).
func HubEnabled() bool { return os.Getenv("HUB_URL") != "" }

// LocalEnabled: only an explicit LOCAL_MODE=1 lets anyone in without a hub (local.py enabled()).
func LocalEnabled() bool { return os.Getenv("LOCAL_MODE") == "1" }

// AllowedHosts are the names ALLOWED_HOSTS lists (comma-separated, stripped, without empty ones); none: any name.
func AllowedHosts() []string {
	var hosts []string
	for _, part := range strings.Split(os.Getenv("ALLOWED_HOSTS"), ",") {
		if host := pytext.Strip(part); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// DatabaseURL is DATABASE_URL, "" when unset.
func DatabaseURL() string { return os.Getenv("DATABASE_URL") }

// DataDir is DATA_DIR, "./data" when unset or empty: where brightville.db lives without a DATABASE_URL.
func DataDir() string {
	if dir := os.Getenv("DATA_DIR"); dir != "" {
		return dir
	}
	return "./data"
}

// TZ is the family's time zone: TZ, Europe/Zurich when unset or empty.
func TZ() string {
	if zone := os.Getenv("TZ"); zone != "" {
		return zone
	}
	return "Europe/Zurich"
}
