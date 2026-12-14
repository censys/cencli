package favicon

import (
	"fmt"
	"strings"

	"github.com/censys/cencli/internal/pkg/formatter/short"
)

// renderResultsShort renders one section per favicon: a header with the source
// and hit count, its hashes and query, then its hits in the short format used
// by `search`. Favicons without hits still get a header.
func renderResultsShort(results []faviconSearchResult) string {
	var out strings.Builder
	for i, r := range results {
		if i > 0 {
			out.WriteString("\n\n")
		}
		b := short.NewBlock()
		b.SeparatorWithLabel(fmt.Sprintf("%s (%s)", r.favicon.Source, hitCountLabel(len(r.result.Hits), r.result.TotalHits)))
		writeHashFields(b, r.favicon)
		out.WriteString(strings.TrimRight(b.String(), "\n"))
		if hits := short.SearchHits(r.result.Hits); hits != "" {
			out.WriteString("\n\n")
			out.WriteString(hits)
		}
	}
	return out.String()
}

// renderPrintOnlyShort renders the hashes and query of each favicon.
func renderPrintOnlyShort(favicons []hashedFavicon) string {
	var out strings.Builder
	for i, fav := range favicons {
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

func writeHashFields(b *short.Block, fav hashedFavicon) {
	b.Field("SHA-256", fav.SHA256)
	b.Field("MD5", fav.MD5)
	b.Field("Shodan", fmt.Sprintf("%d", fav.Shodan))
	b.Field("Query", fav.Query)
}

// hitCountLabel describes how many hits were fetched, and the total when more
// pages are available: "1 hit", "12 hits", "100 of 2345 hits".
func hitCountLabel(fetched int, total int64) string {
	if int64(fetched) < total {
		return fmt.Sprintf("%d of %d hits", fetched, total)
	}
	if fetched == 1 {
		return "1 hit"
	}
	return fmt.Sprintf("%d hits", fetched)
}
