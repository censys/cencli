package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/app/aggregate"
	"github.com/censys/cencli/internal/app/censeye"
	"github.com/censys/cencli/internal/app/collections"
	"github.com/censys/cencli/internal/app/credits"
	"github.com/censys/cencli/internal/app/enrich"
	"github.com/censys/cencli/internal/app/history"
	"github.com/censys/cencli/internal/app/organizations"
	"github.com/censys/cencli/internal/app/scan"
	"github.com/censys/cencli/internal/app/search"
	"github.com/censys/cencli/internal/app/streaming"
	"github.com/censys/cencli/internal/app/tags"
	"github.com/censys/cencli/internal/app/view"
	"github.com/censys/cencli/internal/config"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	authdom "github.com/censys/cencli/internal/pkg/domain/auth"
	"github.com/censys/cencli/internal/pkg/domain/identifiers"
	"github.com/censys/cencli/internal/pkg/domain/responsemeta"
	"github.com/censys/cencli/internal/pkg/flags"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/styles"
	"github.com/censys/cencli/internal/store"
)

// Context is the set of dependencies that are injected into each command.
type Context struct {
	config              *config.Config
	store               store.Store
	censysClient        client.Client
	clientFactory       ClientFactory
	clientOnce          sync.Once
	clientErr           error
	cmdCtx              context.Context
	profileFlag         string
	getenv              func(string) string
	logger              *slog.Logger
	colorDisabledStdout bool
	colorDisabledStderr bool
	// services
	viewSvc        view.Service
	enrichSvc      enrich.Service
	searchSvc      search.Service
	aggregateSvc   aggregate.Service
	historySvc     history.Service
	censeyeSvc     censeye.Service
	creditsSvc     credits.Service
	orgSvc         organizations.Service
	tagsSvc        tags.Service
	scanSvc        scan.Service
	collectionsSvc collections.Service
}

// ContextOpts are functional options for configuring Context
type ContextOpts func(*Context)

// ProfileFlagName is the global flag that selects a saved profile.
const ProfileFlagName = "profile"

// clientBuildTimeout bounds the store reads that choose the credential.
const clientBuildTimeout = 5 * time.Second

// ClientFactory builds the API client for the chosen credential. The Context
// calls it on first use, after cobra has parsed the flags, so commands that
// never call the API never build it.
type ClientFactory func(sel credential.Selection) (client.Client, error)

// WithGetenv replaces os.Getenv for reading credential environment variables.
// It is for tests.
func WithGetenv(getenv func(string) string) ContextOpts {
	return func(c *Context) { c.getenv = getenv }
}

// WithClientFactory sets how the Context builds the API client.
func WithClientFactory(f ClientFactory) ContextOpts {
	return func(c *Context) { c.clientFactory = f }
}

func NewCommandContext(
	cfg *config.Config,
	st store.Store,
	opts ...ContextOpts,
) *Context {
	c := &Context{config: cfg, store: st, logger: slog.Default(), getenv: os.Getenv}
	for _, opt := range opts {
		opt(c)
	}
	c.updateColorSettings()
	return c
}

// updateColorSettings evaluates and updates the color settings based on current config.
// This should be called after config is loaded or re-unmarshaled.
func (c *Context) updateColorSettings() {
	if c.config.NoColor || styles.ColorDisabled() {
		// globally disable lipgloss styles
		styles.DisableStyles()
	}
	if styles.ColorForced() {
		styles.EnableStyles()
	} else {
		if c.config.NoColor || styles.ColorDisabled() || !formatter.StdoutIsTTY() {
			c.colorDisabledStdout = true
		} else {
			c.colorDisabledStdout = false
		}
		if c.config.NoColor || styles.ColorDisabled() || !formatter.StderrIsTTY() {
			c.colorDisabledStderr = true
		} else {
			c.colorDisabledStderr = false
		}
	}
}

func (c *Context) Config() *config.Config { return c.config }
func (c *Context) Store() store.Store     { return c.store }

