package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/pkg/styles"
)

type statusCommand struct {
	*command.BaseCommand
	result statusResult
}

// statusResult is the machine-readable view of the chosen credential, rendered
// directly for data output (json/yaml/tree) and summarized by RenderShort.
type statusResult struct {
	Configured       bool              `json:"configured"`
	Source           credential.Source `json:"source,omitempty"`
	Profile          string            `json:"profile,omitempty"`
	Kind             credential.Kind   `json:"kind,omitempty"`
	Account          string            `json:"account,omitempty"`
	ClientID         string            `json:"client_id,omitempty"`
	Scope            string            `json:"scope,omitempty"`
	OrganizationID   string            `json:"organization_id,omitempty"`
	OrganizationName string            `json:"organization_name,omitempty"`
	ExpiresAt        *time.Time        `json:"expires_at,omitempty"`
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
CENSYS_PROFILE, or the active profile. It exits with code 1 when there is no
credential to use.

It does not check that the credential is valid. It makes no network call, except
for a service account from the environment, where it asks the authorization
server for the organization.`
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
	ctx := cmd.Context()
	sel, err := c.SelectCredential(ctx)
	if errors.Is(err, credential.ErrNoCredential) {
		// Structured output still prints. The error makes the exit code nonzero.
		if perr := c.PrintData(c, c.result); perr != nil {
			return perr
		}
		return command.NotConfiguredError(err)
	}
	if err != nil {
		return cenclierrors.NewCencliError(err)
	}
	result, cerr := c.gatherStatus(ctx, sel)
	if cerr != nil {
		return cerr
	}
	c.result = result
	return c.PrintData(c, c.result)
}

func (c *statusCommand) gatherStatus(ctx context.Context, sel credential.Selection) (statusResult, cenclierrors.CencliError) {
	info := sel.Info
	r := statusResult{
		Configured:       true,
		Source:           info.Source,
		Profile:          info.Profile,
		Kind:             info.Kind,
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
	if !r.Configured {
		return nil
	}

	var out strings.Builder
	var source string
	switch r.Source {
	case credential.SourceEnv:
		source = "Using a credential from environment variables."
	case credential.SourceFlag:
		source = fmt.Sprintf("Using the profile %q from --profile.", r.Profile)
	case credential.SourceProfileEnv:
		source = fmt.Sprintf("Using the profile %q from %s.", r.Profile, credential.EnvProfile)
	default:
		source = fmt.Sprintf("Using the active profile %q.", r.Profile)
	}
	out.WriteString(styles.GlobalStyles.Signature.Render(source) + "\n")
	command.WriteDetailField(&out, "Kind", kindLabel(r.Kind))
	if r.Account != "" {
		command.WriteDetailField(&out, "Account", r.Account)
	}
	if r.ClientID != "" {
		command.WriteDetailField(&out, "Client ID", r.ClientID)
	}
	org := "free account"
	switch {
	case r.OrganizationName != "":
		org = r.OrganizationName + " (" + r.OrganizationID + ")"
	case r.OrganizationID != "":
		org = r.OrganizationID
	}
	command.WriteDetailField(&out, "Organization", org)
	fmt.Fprint(formatter.Stdout, out.String())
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
		return "service account"
	default:
		return string(kind)
	}
}
