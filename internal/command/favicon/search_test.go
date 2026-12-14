package favicon

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	searchmocks "github.com/censys/cencli/gen/app/search/mocks"
	storemocks "github.com/censys/cencli/gen/store/mocks"
	"github.com/censys/cencli/internal/app/search"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/config"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/domain/assets"
	"github.com/censys/cencli/internal/pkg/domain/responsemeta"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/store"
	"github.com/censys/censys-sdk-go/models/components"
)

const (
	springBootSHA256 = "a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b"
	springBootShodan = 116323821
)

var (
	pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x10")
	svgBytes = []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"></svg>`)
)

// testEnv is a temp directory holding favicon fixtures. Tests chdir into it so
// relative paths and globs behave like they would for a user.
type testEnv struct {
	dir string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	require.NoError(t, os.Mkdir(assetsDir, 0o755))

	ico, err := os.ReadFile("../../pkg/favicon/testdata/spring-boot.ico")
	require.NoError(t, err)
	write := func(name string, data []byte) {
		require.NoError(t, os.WriteFile(filepath.Join(assetsDir, name), data, 0o600))
	}
	write("spring.ico", ico)
	write("logo.png", pngBytes)
	write("logo.svg", svgBytes)
	write("notes.txt", []byte("not an image"))
	write("empty.ico", nil)
	require.NoError(t, os.Mkdir(filepath.Join(assetsDir, "subdir"), 0o755))

	t.Chdir(dir)
	return &testEnv{dir: dir}
}

type runResult struct {
	stdout, stderr string
	err            error
}

// globals are settings normally given as root-level flags (e.g. output-format,
// quiet). The config is re-unmarshaled from viper at runtime, so they are set
// through viper, as in the search command tests.
type globals map[string]any

func run(t *testing.T, svc search.Service, httpClient *http.Client, args ...string) runResult {
	t.Helper()
	return runWith(t, svc, httpClient, nil, args...)
}

func runWith(t *testing.T, svc search.Service, httpClient *http.Client, g globals, args ...string) runResult {
	t.Helper()
	viper.Reset()
	cfg, err := config.New(t.TempDir())
	require.NoError(t, err)
	for k, v := range g {
		viper.Set(k, v)
	}

	var stdout, stderr bytes.Buffer
	formatter.Stdout = &stdout
	formatter.Stderr = &stderr

	ctrl := gomock.NewController(t)
	st := storemocks.NewMockStore(ctrl)
	st.EXPECT().GetLastUsedGlobalByName(gomock.Any(), gomock.Any()).
		Return((*store.ValueForGlobal)(nil), store.ErrGlobalNotFound).AnyTimes()

	var opts []command.ContextOpts
	if svc != nil {
		opts = append(opts, command.WithSearchService(svc))
	}
	cmdContext := command.NewCommandContext(cfg, st, opts...)

	var cmdOpts []SearchCommandOpt
	if httpClient != nil {
		cmdOpts = append(cmdOpts, WithHTTPClient(httpClient))
	}
	rootCmd, cerr := command.RootCommandToCobra(NewSearchCommand(cmdContext, cmdOpts...))
	require.NoError(t, cerr)
	rootCmd.SetArgs(args)
	execErr := rootCmd.Execute()
	return runResult{stdout: stdout.String(), stderr: stderr.String(), err: execErr}
}

func hostResult(ips ...string) search.Result {
	hits := make([]assets.Asset, 0, len(ips))
	for _, ip := range ips {
		hits = append(hits, &assets.Host{Host: components.Host{IP: strPtr(ip)}})
	}
	return search.Result{
		Meta: &responsemeta.ResponseMeta{
			Method:  "POST",
			URL:     "https://api.platform.censys.io/v3/global/search/query",
			Status:  200,
			Latency: 10 * time.Millisecond,
		},
		Hits:      hits,
		TotalHits: int64(len(hits)),
	}
}

func strPtr(s string) *string { return &s }

// queryContains matches search.Params whose query contains the given substring.
func queryContains(sub string) gomock.Matcher {
	return gomock.Cond(func(x any) bool {
		p, ok := x.(search.Params)
		return ok && strings.Contains(p.Query, sub)
	})
}

func decodePrintOnly(t *testing.T, stdout string) []hashedFavicon {
	t.Helper()
	var out []hashedFavicon
	require.NoError(t, json.Unmarshal([]byte(stdout), &out), stdout)
	return out
}