// SetLogger sets the logger used by commands created with this context.
func (c *Context) SetLogger(l *slog.Logger) { c.logger = l }

// SetClient sets the Context's client so that it can be used to initialize services.
func (c *Context) SetCensysClient(cli client.Client) { c.censysClient = cli }

// SelectCredential chooses the credential for this command from --profile, the
// credential environment variables, CENSYS_PROFILE and the active profile.
func (c *Context) SelectCredential(ctx context.Context) (credential.Selection, error) {
	return credential.Select(ctx, c.store, c.profileFlag, c.getenv)
}

// ProfileFlag returns the value of --profile for this command.
func (c *Context) ProfileFlag() string { return c.profileFlag }

// Getenv reads an environment variable the same way credential selection does.
func (c *Context) Getenv(key string) string { return c.getenv(key) }

// APIClient returns the API client for the chosen credential, building it on
// first use.
func (c *Context) APIClient() (client.Client, cenclierrors.CencliError) {
	c.clientOnce.Do(func() {
		if c.censysClient != nil || c.clientFactory == nil {
			return
		}
		parent := c.cmdCtx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, clientBuildTimeout)
		defer cancel()
		sel, err := c.SelectCredential(ctx)
		if err != nil {
			c.clientErr = err
			return
		}
		c.censysClient, c.clientErr = c.clientFactory(sel)
	})
	switch {
	case c.censysClient != nil:
		return c.censysClient, nil
	case c.clientErr != nil && !errors.Is(c.clientErr, authdom.ErrAuthNotFound):
		return nil, cenclierrors.NewCencliError(c.clientErr)
	default:
		return nil, NotConfiguredError(c.clientErr)
	}
}

// NotConfiguredError explains why no credential was selected. err is the error
// from credential selection.
func NotConfiguredError(err error) cenclierrors.CencliError {
	if errors.Is(err, credential.ErrNoActiveProfile) {
		return client.NewNoActiveProfileError()
	}
	return client.NewCensysClientNotConfiguredError()
}

// credentialInfo returns the active credential as reported by the client. It
// returns KindNone when no credential is configured, and an error when the
// client could not be built for any other reason.
func (c *Context) credentialInfo() (credential.Info, cenclierrors.CencliError) {
	cli, err := c.APIClient()
	if err == nil {
		return cli.CredentialInfo(), nil
	}
	if c.clientErr != nil && !errors.Is(c.clientErr, authdom.ErrAuthNotFound) {
		return credential.Info{Kind: credential.KindNone}, err
	}
	return credential.Info{Kind: credential.KindNone}, nil
}

// ResolveOrgID determines the organization a command should target.
//
// --org-id, --no-org and a profile's default organization apply only to
// personal access tokens (see credential.Info.AllowsManualOrg). Every other
// credential is bound to its own organization or the free account, so the
// flags are rejected as a usage error.
func (c *Context) ResolveOrgID(sel flags.OrgSelection) (mo.Option[identifiers.OrganizationID], cenclierrors.CencliError) {
	zero := mo.None[identifiers.OrganizationID]()
	info, err := c.credentialInfo()
	if err != nil {
		return zero, err
	}

	// A personal access token: the flags win, then the profile's default.
	if info.AllowsManualOrg() {
		switch {
		case sel.OrgID.IsPresent():
			return sel.OrgID, nil
		case sel.NoOrg, info.OrgID == "":
			return zero, nil
		default:
			defaultOrg, err := parseOrgID(info.OrgID)
			if err != nil {
				return zero, err
			}
			return mo.Some(defaultOrg), nil
		}
	}

	// Any other credential is bound to its organization or the free account.
	if sel.IsSet() {
		return zero, cenclierrors.NewOrgIDNotApplicableError(CredentialBinding(info))
	}
	if info.OrgID == "" {
		return zero, nil
	}
	boundOrg, err := parseOrgID(info.OrgID)
	if err != nil {
		return zero, err
	}
	return mo.Some(boundOrg), nil
}

