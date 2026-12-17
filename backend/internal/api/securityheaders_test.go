package api_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// tests/test_security_headers.py: the headers nginx puts on every answer (security-headers.conf): the camera and the
// microphone, which the game uses, stay allowed for its own page; location stays forbidden. Nothing of the backend,
// but a test that is to outlive the Python tests.

func permissions(t *testing.T) map[string]string {
	t.Helper()
	text, err := os.ReadFile("../../../security-headers.conf")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`add_header Permissions-Policy "(.*)" always;`).FindSubmatch(text)
	if found == nil {
		t.Fatal("no Permissions-Policy line")
	}
	policy := strings.ReplaceAll(string(found[1]), `\"`, `"`)
	out := map[string]string{}
	for _, part := range regexp.MustCompile(`,\s*`).Split(policy, -1) {
		name, allowed, _ := strings.Cut(part, "=")
		out[strings.TrimSpace(name)] = strings.TrimSpace(allowed)
	}
	return out
}

func TestTheCameraAndMicrophoneAreAllowedForTheGameItself(t *testing.T) {
	// Yoga watches her through the camera; the Trommelhaus hears her claps
	if got := permissions(t)["camera"]; got != "(self)" {
		t.Errorf("camera = %q", got)
	}
	if got := permissions(t)["microphone"]; got != "(self)" {
		t.Errorf("microphone = %q", got)
	}
}

func TestLocationStaysForbidden(t *testing.T) {
	if got := permissions(t)["geolocation"]; got != "()" {
		t.Errorf("geolocation = %q", got)
	}
}