func TestFaviconSearch_PrintOnly(t *testing.T) {
	t.Run("json - hashes and query, no API call and no credentials needed", func(t *testing.T) {
		newTestEnv(t)
		// No search service and no client: any attempt to search would error.
		res := run(t, nil, nil, "--print-only", "assets/spring.ico")
		require.NoError(t, res.err)

		got := decodePrintOnly(t, res.stdout)
		require.Len(t, got, 1)
		assert.Equal(t, "assets/spring.ico", got[0].Source)
		assert.Equal(t, "0488faca4c19046b94d07c3ee83cf9d6", got[0].MD5)
		assert.Equal(t, springBootSHA256, got[0].SHA256)
		assert.Equal(t, int32(springBootShodan), got[0].Shodan)
		assert.Equal(t,
			`host.services.endpoints.http.favicons.hash_sha256 = "`+springBootSHA256+
				`" or web.endpoints.http.favicons.hash_sha256 = "`+springBootSHA256+`"`,
			got[0].Query)
	})

	t.Run("--hash selects the query field", func(t *testing.T) {
		newTestEnv(t)
		res := run(t, nil, nil, "--print-only", "--hash", "shodan", "assets/spring.ico")
		require.NoError(t, res.err)
		got := decodePrintOnly(t, res.stdout)
		require.Len(t, got, 1)
		assert.Equal(t,
			"host.services.endpoints.http.favicons.hash_shodan = 116323821 or web.endpoints.http.favicons.hash_shodan = 116323821",
			got[0].Query)

		res = run(t, nil, nil, "--print-only", "--hash", "MD5", "assets/spring.ico")
		require.NoError(t, res.err)
		assert.Contains(t, decodePrintOnly(t, res.stdout)[0].Query, `hash_md5 = "0488faca4c19046b94d07c3ee83cf9d6"`)
	})

	t.Run("short format prints a block per favicon", func(t *testing.T) {
		newTestEnv(t)
		res := runWith(t, nil, nil, globals{"output-format": "short"}, "--print-only", "assets/spring.ico", "assets/logo.png")
		require.NoError(t, res.err)
		assert.Contains(t, res.stdout, "assets/spring.ico")
		assert.Contains(t, res.stdout, "assets/logo.png")
		assert.Contains(t, res.stdout, "Shodan: 116323821")
		assert.Contains(t, res.stdout, "SHA-256: "+springBootSHA256)
		assert.Contains(t, res.stdout, "Query: host.services.endpoints.http.favicons.hash_sha256")
	})

	t.Run("template format falls back to the short blocks", func(t *testing.T) {
		newTestEnv(t)
		res := runWith(t, nil, nil, globals{"output-format": "template"}, "--print-only", "assets/spring.ico")
		require.NoError(t, res.err)
		assert.Contains(t, res.stdout, "Shodan: 116323821")
	})
}

