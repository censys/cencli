package auth

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
)

type statusCommand struct {
	*command.BaseCommand
	result statusResult
}

// statusResult is the machine-readable view of the chosen credential, rendered
// directly for data output (json/yaml/tree) and summarized by RenderShort.
type statusResult struct {
	Authenticated    bool       `json:"authenticated"`
	Source           string     `json:"source,omitempty"`
	Profile          string     `json:"profile,omitempty"`
	Kind             string     `json:"kind,omitempty"`
	Account          string     `json:"account,omitempty"`
	ClientID         string     `json:"client_id,omitempty"`
	Scope            string     `json:"scope,omitempty"`
	OrganizationID   string     `json:"organization_id,omitempty"`
	OrganizationName string     `json:"organization_name,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
}

// Values for statusResult.Scope. They are part of the data output contract.
const (
	// scopeOrganization: the credential is bound to one organization.
	scopeOrganization = "organization"
	// scopeFreeAccount: a browser login bound to the free account.
	scopeFreeAccount = "free_account"
	// scopePerCommand: a personal access token, whose organization can change
	// per command.
	scopePerCommand = "per_command"
)

var _ command.Command = (*statusCommand)(nil)

func newStatusCommand(cmdContext *command.Context) *statusCommand {
	return &statusCommand{
		BaseCommand: command.NewBaseCommand(cmdContext),
	}
}

func (c *statusCommand) Use() string   { return "status" }
func (c *statusCommand) Short() string { return "Show the credential the next command will use" }
func (c *statusCommand) Long() string {
	return `Show the credential the next command will use, and where it came from:
--profile, the CENSYS_API_TOKEN or CENSYS_CLIENT_ID environment variables,
CENSYS_PROFILE, or the active profile.

This makes no network call, except for a Service Account from the environment,
where it asks the authorization server for the organization.`
}

func (c *statusCommand) Args() command.PositionalArgs { return command.ExactArgs(0) }

func (c *statusCommand) DefaultOutputType() command.OutputType {
	return command.OutputTypeShort
}

func (c *statusCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeData, command.OutputTypeShort}
}

func (c *statusCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *statusCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	result, err := c.gatherStatus(cmd.Context())
	if err != nil {
		return err
	}
	c.result = result
	return c.PrintData(c, c.result)
}

func (c *statusCommand) gatherStatus(ctx context.Context) (statusResult, cenclierrors.CencliError) {
	sel, err := c.SelectCredential(ctx)
	if errors.Is(err, credential.ErrNoCredential) {
		return statusResult{Authenticated: false}, nil
	}
	if err != nil {
		return statusResult{}, cenclierrors.NewCencliError(err)
	}

	info := sel.Info
	r := statusResult{
		Authenticated:    true,
		Source:           info.Source.String(),
		Profile:          info.Profile,
		Kind:             string(info.Kind),
		OrganizationID:   info.OrgID,
		OrganizationName: info.OrgName,
	}
	switch info.Kind {
	case credential.KindPersonalAccessToken:
		r.Scope = scopePerCommand
	case credential.KindBrowser:
		r.Account = info.Account
		r.Scope = scopeOrganization
		if info.OrgID == "" {
			r.Scope = scopeFreeAccount
		}
		if sess, perr := oauth.ParseSession(sel.Profile.Credential); perr == nil && sess.AccessToken != "" && !sess.ExpiresAt.IsZero() {
			r.ExpiresAt = &sess.ExpiresAt
		}
	case credential.KindServiceAccount:
		r.ClientID = info.Account
		r.Scope = scopeOrganization
		if sel.Profile != nil {
			if sa, perr := credential.ParseServiceAccount(sel.Profile.Credential); perr == nil && sa.AccessToken != "" && !sa.ExpiresAt.IsZero() {
				r.ExpiresAt = &sa.ExpiresAt
			}
		}
		if r.OrganizationID == "" {
			cli, cerr := c.APIClient()
			if cerr != nil {
				return statusResult{}, cerr
			}
			orgID, berr := cli.BoundOrgID(ctx)
			if berr != nil {
				return statusResult{}, cenclierrors.NewCencliError(berr)
			}
			r.OrganizationID = orgID
		}
	}
	return r, nil
}

func (c *statusCommand) RenderShort() cenclierrors.CencliError {
	r := c.result
	if !r.Authenticated {
		formatter.Printf(formatter.Stdout, "No credential is configured.\nRun `censys auth login` to log in with your browser, or `censys auth login --with-token` to add a personal access token.\n")
		return nil
	}

	switch r.Source {
	case credential.SourceEnv.String():
		formatter.Printf(formatter.Stdout, "Using a %s from environment variables.\n", kindLabel(credential.Kind(r.Kind)))
	case credential.SourceFlag.String():
		formatter.Printf(formatter.Stdout, "Using the profile [%s] from --profile: a %s.\n", r.Profile, kindLabel(credential.Kind(r.Kind)))
	case credential.SourceProfileEnv.String():
		formatter.Printf(formatter.Stdout, "Using the profile [%s] from %s: a %s.\n", r.Profile, credential.EnvProfile, kindLabel(credential.Kind(r.Kind)))
	default:
		formatter.Printf(formatter.Stdout, "Using the active profile [%s]: a %s.\n", r.Profile, kindLabel(credential.Kind(r.Kind)))
	}
	if r.Account != "" {
		formatter.Printf(formatter.Stdout, "Account: %s\n", r.Account)
	}
	if r.ClientID != "" {
		formatter.Printf(formatter.Stdout, "Client ID: %s\n", r.ClientID)
	}
	switch r.Scope {
	case scopeOrganization:
		formatter.Printf(formatter.Stdout, "Organization: %s (fixed for this credential)\n", orgLabel(r.OrganizationID, r.OrganizationName))
	case scopeFreeAccount:
		formatter.Printf(formatter.Stdout, "Organization: none, this login is bound to your free account\n")
	case scopePerCommand:
		if r.OrganizationID != "" {
			formatter.Printf(formatter.Stdout, "Default organization: %s (--org-id or --no-org changes it for one command)\n", orgLabel(r.OrganizationID, r.OrganizationName))
		} else {
			formatter.Printf(formatter.Stdout, "Default organization: none, so commands use your free account unless you pass --org-id\n")
		}
	}
	if r.ExpiresAt != nil {
		formatter.Printf(formatter.Stdout, "Access token expires: %s\n", r.ExpiresAt.Local().Format(time.RFC1123))
	}
	return nil
}

// kindLabel returns a credential kind's name in sentences.
func kindLabel(kind credential.Kind) string {
	switch kind {
	case credential.KindPersonalAccessToken:
		return "personal access token"
	case credential.KindBrowser:
		return "browser login"
	case credential.KindServiceAccount:
		return "Service Account"
	default:
		return string(kind)
	}
}
