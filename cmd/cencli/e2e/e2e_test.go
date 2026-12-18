package e2e

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/censys/cencli/cmd/cencli/e2e/fixtures"
	"github.com/censys/cencli/cmd/cencli/e2e/lib"
	"github.com/stretchr/testify/require"
)

const (
	// If not set to true, the E2E tests will be skipped.
	enableE2ETestsEnvVar = "CENCLI_ENABLE_E2E_TESTS"
)

func TestE2E(t *testing.T) {
	if os.Getenv(enableE2ETestsEnvVar) != "true" {
		t.Skip("E2E tests are disabled. Set " + enableE2ETestsEnvVar + " to 'true' to run these tests")
		return
	}

	binaryPath := lib.FindBinary()
	require.NotEmpty(t, binaryPath, "Binary not built; run 'make censys' first")

	for command, fixtures := range fixtures.Fixtures() {
		t.Run(command, func(t *testing.T) {
			for _, fixture := range fixtures {
				t.Run(fixture.Name, func(t *testing.T) {
					dataDir := t.TempDir()
					runFixtureTest(t, binaryPath, dataDir, command, fixture)
				})
			}
		})
	}
}

func runFixtureTest(
	t *testing.T,
	binaryPath string,
	dataDir string,
	command string,
	fixture fixtures.Fixture,
) {
	if fixture.Skip != nil {
		if reason := fixture.Skip(); reason != "" {
			t.Skip(reason)
		}
	}
	env := append(lib.BaseEnv(), lib.E2EEnvVars(dataDir)...)
	if fixture.NeedsAuth {
		authEnv, err := lib.AuthEnv()
		require.NoError(t, err, "Failed to configure auth for fixture %s", fixture.Name)
		env = append(env, authEnv...)
	}

	ctx, cancel := context.WithTimeout(context.Background(), fixture.Timeout)
	defer cancel()

	// Special case: "root" means no subcommand, just run the binary with args
	var cmdArgs []string
	if command == "root" {
		cmdArgs = fixture.Args
	} else {
		cmdArgs = append([]string{command}, fixture.Args...)
	}

	cmd := exec.CommandContext(ctx, binaryPath, cmdArgs...)
	cmd.Env = env

	result := lib.RunCommand(cmd)
	require.NoError(t, result.Error, "failed to run command for fixture %s", fixture.Name)

	require.Equal(t, fixture.ExitCode, result.ExitCode, "unexpected exit code, stderr: %s", string(result.Stderr))
	fixture.Assert(t, result.Stdout, result.Stderr)
}

// TestE2EAuthLoginWithTokenFromStdin saves the test token as a profile from
// stdin, then runs a command with no credential variables at all.
func TestE2EAuthLoginWithTokenFromStdin(t *testing.T) {
	if os.Getenv(enableE2ETestsEnvVar) != "true" {
		t.Skip("E2E tests are disabled. Set " + enableE2ETestsEnvVar + " to 'true' to run these tests")
		return
	}
	binaryPath := lib.FindBinary()
	require.NotEmpty(t, binaryPath, "Binary not built; run 'make censys' first")
	token, orgID := os.Getenv(lib.AuthEnvVar), os.Getenv(lib.OrgIDEnvVar)
	require.NotEmpty(t, token, lib.AuthEnvVar+" must be set")
	require.NotEmpty(t, orgID, lib.OrgIDEnvVar+" must be set")

	env := append(lib.BaseEnv(), lib.E2EEnvVars(t.TempDir())...)

	login := exec.Command(binaryPath, "auth", "login", "--with-token", "--org-id", orgID)
	login.Env = env
	login.Stdin = strings.NewReader(token + "\n")
	// Check for the token before any assertion that prints the output.
	noToken := func(r lib.CommandResult) {
		require.False(t, strings.Contains(string(r.Stdout)+string(r.Stderr), token), "the output contains the token")
	}

	result := lib.RunCommand(login)
	noToken(result)
	require.NoError(t, result.Error)
	require.Equal(t, 0, result.ExitCode, "stderr: %s", string(result.Stderr))

	status := exec.Command(binaryPath, "auth", "status", "--output-format", "json")
	status.Env = env
	result = lib.RunCommand(status)
	noToken(result)
	require.Equal(t, 0, result.ExitCode, "stderr: %s", string(result.Stderr))
	require.Contains(t, string(result.Stdout), `"profile": "default"`)
	require.Contains(t, string(result.Stdout), orgID)
}
