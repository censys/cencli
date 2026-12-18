package root

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	storemocks "github.com/censys/cencli/gen/store/mocks"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/config"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	authdom "github.com/censys/cencli/internal/pkg/domain/auth"
	"github.com/censys/cencli/internal/pkg/formatter"
)

var ansiRegexp = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiRegexp.ReplaceAllString(s, "") }

func TestRoot_HelpListsCommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	formatter.Stdout = &stdout
	formatter.Stderr = &stderr

	// Ensure clean Viper state per test to avoid leaking template paths
	viper.Reset()
	cfg, err := config.New(t.TempDir())
	require.NoError(t, err)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ctx := command.NewCommandContext(cfg, storemocks.NewMockStore(ctrl))

	root, cerr := command.RootCommandToCobra(NewRootCommand(ctx))
	require.NoError(t, cerr)

	root.SetArgs([]string{"--help"})
	require.NoError(t, root.Execute())

	out := stripANSI(stdout.String())
	require.Contains(t, out, "Available Commands:")
	// Assert essential commands present
	require.Contains(t, out, "view")
	require.Contains(t, out, "search")
}

func TestRootHelpFunc_WithSubcommands(t *testing.T) {
	// Build a real root command through our adapter to ensure available subcommands are wired
	viper.Reset()
	cfg, err := config.New(t.TempDir())
	require.NoError(t, err)
	ctx := command.NewCommandContext(cfg, nil)
	root := NewRootCommand(ctx)
	cobraCmd, cErr := command.RootCommandToCobra(root)
	if cErr != nil {
		t.Fatalf("RootCommandToCobra: %v", cErr)
	}

	out := stripANSI(rootHelpFunc(formatter.Stdout, cobraCmd))

	if !strings.Contains(out, "censys - The Censys CLI") {
		t.Fatalf("expected welcome header in help output, got: %s", out)
	}
	// Ensure key subcommands appear by name
	for _, name := range []string{"view", "config", "search", "aggregate", "version"} {
		if !strings.Contains(out, name) {
			t.Fatalf("expected subcommand %q listed, got: %s", name, out)
		}
	}
}

func TestRootHelpFunc_NoSubcommands(t *testing.T) {
	// Simulate no subcommands by constructing a minimal cobra command
	cobraCmd, _ := command.RootCommandToCobra(&Command{BaseCommand: command.NewBaseCommand(command.NewCommandContext(&config.Config{}, nil))})
	// Remove children
	cobraCmd.ResetCommands()
	out := stripANSI(rootHelpFunc(formatter.Stdout, cobraCmd))
	if strings.Contains(out, "Available Commands:") {
		t.Fatalf("did not expect Available Commands section when none exist, got: %s", out)
	}
}

// The API client is built after cobra parses flags, so the factory sees flag
// values, and commands that never call the API never build a client.
func TestRoot_ClientFactoryRunsAfterFlagParsing(t *testing.T) {
	run := func(t *testing.T, args ...string) (calls int, seenHTTPTimeout time.Duration, execErr error) {
		t.Helper()
		formatter.Stdout, formatter.Stderr = &bytes.Buffer{}, &bytes.Buffer{}
		viper.Reset()
		cfg, err := config.New(t.TempDir())
		require.NoError(t, err)
		ds := storemocks.NewMockStore(gomock.NewController(t))
		ctx := command.NewCommandContext(cfg, ds, command.WithGetenv(envToken), command.WithClientFactory(func(credential.Selection) (client.Client, error) {
			calls++
			seenHTTPTimeout = cfg.Timeouts.HTTP
			return nil, authdom.ErrAuthNotFound
		}))
		root, cerr := command.RootCommandToCobra(NewRootCommand(ctx))
		require.NoError(t, cerr)
		root.SetArgs(args)
		execErr = root.Execute()
		return calls, seenHTTPTimeout, execErr
	}

	t.Run("a command that calls the API sees --timeout-http", func(t *testing.T) {
		calls, timeout, err := run(t, "view", "8.8.8.8", "--timeout-http", "17s")
		require.ErrorContains(t, err, "No credential is configured")
		require.Equal(t, 1, calls)
		require.Equal(t, 17*time.Second, timeout)
	})

	t.Run("help and version never build the client", func(t *testing.T) {
		for _, args := range [][]string{{"--help"}, {"version"}, {"view", "--help"}} {
			calls, _, err := run(t, args...)
			require.NoError(t, err, "args %v", args)
			require.Zero(t, calls, "args %v", args)
		}
	})
}

// envToken supplies a personal access token through CENSYS_API_TOKEN, so
// credential selection succeeds without reading the store.
func envToken(key string) string {
	if key == credential.EnvAPIToken {
		return "test-token"
	}
	return ""
}
