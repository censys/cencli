package favicon

import (
	"fmt"
	"strconv"
	"strings"
)

// HashType selects which favicon hash a query matches on.
type HashType string

const (
	// HashSHA256 matches on http.favicons.hash_sha256.
	HashSHA256 HashType = "sha256"
	// HashMD5 matches on http.favicons.hash_md5.
	HashMD5 HashType = "md5"
	// HashShodan matches on http.favicons.hash_shodan.
	HashShodan HashType = "shodan"
)

// HashTypes lists the supported hash types, in order of preference.
func HashTypes() []HashType {
	return []HashType{HashSHA256, HashMD5, HashShodan}
}

// ParseHashType parses a user-supplied hash type (case-insensitive).
func ParseHashType(s string) (HashType, error) {
	t := HashType(strings.ToLower(strings.TrimSpace(s)))
	for _, valid := range HashTypes() {
		if t == valid {
			return t, nil
		}
	}
	names := make([]string, 0, len(HashTypes()))
	for _, valid := range HashTypes() {
		names = append(names, string(valid))
	}
	return "", fmt.Errorf("unsupported hash type %q (supported: %s)", s, strings.Join(names, ", "))
}

// Field returns the http.favicons sub-field name for the hash type.
func (t HashType) Field() string {
	return "hash_" + string(t)
}

// queryValue returns the CenQL literal for the selected hash: hex digests are
// quoted strings, the Shodan hash is a signed integer.
func (h Hashes) queryValue(t HashType) string {
	switch t {
	case HashMD5:
		return strconv.Quote(h.MD5)
	case HashShodan:
		return strconv.FormatInt(int64(h.Shodan), 10)
	default:
		return strconv.Quote(h.SHA256)
	}
}

// faviconFieldPrefixes are the Platform paths that hold HTTP favicon data:
// host services and web property endpoints.
var faviconFieldPrefixes = []string{
	"host.services.endpoints.http.favicons.",
	"web.endpoints.http.favicons.",
}

// BuildQuery returns a CenQL query matching hosts and web properties that serve
// a favicon with the given hash, e.g.:
//
//	host.services.endpoints.http.favicons.hash_sha256 = "<sha256>" or web.endpoints.http.favicons.hash_sha256 = "<sha256>"
func BuildQuery(h Hashes, t HashType) string {
	value := h.queryValue(t)
	clauses := make([]string, 0, len(faviconFieldPrefixes))
	for _, prefix := range faviconFieldPrefixes {
		clauses = append(clauses, fmt.Sprintf("%s%s = %s", prefix, t.Field(), value))
	}
	return strings.Join(clauses, " or ")
}
