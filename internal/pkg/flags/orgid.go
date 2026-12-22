package flags

import (
	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/pflag"

	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/domain/identifiers"
)

const (
	orgIDFlagName  = "org-id"
	orgIDFlagShort = "o"
	orgIDFlagDesc  = "organization ID to target (personal access tokens only)"
	noOrgFlagName  = "no-org"
	noOrgFlagDesc  = "use your free account instead of an organization (personal access tokens only)"
)

// OrgSelection is the organization the user chose on the command line.
type OrgSelection struct {
	// OrgID is set when --org-id names an organization.
	OrgID mo.Option[identifiers.OrganizationID]
	// NoOrg is set when --no-org asks for the free account.
	NoOrg bool
}

// IsSet reports whether the user chose anything on the command line.
func (s OrgSelection) IsSet() bool { return s.OrgID.IsPresent() || s.NoOrg }

// OrgIDFlag registers --org-id and --no-org on a command.
type OrgIDFlag interface {
	// Value returns what the user chose. It returns an InvalidUUIDFlagError for a
	// malformed --org-id, and a ConflictingFlagsError when both flags are set.
	Value() (OrgSelection, cenclierrors.CencliError)
}

// NewOrgIDFlag registers --org-id on a flag set. Commands that can use the
// free account pass allowFreeAccount, which also registers --no-org.
func NewOrgIDFlag(flags *pflag.FlagSet, allowFreeAccount bool) OrgIDFlag {
	f := &orgIDFlag{orgID: NewUUIDFlag(flags, false, orgIDFlagName, orgIDFlagShort, mo.None[uuid.UUID](), orgIDFlagDesc)}
	if allowFreeAccount {
		f.noOrg = NewBoolFlag(flags, noOrgFlagName, "", false, noOrgFlagDesc)
	}
	return f
}

type orgIDFlag struct {
	orgID *uuidFlag
	noOrg *boolFlag // nil when the command needs an organization
}

var _ OrgIDFlag = (*orgIDFlag)(nil)

func (f *orgIDFlag) Value() (OrgSelection, cenclierrors.CencliError) {
	noOrg := false
	if f.noOrg != nil {
		noOrg, _ = f.noOrg.Value()
	}
	// Check the conflict before parsing, so an empty or malformed --org-id
	// next to --no-org is still reported as a conflict.
	if noOrg && f.orgID.wasProvided() {
		return OrgSelection{}, NewConflictingFlagsError(orgIDFlagName, noOrgFlagName)
	}
	uid, err := f.orgID.Value()
	if err != nil {
		return OrgSelection{}, err
	}
	sel := OrgSelection{NoOrg: noOrg}
	if uid.IsPresent() {
		sel.OrgID = mo.Some(identifiers.NewOrganizationID(uid.MustGet()))
	}
	return sel, nil
}
