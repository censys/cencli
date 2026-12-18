package auth

import (
	"cmp"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/pkg/styles"
	"github.com/censys/cencli/internal/pkg/ui/rawtable"
	"github.com/censys/cencli/internal/store"
)

type listCommand struct {
	*command.BaseCommand
	result []listEntry
}

// listEntry is one saved profile. It never holds a secret.
type listEntry struct {
	Name             string          `json:"name"`
	Active           bool            `json:"active"`
	Kind             credential.Kind `json:"kind"`
	Account          string          `json:"account,omitempty"`
	ClientID         string          `json:"client_id,omitempty"`
	OrganizationID   string          `json:"organization_id,omitempty"`
	OrganizationName string          `json:"organization_name,omitempty"`
}

var _ command.Command = (*listCommand)(nil)

func newListCommand(cmdContext *command.Context) *listCommand {
	return &listCommand{BaseCommand: command.NewBaseCommand(cmdContext)}
}

func (c *listCommand) Use() string   { return "list" }
func (c *listCommand) Short() string { return "List saved profiles" }
func (c *listCommand) Long() string {
	return "List saved profiles and mark the active one. Secrets are never shown."
}

func (c *listCommand) Args() command.PositionalArgs { return command.ExactArgs(0) }

func (c *listCommand) DefaultOutputType() command.OutputType { return command.OutputTypeShort }

func (c *listCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeData, command.OutputTypeShort}
}

func (c *listCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *listCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	ctx := cmd.Context()
	profiles, err := c.Store().ListProfiles(ctx)
	if err != nil {
		return cenclierrors.NewCencliError(err)
	}
	var activeID int64
	active, err := c.Store().GetActiveProfile(ctx)
	switch {
	case err == nil:
		activeID = active.ID
	case !errors.Is(err, store.ErrProfileNotFound):
		return cenclierrors.NewCencliError(err)
	}

	c.result = make([]listEntry, 0, len(profiles))
	for _, p := range profiles {
		c.result = append(c.result, entryFor(p, p.ID == activeID))
	}
	return c.PrintData(c, c.result)
}

func entryFor(p *store.Profile, active bool) listEntry {
	e := listEntry{
		Name:             p.Name,
		Active:           active,
		Kind:             p.Kind,
		OrganizationID:   p.OrgID,
		OrganizationName: p.OrgName,
	}
	switch p.Kind {
	case store.ProfileKindBrowser:
		if sess, err := oauth.ParseSession(p.Credential); err == nil {
			e.Account = sess.Account()
		}
	case store.ProfileKindServiceAccount:
		if sa, err := credential.ParseServiceAccount(p.Credential); err == nil {
			e.ClientID = sa.ClientID
		}
	}
	return e
}

func (c *listCommand) RenderShort() cenclierrors.CencliError {
	if len(c.result) == 0 {
		formatter.Printf(formatter.Stdout, "No profiles are saved. Run `censys auth login` to add one.\n")
		return nil
	}

	gray := func(s string, _ listEntry) string { return styles.NewStyle(styles.ColorGray).Render(s) }
	columns := []rawtable.Column[listEntry]{
		{
			String: func(e listEntry) string {
				if e.Active {
					return "*"
				}
				return ""
			},
		},
		{
			Title:  "Name",
			String: func(e listEntry) string { return e.Name },
			Style:  func(s string, _ listEntry) string { return styles.NewStyle(styles.ColorTeal).Render(s) },
		},
		{
			Title:  "Kind",
			String: func(e listEntry) string { return kindLabel(e.Kind) },
		},
		{
			Title: "Account",
			String: func(e listEntry) string {
				return cmp.Or(e.Account, e.ClientID, "-")
			},
		},
		{
			Title: "Organization",
			String: func(e listEntry) string {
				if e.OrganizationID == "" {
					return "free account"
				}
				return cmp.Or(e.OrganizationName, "-")
			},
		},
		{
			Title:  "Organization ID",
			String: func(e listEntry) string { return cmp.Or(e.OrganizationID, "-") },
			Style:  gray,
		},
	}

	tbl := rawtable.New(
		columns,
		rawtable.WithHeaderStyle[listEntry](styles.NewStyle(styles.ColorOffWhite).Bold(true)),
		rawtable.WithStylesDisabled[listEntry](!formatter.StdoutIsTTY()),
	)
	title := styles.GlobalStyles.Signature.Bold(true).Render(fmt.Sprintf("Profiles (%d)", len(c.result)))
	formatter.Printf(formatter.Stdout, "\n%s\n\n%s\n", title, tbl.Render(c.result))
	return nil
}