// ResolveOrgIDFlag reads an organization flag and resolves it with
// ResolveOrgID.
func (c *Context) ResolveOrgIDFlag(f flags.OrgIDFlag) (mo.Option[identifiers.OrganizationID], cenclierrors.CencliError) {
	sel, err := f.Value()
	if err != nil {
		return mo.None[identifiers.OrganizationID](), err
	}
	return c.ResolveOrgID(sel)
}

// ResolveRequiredOrgID is ResolveOrgID for commands that cannot run without an
// organization. It distinguishes the two reasons an organization may be missing,
// so the message names the real problem:
//
//   - the credential is locked to the free account and can never target an
//     organization, or
//   - the credential can target one, but none was given or stored.
func (c *Context) ResolveRequiredOrgID(
	cmd *cobra.Command,
	sel flags.OrgSelection,
) (identifiers.OrganizationID, cenclierrors.CencliError) {
	// Resolve first, so an inapplicable --org-id is always reported as such,
	// consistently with every other command that accepts the flag.
	orgID, err := c.ResolveOrgID(sel)
	if err != nil {
		return identifiers.OrganizationID{}, err
	}
	if orgID.IsPresent() {
		return orgID.MustGet(), nil
	}

	// Nothing to target. Say which of the reasons applies.
	info, err := c.credentialInfo()
	if err != nil {
		return identifiers.OrganizationID{}, err
	}
	if info.Kind == credential.KindNone {
		return identifiers.OrganizationID{}, NotConfiguredError(c.clientErr)
	}
	if info.Kind == credential.KindServiceAccount {
		// A service account from the environment has no stored organization.
		return c.serviceAccountOrgID(cmd.Context())
	}
	if info.IsBoundToFreeAccount() {
		return identifiers.OrganizationID{}, cenclierrors.NewOrganizationRequiredError(
			cmd.CommandPath(), CredentialBinding(info))
	}
	return identifiers.OrganizationID{}, cenclierrors.NewNoOrgIDError()
}

// serviceAccountOrgID asks the authorization server for a service account's
// organization.
func (c *Context) serviceAccountOrgID(ctx context.Context) (identifiers.OrganizationID, cenclierrors.CencliError) {
	cli, err := c.APIClient()
	if err != nil {
		return identifiers.OrganizationID{}, err
	}
	bound, berr := cli.BoundOrgID(ctx)
	if berr != nil {
		return identifiers.OrganizationID{}, cenclierrors.NewCencliError(berr)
	}
	return parseOrgID(bound)
}

// EnsureFreeAccountAccess errors when the active credential is locked to an
// organization, and so cannot read the user's free account. alternative is an
// optional sentence pointing at the organization equivalent of the command.
func (c *Context) EnsureFreeAccountAccess(cmd *cobra.Command, alternative string) cenclierrors.CencliError {
	info, err := c.credentialInfo()
	if err != nil {
		return err
	}
	if info.IsBoundToOrg() {
		return cenclierrors.NewFreeAccountRequiredError(
			cmd.CommandPath(), CredentialBinding(info), alternative)
	}
	return nil
}

// CredentialBinding is a sentence for error text that names the credential's
// profile, or the environment variables, and what it is bound to.
func CredentialBinding(info credential.Info) string {
	subject := fmt.Sprintf("The profile %q", info.Profile)
	if info.Source == credential.SourceEnv {
		subject = "The service account from " + credential.EnvClientID
	}
	target := "your free account"
	switch {
	case info.OrgName != "":
		target = fmt.Sprintf("the organization %q", info.OrgName)
	case info.OrgID != "":
		target = fmt.Sprintf("the organization %q", info.OrgID)
	case info.Kind == credential.KindServiceAccount:
		target = "its organization"
	}
	return subject + " is bound to " + target + "."
}