func TestFaviconSearch_InputHandling(t *testing.T) {
	t.Run("quoted glob expands and skips non-images, empty files and directories", func(t *testing.T) {
		newTestEnv(t)
		res := run(t, nil, nil, "--print-only", "assets/*")
		require.NoError(t, res.err)

		got := decodePrintOnly(t, res.stdout)
		var sources []string
		for _, f := range got {
			sources = append(sources, f.Source)
		}
		assert.Equal(t, []string{"assets/logo.png", "assets/logo.svg", "assets/spring.ico"}, sources)

		assert.Contains(t, res.stderr, "Warning: skipping assets/empty.ico: file is empty")
		assert.Contains(t, res.stderr, "Warning: skipping assets/notes.txt: not an image")
		assert.Contains(t, res.stderr, "Warning: skipping assets/subdir: is a directory")
	})

	t.Run("shell-expanded args behave like the quoted glob", func(t *testing.T) {
		newTestEnv(t)
		matches, err := filepath.Glob("assets/*")
		require.NoError(t, err)
		res := run(t, nil, nil, append([]string{"--print-only"}, matches...)...)
		require.NoError(t, res.err)
		assert.Len(t, decodePrintOnly(t, res.stdout), 3)
	})

	t.Run("missing files and unmatched globs warn but do not fail the run", func(t *testing.T) {
		newTestEnv(t)
		res := run(t, nil, nil, "--print-only", "nope.ico", "assets/*.gif", "assets/spring.ico")
		require.NoError(t, res.err)
		assert.Len(t, decodePrintOnly(t, res.stdout), 1)
		assert.Contains(t, res.stderr, "Warning: skipping nope.ico: no such file or directory")
		assert.Contains(t, res.stderr, "Warning: skipping assets/*.gif: no files match pattern")
	})

	t.Run("--quiet suppresses skip warnings", func(t *testing.T) {
		newTestEnv(t)
		res := runWith(t, nil, nil, globals{"quiet": true}, "--print-only", "nope.ico", "assets/spring.ico")
		require.NoError(t, res.err)
		assert.NotContains(t, res.stderr, "Warning")
	})

	t.Run("errors when no input is a usable favicon", func(t *testing.T) {
		newTestEnv(t)
		res := run(t, nil, nil, "--print-only", "assets/notes.txt", "nope.ico")
		require.Error(t, res.err)
		var target NoFaviconsError
		require.ErrorAs(t, res.err, &target)
		assert.Contains(t, res.err.Error(), "none of the 2 input(s)")
	})

	t.Run("requires at least one argument", func(t *testing.T) {
		newTestEnv(t)
		res := run(t, nil, nil, "--print-only")
		require.Error(t, res.err)
		var target command.ArgCountError
		require.ErrorAs(t, res.err, &target)
	})

	t.Run("rejects an unsupported hash type", func(t *testing.T) {
		newTestEnv(t)
		res := run(t, nil, nil, "--print-only", "--hash", "phash", "assets/spring.ico")
		require.Error(t, res.err)
		var target InvalidHashTypeError
		require.ErrorAs(t, res.err, &target)
	})

	t.Run("URL inputs are downloaded and non-image responses skipped", func(t *testing.T) {
		newTestEnv(t)
		ico, err := os.ReadFile("assets/spring.ico")
		require.NoError(t, err)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/favicon.ico":
				_, _ = w.Write(ico)
			case "/html":
				_, _ = w.Write([]byte("<html><body>not found</body></html>"))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		res := run(t, nil, srv.Client(), "--print-only",
			srv.URL+"/favicon.ico", srv.URL+"/html", srv.URL+"/missing.ico")
		require.NoError(t, res.err)
		got := decodePrintOnly(t, res.stdout)
		require.Len(t, got, 1)
		assert.Equal(t, srv.URL+"/favicon.ico", got[0].Source)
		assert.Equal(t, int32(springBootShodan), got[0].Shodan)
		assert.Contains(t, res.stderr, "/html: not an image")
		assert.Contains(t, res.stderr, "/missing.ico: unexpected HTTP status 404")
	})
}

