package favicon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/app/search"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/config"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	clienthttp "github.com/censys/cencli/internal/pkg/clients/http"
	"github.com/censys/cencli/internal/pkg/domain/identifiers"
	"github.com/censys/cencli/internal/pkg/favicon"
	"github.com/censys/cencli/internal/pkg/flags"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/formatter/short"
	"github.com/censys/cencli/internal/pkg/styles"
	"github.com/censys/cencli/internal/version"
)

const (
	searchCmdName = "favicon search"

	defaultPageSize = 100
	minPageSize     = 1
	defaultMaxPages = 1

	printOnlyFlagName = "print-only"
	hashFlagName      = "hash"
)

// SearchCommand implements `favicon search`: it hashes favicon files or URLs and
// runs one Censys Platform search per favicon through the search service.
type SearchCommand struct {
	*command.BaseCommand
	// services the command uses
	searchSvc  search.Service
	httpClient *http.Client
	// flags the command uses
	flags searchFlags
	// state - populated by PreRun
	hashType     favicon.HashType
	printOnly    bool
	fields       []string
	collectionID mo.Option[identifiers.CollectionID]
	orgID        mo.Option[identifiers.OrganizationID]
	pageSize     mo.Option[uint64]
	maxPages     mo.Option[uint64]
	// state - populated by Run
	favicons []hashedFavicon
	results  []faviconSearchResult
}

type searchFlags struct {
	orgID        flags.OrgIDFlag
	collectionID flags.UUIDFlag
	fields       flags.StringSliceFlag
	pageSize     flags.IntegerFlag
	maxPages     flags.IntegerFlag
	hash         flags.StringFlag
	printOnly    flags.BoolFlag
}

// hashedFavicon is one favicon input together with its hashes and the query
// built from them. It is also the --print-only output record.
type hashedFavicon struct {
	Source string `json:"source"`
	MD5    string `json:"md5"`
	SHA256 string `json:"sha256"`
	Shodan int32  `json:"shodan"`
	Query  string `json:"query"`
}

// faviconSearchResult is the search result for one favicon.
type faviconSearchResult struct {
	favicon hashedFavicon
	result  search.Result
}

var _ command.Command = (*SearchCommand)(nil)

// SearchCommandOpt configures a SearchCommand.
type SearchCommandOpt func(*SearchCommand)

// WithHTTPClient sets the client used to download favicons given as URLs.
// Intended for tests; by default a client built from the CLI's HTTP settings is used.
func WithHTTPClient(client *http.Client) SearchCommandOpt {
	return func(c *SearchCommand) { c.httpClient = client }
}

// NewSearchCommand creates the `favicon search` subcommand.
func NewSearchCommand(cmdContext *command.Context, opts ...SearchCommandOpt) *SearchCommand {
	c := &SearchCommand{BaseCommand: command.NewBaseCommand(cmdContext)}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *SearchCommand) Use() string {
	return "search <file|glob|url>..."
}

func (c *SearchCommand) Short() string {
	return "Find hosts and web properties serving the given favicons"
}

func (c *SearchCommand) Long() string {
	return `Hash one or more favicon images and search the Censys Platform for hosts and
web properties that serve the same favicon.

Inputs may be file paths, globs, or http(s) URLs. Globs are expanded by your
shell (assets/*) or, when quoted ('assets/*.ico'), by censys itself. Inputs
that cannot be read or are not images (ICO, PNG, GIF, JPEG, BMP, WebP, SVG)
are skipped with a warning.

For each favicon the MD5, SHA-256 and Shodan-compatible MurmurHash3 hashes are
computed, and one search is run per favicon against these fields:

host.services.endpoints.http.favicons.hash_<hash>
web.endpoints.http.favicons.hash_<hash>

Use --hash to choose the hash to match (sha256, md5 or shodan; default
sha256), and --print-only to print the hashes and queries without calling
the API.`
}

func (c *SearchCommand) Args() command.PositionalArgs {
	return command.MinimumNArgs(1)
}

func (c *SearchCommand) DefaultOutputType() command.OutputType {
	return command.OutputTypeData
}