func parseOrgID(value string) (identifiers.OrganizationID, cenclierrors.CencliError) {
	parsedUUID, err := uuid.Parse(value)
	if err != nil {
		return identifiers.OrganizationID{}, cenclierrors.NewCencliError(err)
	}
	return identifiers.NewOrganizationID(parsedUUID), nil
}

// Logger returns a logger pre-populated with the command name field.
func (c *Context) Logger(cmdName string) *slog.Logger {
	return c.logger.With("cmd", cmdName)
}

// =====================
// Context Abilities
// =====================

// WithProgress executes fn with progress reporting enabled.
// Progress events from the application layer are displayed via spinner (if enabled)
// and logged at debug level with the provided logger.
//
// Parameters:
//   - ctx: The context to enhance with progress reporting
//   - logger: Logger that will receive progress events (inherits command context fields)
//   - initialMessage: Message to display when progress starts (e.g. "Fetching data...")
//   - fn: Function to execute with progress-enabled context
//
// The function ensures the progress display is properly stopped even if fn panics or returns early.
func (c *Context) WithProgress(
	ctx context.Context,
	logger *slog.Logger,
	initialMessage string,
	fn func(context.Context) cenclierrors.CencliError,
) cenclierrors.CencliError {
	ctxWithProgress, stop := c.startProgress(ctx, logger, initialMessage)
	var err cenclierrors.CencliError
	defer func() {
		stop(err)
	}()

	err = fn(ctxWithProgress)
	return err
}

func (c *Context) PrintData(cmd Command, data any) cenclierrors.CencliError {
	// Streaming formats are handled by WithStreamingOutput - nothing to do here
	if c.config.Streaming {
		return nil
	}

	switch c.config.OutputFormat {
	case formatter.OutputFormatShort:
		if c.colorDisabledStdout {
			enable := styles.TemporarilyDisableStyles()
			defer enable()
		}
		return cmd.RenderShort()
	case formatter.OutputFormatTemplate:
		if c.colorDisabledStdout {
			enable := styles.TemporarilyDisableStyles()
			defer enable()
		}
		return cmd.RenderTemplate()
	default:
		return formatter.PrintByFormat(data, c.config.OutputFormat, !c.colorDisabledStdout)
	}
}

// PrintValueByFormat renders a single structured value according to the
// configured output format. For formats that rely on per-asset rendering
// (short, template) or that require streaming (ndjson), it falls back to the
// provided plain-text representation. Unlike PrintData, it does not short-circuit
// on the streaming flag, so it is safe on paths that never set up a streaming
// emitter (e.g. the search --count path).
func (c *Context) PrintValueByFormat(data any, plain string) cenclierrors.CencliError {
	switch c.config.OutputFormat {
	case formatter.OutputFormatShort, formatter.OutputFormatTemplate, formatter.OutputFormatNDJSON:
		formatter.Println(formatter.Stdout, plain)
		return nil
	default:
		return formatter.PrintByFormat(data, c.config.OutputFormat, !c.colorDisabledStdout)
	}
}

// PrintYAML renders data as YAML.
func (c *Context) PrintYAML(data any) cenclierrors.CencliError {
	return cenclierrors.NewCencliError(formatter.PrintYAML(data, !c.colorDisabledStdout))
}

// PrintDataWithTemplate renders data through a template and writes the result to stdout.
func (c *Context) PrintDataWithTemplate(entity config.TemplateEntity, data any) cenclierrors.CencliError {
	templateConfig, err := c.config.GetTemplate(entity)
	if err != nil {
		return err
	}
	return formatter.PrintDataWithTemplate(templateConfig.Path, !c.colorDisabledStdout, data)
}

// PrintAppResponseMeta renders application-level response metadata to stderr.
// If the quiet flag is set, this is a no-op.
// If the debug flag is set, this will also print the headers.
func (c *Context) PrintAppResponseMeta(meta *responsemeta.ResponseMeta) {
	if !c.config.Quiet && meta != nil {
		formatter.PrintAppResponseMeta(styles.GlobalStyles, meta, c.config.Debug, !c.colorDisabledStderr)
	}
}

