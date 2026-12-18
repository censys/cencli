package config

import (
	"bytes"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/config"
	"github.com/censys/cencli/internal/pkg/formatter"
)

func TestMovedCommandsPrintTheReplacementWithoutTheirArguments(t *testing.T) {
	for _, args := range [][]string{
		{"auth", "add", "--value", "sekrit-token", "--name", "ci"},
		{"auth", "add", "--value=sekrit-token"},
		{"auth"},
		{"org-id", "add", "--value", "11111111-2222-3333-4444-555555555555"},
	} {
		var stdout, stderr bytes.Buffer
		formatter.Stdout, formatter.Stderr = &stdout, &stderr
		viper.Reset()
		cfg, err := config.New(t.TempDir())
		require.NoError(t, err)
		root, cerr := command.RootCommandToCobra(NewConfigCommand(command.NewCommandContext(cfg, nil)))
		require.NoError(t, cerr)
		root.SetArgs(args)

		runErr := root.Execute()
		require.Error(t, runErr, args)
		assert.Contains(t, runErr.Error(), "censys auth", args)
		assert.NotContains(t, runErr.Error()+stdout.String()+stderr.String(), "sekrit-token", args)
		assert.NotContains(t, runErr.Error(), "11111111-2222-3333-4444-555555555555", args)
	}
}
