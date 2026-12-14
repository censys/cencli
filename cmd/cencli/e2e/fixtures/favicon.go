package fixtures

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/censys/cencli/cmd/cencli/e2e/fixtures/golden"
)

// faviconFixturePath is the Spring Boot default favicon (Shodan hash 116323821),
// relative to the e2e package directory the binary runs in.
const faviconFixturePath = "../../../internal/pkg/favicon/testdata/spring-boot.ico"

var faviconFixtures = []Fixture{
	{
		Name:      "help",
		Args:      []string{"--help"},
		ExitCode:  0,
		Timeout:   1 * time.Second,
		NeedsAuth: false,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			assertGoldenFile(t, golden.FaviconHelpStdout, stdout, 0)
		},
	},
	{
		Name:      "help with no args",
		Args:      []string{},
		ExitCode:  0,
		Timeout:   1 * time.Second,
		NeedsAuth: false,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			assertGoldenFile(t, golden.FaviconHelpStdout, stdout, 0)
		},
	},
	{
		Name:      "search help",
		Args:      []string{"search", "--help"},
		ExitCode:  0,
		Timeout:   1 * time.Second,
		NeedsAuth: false,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			assertGoldenFile(t, golden.FaviconSearchHelpStdout, stdout, 0)
		},
	},
	{
		Name:      "search missing arg",
		Args:      []string{"search"},
		ExitCode:  2,
		Timeout:   1 * time.Second,
		NeedsAuth: false,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			assert.Contains(t, string(stderr), "requires at least 1 arg")
		},
	},
	{
		Name:      "search print-only",
		Args:      []string{"search", "--print-only", "--hash", "shodan", faviconFixturePath},
		ExitCode:  0,
		Timeout:   2 * time.Second,
		NeedsAuth: false,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			v := unmarshalJSONAny[[]map[string]any](t, stdout)
			if assert.Len(t, v, 1) {
				assert.EqualValues(t, 116323821, v[0]["shodan"])
				assert.Equal(t, "a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b", v[0]["sha256"])
				assert.Contains(t, v[0]["query"], "host.services.endpoints.http.favicons.hash_shodan = 116323821")
			}
		},
	},
	{
		Name:      "search with no usable favicons",
		Args:      []string{"search", "--print-only", "does-not-exist.ico"},
		ExitCode:  1,
		Timeout:   2 * time.Second,
		NeedsAuth: false,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			assert.Contains(t, string(stderr), "skipping does-not-exist.ico")
			assert.Contains(t, string(stderr), "No Favicons To Search")
		},
	},
	{
		Name:      "search",
		Args:      []string{"search", "-n", "2", faviconFixturePath},
		ExitCode:  0,
		Timeout:   10 * time.Second,
		NeedsAuth: true,
		Assert: func(t *testing.T, stdout, stderr []byte) {
			assertHas200(t, stderr)
			v := unmarshalJSONAny[[]map[string]any](t, stdout)
			for _, hit := range v {
				assert.Equal(t, faviconFixturePath, hit["source"])
			}
		},
	},
}
