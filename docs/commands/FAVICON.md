# Favicon Command

The `favicon` command finds hosts and web properties on the Censys Platform that serve a given favicon. It is useful for brand protection (finding sites that reuse your logo or favicon), for pivoting from a known phishing kit or C2 panel to related infrastructure, and for fingerprinting products by their default favicon.

## `favicon search`

`favicon search` hashes one or more favicon images and runs one Platform search per favicon, printing the matching assets the same way [`search`](SEARCH.md) does, with each result labeled by the file it was found by.

### Usage

```bash
$ censys favicon search favicon.ico                         # a single file
$ censys favicon search assets/*                            # shell-expanded glob
$ censys favicon search 'assets/*.ico'                      # quoted glob, expanded by censys
$ censys favicon search https://example.com/favicon.ico     # download a favicon by URL
$ censys favicon search --hash shodan favicon.ico           # match on the Shodan hash
$ censys favicon search --print-only assets/*               # hashes and queries only, no API call
```

### Inputs

Each argument can be:

- **A file path.** Paths that exist are used as given, even if they contain glob characters (for example `icon[1].png`).
- **A glob.** Unquoted globs (`assets/*`) are expanded by your shell. Quoted globs (`'assets/*.png'`) are expanded by `censys` using Go's [`filepath.Glob`](https://pkg.go.dev/path/filepath#Match) syntax (`*`, `?`, `[...]`; `**` is not recursive). Matches are sorted, and duplicate paths are searched once.
- **An `http://` or `https://` URL.** The favicon is downloaded (using the global `--timeout-http`) and must return HTTP 200.

Inputs are skipped with a warning on stderr when they don't exist, match nothing, are directories, can't be read, are empty, are larger than 5 MiB, or are not images. ICO, PNG, GIF, JPEG, BMP, WebP and SVG are recognized by their content, not their file extension. `--quiet` suppresses the warnings. If no input can be used, the command exits with an error.

```bash
$ censys favicon search --print-only 'assets/*' missing.ico
Warning: skipping missing.ico: no such file or directory
Warning: skipping assets/notes.txt: not an image (detected text/plain; charset=utf-8)
...
```

### Hashes and Query Fields

For every favicon, three hashes are computed over the raw image bytes, matching the hash fields the Platform indexes under `http.favicons` (the `HTTPFavicon` model in the Censys Platform API):

| `--hash` | Platform field | Computed as |
| --- | --- | --- |
| `sha256` (default) | `hash_sha256` | Hex SHA-256 of the file |
| `md5` | `hash_md5` | Hex MD5 of the file |
| `shodan` | `hash_shodan` | Shodan-compatible MurmurHash3: base64-encode the file with a newline after every 76 characters (and at the end), then take the signed 32-bit MurmurHash3 (x86_32, seed 0). This equals Python's `mmh3.hash(codecs.encode(data, "base64"))`, so values from Shodan's `http.favicon.hash` can be compared directly. |

The query searches both hosts and web properties:

```text
host.services.endpoints.http.favicons.hash_sha256 = "<sha256>" or web.endpoints.http.favicons.hash_sha256 = "<sha256>"
```

All three hashes are exact matches on the same bytes, so they normally return the same assets; `--hash` is there for interoperability (e.g. a Shodan hash from a report) and in case a field is unpopulated for some records. The Platform also stores a perceptual hash (`hash_phash`) for fuzzy matching; it is not supported by this command yet.

### Flags

This section describes the flags available for `favicon search`. To see global flags and how they might affect this command, see the [global configuration docs](../GLOBAL_CONFIGURATION.md).

#### `--print-only`

Compute and print each favicon's hashes and search query without calling the API. No credentials are needed, so this is handy for checking a file, sharing a query, or pasting it into the Platform web UI.

**Type:** `boolean`  
**Default:** `false`

```bash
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

$ censys favicon search --print-only -O short favicon.ico
-------------------- favicon.ico --------------------
  SHA-256: a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b
  MD5: 0488faca4c19046b94d07c3ee83cf9d6
  Shodan: 116323821
  Query: host.services.endpoints.http.favicons.hash_sha256 = "a3fe…e32b" or web.endpoints.http.favicons.hash_sha256 = "a3fe…e32b"
```

(The example favicon is the Spring Boot default, well known as Shodan `http.favicon.hash:116323821`. The short query is abbreviated here.)

#### `--hash`

Which hash to match on: `sha256`, `md5`, or `shodan` (case-insensitive).

**Type:** `string`  
**Default:** `sha256`

```bash
$ censys favicon search --hash shodan favicon.ico
```

#### `--collection-id`, `-c`

Search within a specific collection instead of globally. Same as [`search --collection-id`](SEARCH.md#--collection-id--c).

#### `--org-id`, `-o`

The organization to run the searches as. Same as [`search --org-id`](SEARCH.md#--org-id), including the restriction to personal access tokens.

#### `--fields`, `-f`

Fields to return for each hit. Same as [`search --fields`](SEARCH.md#--fields--f).

#### `--page-size`, `-n` and `--max-pages`, `-p`

Pagination, applied **per favicon**. Defaults are `100` and `1` (or your configured [`search.page_size` / `search.max_pages`](../GLOBAL_CONFIGURATION.md)); `--max-pages -1` fetches every page. Same as [`search`](SEARCH.md#--page-size--n).

### Output

The default output is **`json`**. Supported formats: `json`, `yaml`, `tree`, `short`, `template`. `--streaming` is not supported.

- **`json` / `yaml` / `tree`**: a single list of hits in the same shape as `search` (`{"host": {...}}`, `{"webproperty": {...}}`), with a `source` field naming the file or URL that matched:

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

- **`short`**: one section per favicon, headed by its source and hit count, with its hashes and query followed by the hits in `search`'s short format. Favicons with no matches are still listed.
- **`template`**: the [search result template](VIEW.md#templates), which prints a `Source:` line for each hit.

For every favicon, a summary line such as `assets/favicon.ico: 12 hits` (or `100 of 2345 hits` when more pages are available) and the API response metadata are printed to stderr; `--quiet` hides them.

### Behavior Notes

- **One search per favicon**, run in input order. Files with identical content share a single API call.
- **Errors.** If the first search fails (for example, an authentication error), the command fails. If a later search fails, the results gathered so far are printed and the error is reported as partial data, as with `search`.
- **Credits.** Each favicon's search is billed like a regular `search` with the same pagination. Use `--print-only` to check what will be run first.