// WithStreamingOutput sets up streaming output infrastructure when streaming mode is enabled.
// For non-streaming mode, this is a no-op.
//
// Returns a context with a streaming emitter attached (if streaming) and a stop function
// that must be called to properly clean up resources. The stop function should be deferred
// immediately after calling WithStreamingOutput.
//
// Example usage:
//
//	ctx, stopStreaming := c.WithStreamingOutput(cmd.Context(), logger)
//	defer stopStreaming(nil)
func (c *Context) WithStreamingOutput(
	ctx context.Context,
	logger *slog.Logger,
) (context.Context, func(error)) {
	// No-op for non-streaming formats
	if !c.config.Streaming {
		return ctx, func(error) {}
	}

	emitter, items := streaming.NewChannelEmitter(1)
	ctx = streaming.WithEmitter(ctx, emitter)

	// Start goroutine to consume and write items immediately
	done := make(chan struct{})
	go func() {
		defer close(done)
		for item := range items {
			if item.Done {
				break
			}
			if item.Err != nil {
				logger.Debug("streaming item error", "error", item.Err)
				continue
			}
			if err := formatter.WriteNDJSONItem(formatter.Stdout, item.Data, !c.colorDisabledStdout); err != nil {
				logger.Debug("failed to write streaming item", "error", err)
			}
		}
	}()

	var once sync.Once
	stop := func(finalErr error) {
		once.Do(func() {
			emitter.Close(finalErr)
			<-done
		})
	}

	return ctx, stop
}

// =====================
// Service-specific
// =====================

// ViewService attempts to provide a ViewService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) ViewService() (view.Service, cenclierrors.CencliError) {
	if c.viewSvc != nil {
		return c.viewSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.viewSvc = view.New(cli)
	return c.viewSvc, nil
}

// WithViewService injects an instantiated ViewService to the Context.
// This should only be used in tests, as in the application,
// the ViewService will be instantiated on demand.
func WithViewService(svc view.Service) ContextOpts {
	return func(c *Context) { c.viewSvc = svc }
}

// EnrichService attempts to provide an EnrichService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) EnrichService() (enrich.Service, cenclierrors.CencliError) {
	if c.enrichSvc != nil {
		return c.enrichSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.enrichSvc = enrich.New(cli)
	return c.enrichSvc, nil
}

// WithEnrichService injects an instantiated EnrichService to the Context.
// This should only be used in tests, as in the application,
// the EnrichService will be instantiated on demand.
func WithEnrichService(svc enrich.Service) ContextOpts {
	return func(c *Context) { c.enrichSvc = svc }
}

// TagsService attempts to provide a TagsService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) TagsService() (tags.Service, cenclierrors.CencliError) {
	if c.tagsSvc != nil {
		return c.tagsSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.tagsSvc = tags.New(cli)
	return c.tagsSvc, nil
}

// WithTagsService injects an instantiated TagsService to the Context.
// This should only be used in tests, as in the application,
// the TagsService will be instantiated on demand.
func WithTagsService(svc tags.Service) ContextOpts {
	return func(c *Context) { c.tagsSvc = svc }
}

// ScanService attempts to provide a ScanService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) ScanService() (scan.Service, cenclierrors.CencliError) {
	if c.scanSvc != nil {
		return c.scanSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.scanSvc = scan.New(cli)
	return c.scanSvc, nil
}

// WithScanService injects an instantiated ScanService to the Context.
// This should only be used in tests, as in the application,
// the ScanService will be instantiated on demand.
func WithScanService(svc scan.Service) ContextOpts {
	return func(c *Context) { c.scanSvc = svc }
}

// CollectionsService attempts to provide a CollectionsService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) CollectionsService() (collections.Service, cenclierrors.CencliError) {
	if c.collectionsSvc != nil {
		return c.collectionsSvc, nil
	}
	if c.censysClient == nil {
		return nil, client.NewCensysClientNotConfiguredError()
	}
	// Memoize the service instance since it's stateless and thread-safe for reuse
	c.collectionsSvc = collections.New(c.censysClient)
	return c.collectionsSvc, nil
}

