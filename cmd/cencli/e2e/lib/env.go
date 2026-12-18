package lib

import (
	"fmt"
	"os"
	"strings"
)

const (
	AuthEnvVar  = "CENSYS_API_TOKEN"
	OrgIDEnvVar = "CENSYS_ORG_ID"
)

// credentialEnvVars authenticate the CLI without a saved profile. BaseEnv
// removes them, so a test is authenticated only when it asks to be.
var credentialEnvVars = []string{
	"CENSYS_API_TOKEN",
	"CENSYS_CLIENT_ID",
	"CENSYS_CLIENT_SECRET",
	"CENSYS_ORG_ID",
	"CENSYS_PROFILE",
}

// E2EEnvVars returns the environment variables that are used for all e2e tests.
// It configures a custom data directory and disables color/spinner output for deterministic testing.
// If the data dir is empty, which will be the case for the smoke test,
// then that environment variable is not set.
func E2EEnvVars(dataDir string) []string {
	res := []string{
		"CENCLI_NO_COLOR=1",
		"CENCLI_NO_SPINNER=1",
	}
	if dataDir != "" {
		res = append(res, "CENCLI_DATA_DIR="+dataDir)
	}
	return res
}

// BaseEnv returns the parent environment without the credential variables.
func BaseEnv() []string {
	out := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		credential := false
		for _, v := range credentialEnvVars {
			if name == v {
				credential = true
				break
			}
		}
		if !credential {
			out = append(out, kv)
		}
	}
	return out
}

// AuthEnv returns the personal access token and organization variables for a
// test that needs authentication. It requires CENSYS_API_TOKEN and
// CENSYS_ORG_ID in the parent environment.
func AuthEnv() ([]string, error) {
	pat := os.Getenv(AuthEnvVar)
	if pat == "" {
		return nil, fmt.Errorf("%s is not set", AuthEnvVar)
	}
	orgID := os.Getenv(OrgIDEnvVar)
	if orgID == "" {
		return nil, fmt.Errorf("%s is not set", OrgIDEnvVar)
	}
	return []string{AuthEnvVar + "=" + pat, OrgIDEnvVar + "=" + orgID}, nil
}
