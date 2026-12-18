package auth

import (
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
)

type listCommand struct {
	*command.BaseCommand
	result []listEntry
}

// listEntry is one saved profile. It never holds a secret.
type listEntry struct {
	Name             string `json:"name"`
	Active           bool   `json:"active"`
	Kind             string `json:"kind"`
	Account          string `json:"account,omitempty"`
	ClientID         string `json:"client_id,omitempty"`
	OrganizationID   string `json:"organization_id,omitempty"`
	OrganizationName string `json:"organization_name,omitempty"`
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
	if active, err := c.Store().GetActiveProfile(ctx); err == nil {
		activeID = active.ID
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
		Kind:             string(p.Kind),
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
	w := tabwriter.NewWriter(formatter.Stdout, 0, 0, 3, ' ', 0)
	formatter.Println(w, "  NAME\tKIND\tACCOUNT\tORGANIZATION")
	for _, e := range c.result {
		marker := " "
		if e.Active {
			marker = "*"
		}
		account := e.Account
		if e.ClientID != "" {
			account = e.ClientID
		}
		if account == "" {
			account = "-"
		}
		org := orgLabel(e.OrganizationID, e.OrganizationName)
		switch {
		case org == "" && e.Kind == string(credential.KindPersonalAccessToken):
			org = "free account (per command)"
		case org == "":
			org = "free account"
		case e.Kind == string(credential.KindPersonalAccessToken):
			org += " (default)"
		}
		formatter.Println(w, marker+" "+e.Name+"\t"+kindLabel(credential.Kind(e.Kind))+"\t"+account+"\t"+org)
	}
	if err := w.Flush(); err != nil {
		return cenclierrors.NewCencliError(err)
	}
	return nil
}
