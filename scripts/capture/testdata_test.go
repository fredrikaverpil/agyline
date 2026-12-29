package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	uuidPattern  = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	hexPattern   = regexp.MustCompile(`(?i)[0-9a-f]{16,}`)
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	tokenPattern = regexp.MustCompile(`sk-ant-|ya29\.|AIza[0-9A-Za-z_-]{20,}|eyJ[A-Za-z0-9_-]{10,}`)
	urlPattern   = regexp.MustCompile(`https?://[^\s"')]+`)
)

// publicHosts are hosts that identify no user.
var publicHosts = []string{
	"localhost",
	"sanitized.example.com",
	"cloud.google.com",
	"status.cloud.google.com",
	"support.google.com",
	"www.google.com",
}

// TestTestdataLeaks scans captured testdata for identifiers that sanitization missed.
func TestTestdataLeaks(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("..", "..", "internal", "*", "testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no testdata files found")
	}

	got := make([]string, 0, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		rel, err := filepath.Rel(filepath.Join("..", ".."), f)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, leaks(filepath.ToSlash(rel), "", v)...)
	}

	var want []string
	if !slices.Equal(got, want) {
		t.Errorf("testdata leaks:\ngot:  %q\nwant: %q", got, want)
	}
}

// leaks returns "file:path" for every key or string value in v that looks like an identifier.
func leaks(file, path string, v any) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			p := path + "." + k
			if leaky(k) {
				out = append(out, fmt.Sprintf("%s:%s (key)", file, p))
			}
			out = append(out, leaks(file, p, v[k])...)
		}
	case []any:
		for i, e := range v {
			out = append(out, leaks(file, fmt.Sprintf("%s[%d]", path, i), e)...)
		}
	case string:
		if isPublicStatusField(file, path) {
			return nil
		}
		if leaky(v) {
			out = append(out, fmt.Sprintf("%s:%s", file, path))
		}
	}
	return out
}

// isPublicStatusField reports whether file and path refer to a public Google
// Service Health incident number, whose 19-20 digits would otherwise trip hexPattern.
func isPublicStatusField(file, path string) bool {
	return strings.HasPrefix(file, "internal/status/testdata/") && strings.HasSuffix(path, ".number")
}

// leaky reports whether s looks like an identifier, secret, email, non-public URL, or local path.
func leaky(s string) bool {
	if uuidPattern.MatchString(s) || hexPattern.MatchString(s) ||
		emailPattern.MatchString(s) || tokenPattern.MatchString(s) {
		return true
	}
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "/sanitized/") {
		return true
	}
	for _, raw := range urlPattern.FindAllString(s, -1) {
		u, err := url.Parse(raw)
		if err != nil || !slices.Contains(publicHosts, u.Hostname()) {
			return true
		}
	}
	return false
}

func TestLeaky(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "uuid", in: "11111111-2222-3333-4444-555555555555", want: true},
		{name: "zero uuid", in: "00000000-0000-0000-0000-000000000000", want: true},
		{name: "long hex", in: "a1b2c3d4e5f60718", want: true},
		{name: "email", in: "user@example.com", want: true},
		{name: "oauth token", in: "ya29" + ".example-token", want: true},
		{name: "google api key", in: "AIza" + strings.Repeat("x", 24), want: true},
		{name: "jwt", in: "eyJ" + "hbGciOiJIUzI1NiJ9.payload.sig", want: true},
		{name: "local path", in: "/home/user/project", want: true},
		{name: "private url", in: "https://github.com/org/private-repo/pull/1", want: true},
		{name: "sanitized id", in: "sanitized-session-id", want: false},
		{name: "sanitized email", in: "sanitized-email", want: false},
		{name: "sanitized path", in: "/sanitized/project", want: false},
		{name: "public url", in: "https://cloud.google.com/support", want: false},
		{name: "sanitized url", in: "https://sanitized.example.com/pull", want: false},
		{name: "relative path", in: "incidents/41E5S3mkTGDfkZuJZH5k", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := leaky(tt.in); got != tt.want {
				t.Errorf("leaky(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