func (c *SearchCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeData, command.OutputTypeTemplate, command.OutputTypeShort}
}

func (c *SearchCommand) Examples() []string {
	return []string{
		`favicon.ico`,
		`assets/*`,
		`'assets/*.png' --output-format short`,
		`https://example.com/favicon.ico`,
		`--hash shodan favicon.ico`,
		`--print-only assets/*.ico`,
	}
}

func (c *SearchCommand) Init() error {
	c.flags.orgID = flags.NewOrgIDFlag(c.Flags(), "")
	c.flags.collectionID = flags.NewUUIDFlag(
		c.Flags(),
		false,
		"collection-id",
		"c",
		mo.None[uuid.UUID](),
		"collection to search within (optional)",
	)
	c.flags.fields = flags.NewStringSliceFlag(
		c.Flags(),
		false,
		"fields",
		"f",
		[]string{},
		"fields to return in response (optional)",
	)
	defaultPS := int64(defaultPageSize)
	if v := c.Config().Search.PageSize; v > 0 {
		defaultPS = v
	}
	defaultMP := int64(defaultMaxPages)
	if v := c.Config().Search.MaxPages; v != 0 {
		defaultMP = v
	}
	c.flags.pageSize = flags.NewIntegerFlag(
		c.Flags(),
		false,
		"page-size",
		"n",
		mo.Some[int64](defaultPS),
		"number of results to return per page, per favicon",
		mo.Some[int64](minPageSize),
		mo.None[int64](),
	)
	c.flags.maxPages = flags.NewIntegerFlag(
		c.Flags(),
		false,
		"max-pages",
		"p",
		mo.Some[int64](defaultMP),
		"maximum number of pages to fetch per favicon (-1 for all pages)",
		mo.None[int64](),
		mo.None[int64](),
	)
	c.flags.hash = flags.NewStringFlag(
		c.Flags(),
		false,
		hashFlagName,
		"",
		string(favicon.HashSHA256),
		"favicon hash to match on (sha256|md5|shodan)",
	)
	c.flags.printOnly = flags.NewBoolFlag(
		c.Flags(),
		printOnlyFlagName,
		"",
		false,
		"print the favicon hashes and search queries without calling the API",
	)
	return nil
}

func (c *SearchCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	hashValue, err := c.flags.hash.Value()
	if err != nil {
		return err
	}
	hashType, parseErr := favicon.ParseHashType(hashValue)
	if parseErr != nil {
		return newInvalidHashTypeError(parseErr)
	}
	c.hashType = hashType

	if c.printOnly, err = c.flags.printOnly.Value(); err != nil {
		return err
	}
	if c.printOnly {
		// Nothing below is needed without an API call, and print-only must work
		// without credentials.
		return nil
	}

	if err := c.parseOrgIDFlag(cmd.Context()); err != nil {
		return err
	}
	if err := c.parseCollectionIDFlag(); err != nil {
		return err
	}
	if err := c.parsePaginationFlags(); err != nil {
		return err
	}
	if c.fields, err = c.flags.fields.Value(); err != nil {
		return err
	}
	svc, err := c.SearchService()
	if err != nil {
		return err
	}
	c.searchSvc = svc
	return nil
}

func (c *SearchCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	logger := c.Logger(searchCmdName).With(
		"inputs", len(args),
		"hash", c.hashType,
		"print_only", c.printOnly,
	)

	inputs, skipped := favicon.ExpandInputs(args)
	for _, s := range skipped {
		c.warnSkipped(s)
	}

	c.favicons = c.hashInputs(cmd.Context(), logger, inputs)
	if len(c.favicons) == 0 {
		return newNoFaviconsError(len(inputs) + len(skipped))
	}

	if c.printOnly {
		return c.renderPrintOnly()
	}

	partialErr := c.searchAll(cmd.Context(), logger)
	if len(c.results) == 0 {
		// The first search failed: nothing to render.
		return partialErr
	}

	if renderErr := c.PrintData(c, c.prepareSearchData()); renderErr != nil {
		return renderErr
	}
	if partialErr != nil {
		formatter.PrintError(cenclierrors.ToPartialError(partialErr), cmd)
	}
	return nil
}