func TestFaviconSearch_Search(t *testing.T) {
	t.Run("one search per favicon, hits labeled by source", func(t *testing.T) {
		newTestEnv(t)
		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		gomock.InOrder(
			svc.EXPECT().Search(gomock.Any(), queryContains(springBootSHA256)).Return(hostResult("1.1.1.1", "2.2.2.2"), nil),
			svc.EXPECT().Search(gomock.Any(), queryContains("hash_sha256")).Return(hostResult("3.3.3.3"), nil),
		)

		res := run(t, svc, nil, "assets/spring.ico", "assets/logo.png")
		require.NoError(t, res.err)

		var got []map[string]any
		require.NoError(t, json.Unmarshal([]byte(res.stdout), &got), res.stdout)
		require.Len(t, got, 3)
		assert.Equal(t, "assets/spring.ico", got[0]["source"])
		assert.Equal(t, "1.1.1.1", got[0]["host"].(map[string]any)["ip"])
		assert.Equal(t, "assets/spring.ico", got[1]["source"])
		assert.Equal(t, "assets/logo.png", got[2]["source"])
		assert.Equal(t, "3.3.3.3", got[2]["host"].(map[string]any)["ip"])

		assert.Contains(t, res.stderr, "assets/spring.ico: 2 hits")
		assert.Contains(t, res.stderr, "assets/logo.png: 1 hit")
	})

	t.Run("passes the search flags through to the search service", func(t *testing.T) {
		newTestEnv(t)
		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		svc.EXPECT().Search(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ any, p search.Params) (search.Result, cenclierrors.CencliError) {
				assert.Equal(t, uint64(5), p.PageSize.MustGet())
				assert.False(t, p.MaxPages.IsPresent(), "-1 means all pages")
				assert.Equal(t, []string{"host.ip"}, p.Fields)
				assert.Equal(t, "550e8400-e29b-41d4-a716-446655440000", p.CollectionID.MustGet().String())
				assert.Contains(t, p.Query, "hash_shodan = 116323821")
				return hostResult(), nil
			})

		res := run(t, svc, nil, "-n", "5", "-p", "-1", "-f", "host.ip",
			"-c", "550e8400-e29b-41d4-a716-446655440000", "--hash", "shodan", "assets/spring.ico")
		require.NoError(t, res.err)
		assert.Contains(t, res.stderr, "assets/spring.ico: 0 hits")
	})

	t.Run("identical favicons share a single API call", func(t *testing.T) {
		env := newTestEnv(t)
		ico, err := os.ReadFile("assets/spring.ico")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(env.dir, "copy.ico"), ico, 0o600))

		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		svc.EXPECT().Search(gomock.Any(), gomock.Any()).Return(hostResult("1.1.1.1"), nil).Times(1)

		res := run(t, svc, nil, "assets/spring.ico", "copy.ico")
		require.NoError(t, res.err)
		var got []map[string]any
		require.NoError(t, json.Unmarshal([]byte(res.stdout), &got))
		require.Len(t, got, 2)
		assert.Equal(t, "assets/spring.ico", got[0]["source"])
		assert.Equal(t, "copy.ico", got[1]["source"])
	})

	t.Run("short output groups hits under a header per favicon", func(t *testing.T) {
		newTestEnv(t)
		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		svc.EXPECT().Search(gomock.Any(), gomock.Any()).Return(hostResult("1.1.1.1"), nil)
		svc.EXPECT().Search(gomock.Any(), gomock.Any()).Return(hostResult(), nil)

		res := runWith(t, svc, nil, globals{"output-format": "short"}, "assets/spring.ico", "assets/logo.png")
		require.NoError(t, res.err)
		assert.Contains(t, res.stdout, "assets/spring.ico (1 hit)")
		assert.Contains(t, res.stdout, "1.1.1.1")
		assert.Contains(t, res.stdout, "assets/logo.png (0 hits)")
		assert.Less(t, strings.Index(res.stdout, "assets/spring.ico"), strings.Index(res.stdout, "assets/logo.png"))
	})

	t.Run("template output labels hits with their source", func(t *testing.T) {
		newTestEnv(t)
		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		svc.EXPECT().Search(gomock.Any(), gomock.Any()).Return(hostResult("1.1.1.1"), nil)

		res := runWith(t, svc, nil, globals{"output-format": "template"}, "assets/spring.ico")
		require.NoError(t, res.err)
		assert.Contains(t, res.stdout, "Source: assets/spring.ico")
		assert.Contains(t, res.stdout, "1.1.1.1")
	})

	t.Run("an error on the first search fails the command", func(t *testing.T) {
		newTestEnv(t)
		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		svc.EXPECT().Search(gomock.Any(), gomock.Any()).
			Return(search.Result{}, cenclierrors.NewCencliError(errors.New("unauthorized")))

		res := run(t, svc, nil, "assets/spring.ico", "assets/logo.png")
		require.Error(t, res.err)
		assert.Contains(t, res.err.Error(), "unauthorized")
		assert.Empty(t, res.stdout)
	})

	t.Run("a later error keeps earlier results and reports partial data", func(t *testing.T) {
		newTestEnv(t)
		ctrl := gomock.NewController(t)
		svc := searchmocks.NewMockSearchService(ctrl)
		gomock.InOrder(
			svc.EXPECT().Search(gomock.Any(), gomock.Any()).Return(hostResult("1.1.1.1"), nil),
			svc.EXPECT().Search(gomock.Any(), gomock.Any()).
				Return(search.Result{}, cenclierrors.NewCencliError(errors.New("rate limited"))),
		)

		res := run(t, svc, nil, "assets/spring.ico", "assets/logo.png", "assets/logo.svg")
		require.NoError(t, res.err)
		assert.Contains(t, res.stdout, "1.1.1.1")
		assert.Contains(t, res.stderr, "rate limited")
		assert.Contains(t, res.stderr, "some data was successfully retrieved")
		assert.Equal(t, 1, strings.Count(res.stderr, "some data was successfully retrieved"))
	})
}