// WithCollectionsService injects an instantiated CollectionsService to the Context.
// This should only be used in tests, as in the application,
// the CollectionsService will be instantiated on demand.
func WithCollectionsService(svc collections.Service) ContextOpts {
	return func(c *Context) { c.collectionsSvc = svc }
}

// SearchService attempts to provide a SearchService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) SearchService() (search.Service, cenclierrors.CencliError) {
	if c.searchSvc != nil {
		return c.searchSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.searchSvc = search.New(cli)
	return c.searchSvc, nil
}

// WithSearchService injects an instantiated SearchService to the Context.
// This should only be used in tests, as in the application,
// the SearchService will be instantiated on demand.
func WithSearchService(svc search.Service) ContextOpts {
	return func(c *Context) { c.searchSvc = svc }
}

// CenseyeService attempts to provide a CenseyeService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) CenseyeService() (censeye.Service, cenclierrors.CencliError) {
	if c.censeyeSvc != nil {
		return c.censeyeSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.censeyeSvc = censeye.New(cli)
	return c.censeyeSvc, nil
}

// WithCenseyeService injects an instantiated CenseyeService to the Context.
// This should only be used in tests; in the app the service is instantiated on demand.
func WithCenseyeService(svc censeye.Service) ContextOpts {
	return func(c *Context) { c.censeyeSvc = svc }
}

// HistoryService attempts to provide a HistoryService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) HistoryService() (history.Service, cenclierrors.CencliError) {
	if c.historySvc != nil {
		return c.historySvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.historySvc = history.New(cli)
	return c.historySvc, nil
}

// WithHistoryService injects an instantiated HistoryService to the Context.
// This should only be used in tests; in the app the service is instantiated on demand.
func WithHistoryService(svc history.Service) ContextOpts {
	return func(c *Context) { c.historySvc = svc }
}

// AggregateService attempts to provide a AggregateService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) AggregateService() (aggregate.Service, cenclierrors.CencliError) {
	if c.aggregateSvc != nil {
		return c.aggregateSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.aggregateSvc = aggregate.New(cli)
	return c.aggregateSvc, nil
}

// WithAggregateService injects an instantiated AggregateService to the Context.
// This should only be used in tests, as in the application,
// the AggregateService will be instantiated on demand.
func WithAggregateService(svc aggregate.Service) ContextOpts {
	return func(c *Context) { c.aggregateSvc = svc }
}

// CreditsService attempts to provide a CreditsService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) CreditsService() (credits.Service, cenclierrors.CencliError) {
	if c.creditsSvc != nil {
		return c.creditsSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.creditsSvc = credits.New(cli)
	return c.creditsSvc, nil
}

// WithCreditsService injects an instantiated CreditsService to the Context.
// This should only be used in tests, as in the application,
// the CreditsService will be instantiated on demand.
func WithCreditsService(svc credits.Service) ContextOpts {
	return func(c *Context) { c.creditsSvc = svc }
}

// OrganizationsService attempts to provide an OrganizationsService to the caller.
// If it is not already set and is unable to be instantiated, it will return an error.
func (c *Context) OrganizationsService() (organizations.Service, cenclierrors.CencliError) {
	if c.orgSvc != nil {
		return c.orgSvc, nil
	}
	cli, err := c.APIClient()
	if err != nil {
		return nil, err
	}
	c.orgSvc = organizations.New(cli)
	return c.orgSvc, nil
}

// WithOrganizationsService injects an instantiated OrganizationsService to the Context.
// This should only be used in tests, as in the application,
// the OrganizationsService will be instantiated on demand.
func WithOrganizationsService(svc organizations.Service) ContextOpts {
	return func(c *Context) { c.orgSvc = svc }
}