// hashInputs reads and hashes each input, warning about and skipping any that
// cannot be read or are not images.
func (c *SearchCommand) hashInputs(ctx context.Context, logger *slog.Logger, inputs []string) []hashedFavicon {
	out := make([]hashedFavicon, 0, len(inputs))
	for _, in := range inputs {
		data, err := c.load(ctx, in)
		if err == nil {
			_, err = favicon.DetectImageType(data)
		}
		if err != nil {
			logger.Debug("skipping input", "input", in, "error", err)
			c.warnSkipped(favicon.Skipped{Input: in, Reason: err.Error()})
			continue
		}
		h := favicon.Compute(data)
		out = append(out, hashedFavicon{
			Source: in,
			MD5:    h.MD5,
			SHA256: h.SHA256,
			Shodan: h.Shodan,
			Query:  favicon.BuildQuery(h, c.hashType),
		})
	}
	return out
}

func (c *SearchCommand) load(ctx context.Context, input string) ([]byte, error) {
	if !favicon.IsURL(input) {
		return favicon.ReadFile(input)
	}
	if c.httpClient == nil {
		userAgent := fmt.Sprintf("cencli/%s", version.Version)
		c.httpClient = &clienthttp.New(c.Config().Timeouts.HTTP, userAgent, nil).Client
	}
	return favicon.Fetch(ctx, c.httpClient, input)
}

// searchAll runs one search per favicon, in input order. Favicons with the same
// query (identical images) share a single API call. An error on the first
// search is returned with no results; a later error stops the run and is
// returned alongside the results collected so far.
func (c *SearchCommand) searchAll(ctx context.Context, logger *slog.Logger) cenclierrors.CencliError {
	cache := make(map[string]search.Result)
	for i, fav := range c.favicons {
		res, ok := cache[fav.Query]
		if !ok {
			msg := fmt.Sprintf("Searching favicon %d/%d (%s)...", i+1, len(c.favicons), fav.Source)
			err := c.WithProgress(ctx, logger, msg, func(pctx context.Context) cenclierrors.CencliError {
				var fetchErr cenclierrors.CencliError
				res, fetchErr = c.searchSvc.Search(pctx, search.Params{
					OrgID:        c.orgID,
					CollectionID: c.collectionID,
					Query:        fav.Query,
					Fields:       c.fields,
					PageSize:     c.pageSize,
					MaxPages:     c.maxPages,
				})
				return fetchErr
			})
			if err != nil {
				logger.Debug("search failed", "source", fav.Source, "error", err)
				return err
			}
			cache[fav.Query] = res
			c.PrintAppResponseMeta(res.Meta)
		}
		c.results = append(c.results, faviconSearchResult{favicon: fav, result: res})
		c.printSummary(fav, res)
		if res.PartialError != nil {
			// Already wrapped as partial by the search service; Run wraps it
			// again for the whole command, so return the underlying error.
			var inner cenclierrors.CencliError
			if errors.As(errors.Unwrap(res.PartialError), &inner) {
				return inner
			}
			return res.PartialError
		}
	}
	return nil
}

// prepareSearchData flattens all hits into the same shape `search` prints
// ({"<asset type>": hit}), adding the favicon file each hit was found by.
func (c *SearchCommand) prepareSearchData() []any {
	data := make([]any, 0)
	for _, r := range c.results {
		for _, hit := range r.result.Hits {
			data = append(data, map[string]any{
				"source":                 r.favicon.Source,
				hit.AssetType().String(): hit,
			})
		}
	}
	return data
}

// RenderTemplate renders hits with the search result template. Print-only
// output has no hits, so it falls back to the short rendering.
func (c *SearchCommand) RenderTemplate() cenclierrors.CencliError {
	if c.printOnly {
		return c.RenderShort()
	}
	return c.PrintDataWithTemplate(config.TemplateEntitySearchResult, c.prepareSearchData())
}

