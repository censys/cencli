package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/command/root"
	"github.com/censys/cencli/internal/config"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/styles"
	"github.com/censys/cencli/internal/store"
)

func dataDir() (string, error) {
	if override := os.Getenv("CENCLI_DATA_DIR"); override != "" {
		if err := os.MkdirAll(override, 0o700); err != nil {
			return "", err
		}
		return override, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, ".config", "cencli")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func main() {
	os.Exit(run())
}

func run() int {
	dir, err := dataDir()
	if err != nil {
		formatter.PrintError(err, nil)
		return 1
	}

	ds, err := store.New(dir, store.OnMigrated(printUpgradeNotice))
	if err != nil {
		formatter.PrintError(err, nil)
		return 1
	}

	cfg, err := config.New(dir)
	if err != nil {
		formatter.PrintError(err, nil)
		return 1
	}

	commandCtx := command.NewCommandContext(cfg, ds,
		command.WithClientFactory(func(sel credential.Selection) (client.Client, error) {
			return client.NewCensysSDK(ds, cfg, sel)
		}),
	)

	rootCmd, err := command.RootCommandToCobra(root.NewRootCommand(commandCtx))
	if err != nil {
		formatter.PrintError(err, nil)
		return 1
	}

	// Signal-aware execution
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	cmd, err := rootCmd.ExecuteContextC(sigCtx)
	if err != nil {
		formatter.PrintError(err, cmd)
		return formatter.ExitCode(err)
	}
	return 0
}

// printUpgradeNotice tells the user, once, that stored credentials moved into
// profiles.
func printUpgradeNotice(r store.MigrationReport) {
	info := styles.GlobalStyles.Info
	if r.Profiles > 0 {
		formatter.Println(formatter.Stderr, info.Render(fmt.Sprintf("Moved %d saved credential(s) into profiles. Run `censys auth list` to see them.", r.Profiles)))
	}
	if len(r.DroppedOrgIDs) > 0 {
		formatter.Println(formatter.Stderr, info.Render("These organization IDs were not kept: "+strings.Join(r.DroppedOrgIDs, ", ")))
	}
}
