package favicon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MaxFaviconSize caps how many bytes are read from a file or URL. Real favicons
// are tiny; the cap guards against accidentally hashing huge files or responses.
const MaxFaviconSize = 5 << 20 // 5 MiB

// Skipped describes an input that was not hashed, and why.
type Skipped struct {
	Input  string `json:"input"`
	Reason string `json:"reason"`
}

// IsURL reports whether arg is an http(s) URL rather than a local path.
func IsURL(arg string) bool {
	lower := strings.ToLower(arg)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// ExpandInputs resolves command arguments into an ordered, de-duplicated list
// of URLs and file paths.
//
// Arguments are usually already expanded by the shell (assets/*). Quoted globs
// ('assets/*.ico') are expanded here with filepath.Glob. An argument that names
// an existing path is used literally, even if it contains glob characters, so
// files such as "icon[1].png" still work. Arguments that resolve to nothing are
// reported in skipped.
func ExpandInputs(args []string) (inputs []string, skipped []Skipped) {
	seen := make(map[string]bool)
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			inputs = append(inputs, s)
		}
	}

	for _, arg := range args {
		switch {
		case IsURL(arg):
			add(arg)
		case pathExists(arg):
			add(filepath.Clean(arg))
		case hasGlobMeta(arg):
			matches, err := filepath.Glob(arg)
			if err != nil {
				skipped = append(skipped, Skipped{Input: arg, Reason: fmt.Sprintf("invalid glob pattern: %v", err)})
				continue
			}
			if len(matches) == 0 {
				skipped = append(skipped, Skipped{Input: arg, Reason: "no files match pattern"})
				continue
			}
			sort.Strings(matches)
			for _, m := range matches {
				add(filepath.Clean(m))
			}
		default:
			skipped = append(skipped, Skipped{Input: arg, Reason: "no such file or directory"})
		}
	}
	return inputs, skipped
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func hasGlobMeta(p string) bool {
	return strings.ContainsAny(p, `*?[`)
}

// ReadFile reads a local favicon file, rejecting directories and files larger
// than MaxFaviconSize.
func ReadFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("is a directory")
	}
	if info.Size() > MaxFaviconSize {
		return nil, fmt.Errorf("file is larger than %d bytes", MaxFaviconSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readCapped(f)
}

// Fetch downloads a favicon from an http(s) URL. Only a 200 response is accepted.
func Fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %s", resp.Status)
	}
	return readCapped(resp.Body)
}

func readCapped(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxFaviconSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFaviconSize {
		return nil, fmt.Errorf("content is larger than %d bytes", MaxFaviconSize)
	}
	return data, nil
}

// DetectImageType returns the image MIME type of data, or an error if data is
// empty or does not look like an image. Raster formats are detected by magic
// bytes (ICO, PNG, GIF, JPEG, BMP, WebP); SVG is detected by an <svg> element
// near the start of the content.
func DetectImageType(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("file is empty")
	}
	contentType := http.DetectContentType(data)
	if strings.HasPrefix(contentType, "image/") {
		return contentType, nil
	}
	if looksLikeSVG(data) {
		return "image/svg+xml", nil
	}
	return "", fmt.Errorf("not an image (detected %s)", contentType)
}

func looksLikeSVG(data []byte) bool {
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	return bytes.Contains(bytes.ToLower(head), []byte("<svg"))
}
