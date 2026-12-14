# Favicon Command

The `favicon` command finds the hosts and web properties on the Censys Platform that serve a given favicon. It is useful for brand protection (finding sites that reuse your logo or favicon), for pivoting from a known phishing kit or C2 panel to related infrastructure, and for fingerprinting products by their default favicon.

Running `censys favicon` without a subcommand prints help.

## Usage

```bash
$ censys favicon search favicon.ico                         # a single file
$ censys favicon search assets/*                            # shell-expanded glob
$ censys favicon search 'assets/*.ico'                      # quoted glob, expanded by censys
$ censys favicon search https://example.com/favicon.ico     # download a favicon by URL
$ censys favicon search --hash shodan favicon.ico           # match on the Shodan hash
$ censys favicon search --print-only assets/*               # hashes and queries only, no API call
```

To see global flags and how they affect these commands, see the [global configuration docs](../GLOBAL_CONFIGURATION.md).

## Commands

### `favicon search`

Hash one or more favicon images and run one Platform search per favicon. Results are printed the same way [`search`](SEARCH.md) prints them, with each result labeled by the file or URL it was found by.

```bash
$ censys favicon search assets/*
$ censys favicon search assets/* --output-format short
```

#### Inputs

Each argument can be:

- **A file path.** Paths that exist are used as given, even if they contain glob characters (for example `icon[1].png`).
- **A glob.** Unquoted globs (`assets/*`) are expanded by your shell. Quoted globs (`'assets/*.png'`) are expanded by `censys` using Go's [`filepath.Glob`](https://pkg.go.dev/path/filepath#Match) syntax (`*`, `?`, `[...]`; `**` is not recursive). Matches are sorted, and duplicate paths are searched once.
- **An `http://` or `https://` URL.** The favicon is downloaded (using the global `--timeout-http`) and must return HTTP 200.

An input is skipped with a warning on stderr if it doesn't exist, matches nothing, is a directory, can't be read, is empty, is larger than 5 MiB, or is not an image. ICO, PNG, GIF, JPEG, BMP, WebP and SVG are recognized by their content, not their file extension. `--quiet` suppresses the warnings. If no input can be used, the command exits 1.

```console
$ censys favicon search --print-only 'assets/*' missing.ico
Warning: skipping missing.ico: no such file or directory
Warning: skipping assets/notes.txt: not an image (detected text/plain; charset=utf-8)
...
```

#### Hashes and query fields

Three hashes are computed over the raw bytes of every favicon. They match the hash fields the Platform indexes under `http.favicons` (the `HTTPFavicon` model in the Censys Platform API):

| `--hash` | Platform field | Computed as |
| -------- | -------------- | ----------- |
| `sha256` (default) | `hash_sha256` | Hex SHA-256 of the file |
| `md5` | `hash_md5` | Hex MD5 of the file |
| `shodan` | `hash_shodan` | Shodan-compatible MurmurHash3: base64-encode the file with a newline after every 76 characters (and at the end), then take the signed 32-bit MurmurHash3 (x86_32, seed 0). This equals Python's `mmh3.hash(codecs.encode(data, "base64"))`, so values from Shodan's `http.favicon.hash` can be compared directly. |

The query covers both hosts and web properties:

```text
host.services.endpoints.http.favicons.hash_sha256 = "<sha256>" or web.endpoints.http.favicons.hash_sha256 = "<sha256>"
```

All three hashes are exact matches on the same bytes, so they normally return the same assets. `--hash` is useful when a hash comes from somewhere else (e.g. a Shodan hash from a report) or when a field is unpopulated for some records.

#### Flags

**`--print-only`**: Compute and print each favicon's hashes and search query without calling the API. No credentials are needed, and the search-only flags (`--org-id`, `--collection-id`, `--fields`, `--page-size`, `--max-pages`) are ignored.

**Type:** `boolean`  
**Default:** `false`

```console
$ censys favicon search --print-only favicon.ico
[
  {
    "source": "favicon.ico",
    "md5": "0488faca4c19046b94d07c3ee83cf9d6",
    "sha256": "a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b",
    "shodan": 116323821,
    "query": "host.services.endpoints.http.favicons.hash_sha256 = \"a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b\" or web.endpoints.http.favicons.hash_sha256 = \"a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b\""
  }
]
```

The example favicon is the Spring Boot default, which Shodan users know as `http.favicon.hash:116323821`.

**`--hash`**: The hash to match on: `sha256`, `md5`, or `shodan` (case-insensitive).

**Type:** `string`  
**Default:** `sha256`

**`--collection-id`, `-c`**, **`--org-id`, `-o`**, **`--fields`, `-f`**: Same as for [`search`](SEARCH.md#flags), including the restriction of `--org-id` to personal access tokens.

**`--page-size`, `-n`** and **`--max-pages`, `-p`**: Pagination, applied **per favicon**. Same as for [`search`](SEARCH.md#--page-size--n), including the [configured defaults](../GLOBAL_CONFIGURATION.md) and `--max-pages -1` for all pages.

## Output Formats

`favicon search` defaults to **`json`** output (or the global config value). Override with `--output-format` (or `-O`).

**Default:** `json`  
**Supported formats:** `json`, `yaml`, `tree`, `short`, `template`

In `json`/`yaml`/`tree`, stdout holds one list of hits in the same shape as `search` (`{"host": {...}}`, `{"webproperty": {...}}`), with a `source` field naming the file or URL that matched:

```json
[
  { "source": "assets/favicon.ico", "host": { "ip": "203.0.113.10", ... } },
  { "source": "assets/logo.png", "webproperty": { "hostname": "example.com", "port": 443, ... } }
]
```

```bash
# IPs serving any of your favicons, with the file each one matched
$ censys favicon search assets/* | jq -r '.[] | select(.host) | "\(.source)\t\(.host.ip)"'
```

The short view has one section per favicon, headed by its source and hit count and followed by its hashes, its query, and its hits in `search`'s short format. Favicons with no matches are still listed. Templates (`-O template`) use the [search result template](VIEW.md#templates), which prints a `Source:` line for each hit.

With `--print-only`, `json`/`yaml`/`tree` print a list of `{source, md5, sha256, shodan, query}` records, and `short`/`template` print the hash block for each favicon.

For every favicon, a summary line such as `assets/favicon.ico: 12 hits` (or `100 of 2345 hits` when more pages are available) and the API response metadata are printed to stderr. `--quiet` hides them.

`--streaming` is not supported for `favicon search`.

## Exit Codes

| Code | Meaning |
| ---- | ------- |
| 0    | Success, including searches with no hits, and runs where a later favicon's search failed after earlier results were printed (reported as partial data) |
| 1    | No usable favicon among the inputs, or an API error or missing credentials on the first search |
| 2    | Usage error before anything is sent: no arguments, an unsupported `--hash`, an invalid `--max-pages` (when searching), or `--org-id` with an OAuth login |
| 130  | Interrupted |

## Limitations

- **Exact matches only.** The Platform also stores a perceptual hash (`hash_phash`) for fuzzy matching, which is not supported yet.
- **One search per favicon**, run in input order. Files with identical content share a single API call. Each search is billed like a regular `search` with the same pagination, so check with `--print-only` first when hashing many files.
