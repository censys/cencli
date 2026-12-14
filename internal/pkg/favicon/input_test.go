package favicon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(p, data, 0o600))
	return p
}

func TestExpandInputs(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, dir, "a.ico", []byte("x"))
	b := writeFile(t, dir, "b.png", []byte("x"))
	c := writeFile(t, dir, "c.ico", []byte("x"))
	bracket := writeFile(t, dir, "icon[1].png", []byte("x"))

	t.Run("shell-expanded paths are kept in order", func(t *testing.T) {
		got, skipped := ExpandInputs([]string{c, a})
		assert.Equal(t, []string{c, a}, got)
		assert.Empty(t, skipped)
	})

	t.Run("quoted glob is expanded and sorted", func(t *testing.T) {
		got, skipped := ExpandInputs([]string{filepath.Join(dir, "*.ico")})
		assert.Equal(t, []string{a, c}, got)
		assert.Empty(t, skipped)
	})

	t.Run("glob matching everything includes all files", func(t *testing.T) {
		got, _ := ExpandInputs([]string{filepath.Join(dir, "*")})
		assert.Equal(t, []string{a, b, c, bracket}, got)
	})

	t.Run("existing path with glob metacharacters is used literally", func(t *testing.T) {
		got, skipped := ExpandInputs([]string{bracket})
		assert.Equal(t, []string{bracket}, got)
		assert.Empty(t, skipped)
	})

	t.Run("duplicates from overlapping globs and paths are removed", func(t *testing.T) {
		got, _ := ExpandInputs([]string{a, filepath.Join(dir, "*.ico"), a})
		assert.Equal(t, []string{a, c}, got)
	})

	t.Run("unmatched glob and missing file are reported", func(t *testing.T) {
		missing := filepath.Join(dir, "nope.ico")
		pattern := filepath.Join(dir, "*.gif")
		got, skipped := ExpandInputs([]string{missing, pattern, b})
		assert.Equal(t, []string{b}, got)
		assert.Equal(t, []Skipped{
			{Input: missing, Reason: "no such file or directory"},
			{Input: pattern, Reason: "no files match pattern"},
		}, skipped)
	})

	t.Run("invalid glob pattern is reported", func(t *testing.T) {
		got, skipped := ExpandInputs([]string{filepath.Join(dir, "[")})
		assert.Empty(t, got)
		require.Len(t, skipped, 1)
		assert.Contains(t, skipped[0].Reason, "invalid glob pattern")
	})

	t.Run("URLs pass through untouched", func(t *testing.T) {
		got, skipped := ExpandInputs([]string{"https://example.com/favicon.ico?x=*", "HTTP://example.com/f.ico"})
		assert.Equal(t, []string{"https://example.com/favicon.ico?x=*", "HTTP://example.com/f.ico"}, got)
		assert.Empty(t, skipped)
	})
}

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	_, err := ReadFile(dir)
	require.EqualError(t, err, "is a directory")

	p := writeFile(t, dir, "f.ico", []byte("data"))
	data, err := ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, []byte("data"), data)

	if os.Geteuid() != 0 { // root can read anything
		unreadable := writeFile(t, dir, "locked.ico", []byte("x"))
		require.NoError(t, os.Chmod(unreadable, 0o000))
		_, err = ReadFile(unreadable)
		require.Error(t, err)
	}
}

func TestDetectImageType(t *testing.T) {
	ico, err := os.ReadFile("testdata/spring-boot.ico")
	require.NoError(t, err)

	cases := []struct {
		name    string
		data    []byte
		want    string
		wantErr string
	}{
		{"ico", ico, "image/x-icon", ""},
		{"png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "image/png", ""},
		{"gif", []byte("GIF89a......"), "image/gif", ""},
		{"svg", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`), "image/svg+xml", ""},
		{"empty", nil, "", "file is empty"},
		{"html", []byte("<!DOCTYPE html><html><body>404</body></html>"), "", "not an image (detected text/html; charset=utf-8)"},
		{"text", []byte("just some text"), "", "not an image"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DetectImageType(tc.data)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/favicon.ico":
			_, _ = w.Write([]byte("icon-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	data, err := Fetch(context.Background(), srv.Client(), srv.URL+"/favicon.ico")
	require.NoError(t, err)
	assert.Equal(t, []byte("icon-bytes"), data)

	_, err = Fetch(context.Background(), srv.Client(), srv.URL+"/missing.ico")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404")
}