func (c *SearchCommand) RenderShort() cenclierrors.CencliError {
	if c.printOnly {
		formatter.Println(formatter.Stdout, c.renderPrintOnlyShort())
		return nil
	}
	var b strings.Builder
	for i, r := range c.results {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(c.shortHeader(r.favicon, r.result))
		if hits := short.SearchHits(r.result.Hits); hits != "" {
			b.WriteString("\n\n")
			b.WriteString(hits)
		}
	}
	formatter.Println(formatter.Stdout, b.String())
	return nil
}

func (c *SearchCommand) shortHeader(fav hashedFavicon, res search.Result) string {
	b := short.NewBlock()
	b.SeparatorWithLabel(fmt.Sprintf("%s (%s)", fav.Source, hitCountLabel(len(res.Hits), res.TotalHits)))
	writeHashFields(b, fav)
	return strings.TrimRight(b.String(), "\n")
}

func writeHashFields(b *short.Block, fav hashedFavicon) {
	b.Field("SHA-256", fav.SHA256)
	b.Field("MD5", fav.MD5)
	b.Field("Shodan", fmt.Sprintf("%d", fav.Shodan))
	b.Field("Query", fav.Query)
}

// renderPrintOnly prints the hashes and queries through PrintData, so data
// formats get a list of records and short/template formats get readable blocks
// (via RenderShort/RenderTemplate), with the usual TTY color handling.
func (c *SearchCommand) renderPrintOnly() cenclierrors.CencliError {
	return c.PrintData(c, c.favicons)
}

func (c *SearchCommand) renderPrintOnlyShort() string {
	var out strings.Builder
	for i, fav := range c.favicons {
		if i > 0 {
			out.WriteString("\n")
		}
		b := short.NewBlock()
		b.SeparatorWithLabel(fav.Source)
		writeHashFields(b, fav)
		out.WriteString(b.String())
	}
	return strings.TrimRight(out.String(), "\n")
}

func (c *SearchCommand) printSummary(fav hashedFavicon, res search.Result) {
	if c.Config().Quiet {
		return
	}
	msg := fmt.Sprintf("%s: %s", fav.Source, hitCountLabel(len(res.Hits), res.TotalHits))
	formatter.Println(formatter.Stderr, styles.GlobalStyles.Info.Render(msg))
}

func hitCountLabel(fetched int, total int64) string {
	if int64(fetched) < total {
		return fmt.Sprintf("%d of %d hits", fetched, total)
	}
	if fetched == 1 {
		return "1 hit"
	}
	return fmt.Sprintf("%d hits", fetched)
}

func (c *SearchCommand) warnSkipped(s favicon.Skipped) {
	if c.Config().Quiet {
		return
	}
	msg := fmt.Sprintf("Warning: skipping %s: %s", s.Input, s.Reason)
	formatter.Println(formatter.Stderr, styles.GlobalStyles.Warning.Render(msg))
}

func (c *SearchCommand) parseOrgIDFlag(ctx context.Context) cenclierrors.CencliError {
	flagOrgID, err := c.flags.orgID.Value()
	if err != nil {
		return err
	}
	c.orgID, err = c.ResolveOrgID(ctx, flagOrgID)
	return err
}

func (c *SearchCommand) parseCollectionIDFlag() cenclierrors.CencliError {
	collectionID, err := c.flags.collectionID.Value()
	if err != nil {
		return err
	}
	if collectionID.IsPresent() {
		c.collectionID = mo.Some(identifiers.NewCollectionID(collectionID.MustGet()))
	}
	return nil
}

func (c *SearchCommand) parsePaginationFlags() cenclierrors.CencliError {
	pageSize, err := c.flags.pageSize.Value()
	if err != nil {
		return err
	}
	if pageSize.IsPresent() {
		c.pageSize = mo.Some(uint64(pageSize.MustGet()))
	}

	maxPages, err := c.flags.maxPages.Value()
	if err != nil {
		return err
	}
	if maxPages.IsPresent() {
		switch v := maxPages.MustGet(); {
		case v == -1:
			c.maxPages = mo.None[uint64]()
		case v <= 0:
			return flags.NewIntegerFlagInvalidValueError("max-pages", v, "must be -1 or >= 1")
		default:
			c.maxPages = mo.Some(uint64(v))
		}
	}
	return nil
}
