# Censys CLI

`cencli` brings the authority of internet intelligence to your terminal. Analyze assets, perform queries, and hunt threats, all from the command line.

![cencli](examples/cencli.gif)

The Censys CLI is available for free and paid users of the Censys Platform, with support for macOS, Linux, and Windows.

## Quick Start

Make sure you have `cencli` [installed](#installation) and it is on your `$PATH`.

1. Log in with your browser. On the consent page, choose your organization or your free account:

    ```bash
    $ censys auth login
    ```

    To use a personal access token instead, run `censys auth login --with-token` and paste the token. In CI, set `CENSYS_API_TOKEN` instead. See the [auth command docs](./docs/commands/AUTH.md).

2. Check which credential and organization commands will use:

    ```bash
    $ censys auth status
    ```

3. That's it! You can now perform asset lookups, searches, and more with the `censys` command.

    ```bash
    $ censys view 8.8.8.8
    ```

## Installation

This section describes how to get `cencli` on your system.

### Homebrew

macOS and Linux users can install `cencli` using [Homebrew](https://brew.sh/):

```bash
$ brew install censys/tap/cencli
```

At the end of the installation process, `zsh` and `bash` completion scripts will be automatically generated and linked to your shell environment.

> [!WARNING]
> Do NOT try to run `brew install censys`. This is a legacy formula that is no longer maintained and in no way affiliated with `cencli`.

For Windows users (and those who prefer not to use Homebrew), you will need to use different methods, which are described below.

### Downloading the Binary

Stable binaries for different platforms (macOS/Linux/Windows) and architectures (amd64/arm64) are available for download on the [releases page](https://github.com/censys/cencli/releases). After you've downloaded and extracted the binary, make sure you add it to your `$PATH`.

> [!WARNING]
> For macOS users, your system may complain about the executable being untrusted after you try to run it. To bypass this, you can run `xattr -dr com.apple.quarantine /path/to/binary` to remove the quarantine flag. If you prefer to do this through the GUI, go to `Settings > Privacy & Security` and allow the executable to be run.

### Go Install

If you have Go 1.25+ installed, you can install `cencli` using the following command:

```bash
$ go install github.com/censys/cencli/cmd/cencli@latest
# make sure to rename the executable to 'censys'
$ mv "$(go env GOPATH)/bin/cencli" "$(go env GOPATH)/bin/censys"
```

### Build from source

Ensure you have Go 1.25+ installed, and run the following commands:

```bash
$ git clone https://github.com/censys/cencli.git
$ cd cencli
$ make censys # builds the executable to ./bin/censys
$ export PATH=$PATH:$(pwd)/bin
$ censys --help
```

## Usage

`cencli` supports various commands for accessing our platform. Run `censys --help` to see all available commands.

### Authentication

The `auth` command saves credentials as named profiles: a browser login, a personal access token or a service account. Commands use the active profile, and `--profile` chooses another one. When `CENSYS_API_TOKEN`, or `CENSYS_CLIENT_ID` and `CENSYS_CLIENT_SECRET`, are set, commands use them instead of the active profile. See the [auth command docs](./docs/commands/AUTH.md) for more details.

### Configuration

The `config` command prints the CLI's configuration. See the [config command docs](./docs/commands/CONFIG.md) for more details. Upgrading from v1.2? Stored credentials move into profiles on the first run, and the old `config auth` and `config org-id` commands print their replacements. See [Upgrading from v1.2](./docs/commands/AUTH.md#upgrading-from-v12).

### View

The `view` command allows you to fetch information about a particular host, certificate, or web property asset at a particular point in time. See the [view command docs](./docs/commands/VIEW.md) for more details.

![view](examples/view/view.gif)

You can also use `-O short` (or `--output-format short`) to render output using templates, which can be customized. See the [templating documentation](./docs/commands/VIEW.md#templates) for more details.

### Enrich

The `enrich` command looks up host IPs through the Censys Host Enrichment API — a lightweight API purpose-built to operationalize external internet data without traditional credit consumption. It returns a curated, fixed subset of host IPv4/IPv6 data designed for high-volume, automated lookups in SOC environments (such as SIEM and SOAR integrations) and is available to customers on the Censys Core plan. See the [enrich command docs](./docs/commands/ENRICH.md) for more details.

![enrich](examples/enrich/enrich.gif)

### Search

The `search` command allows you to perform Censys Platform searches, either globally or within a collection. You can also pass `--count` to print just the total number of matching results without paginating through them. See the [search command docs](./docs/commands/SEARCH.md) for more details.

![search](examples/search/search.gif)

### Favicon

The `favicon search` command hashes favicon images (local files, globs, or URLs) and finds the hosts and web properties that serve them, e.g. `censys favicon search assets/*`. It computes the SHA-256, MD5 and Shodan-compatible MurmurHash3 hashes the Platform indexes, runs one search per favicon, and labels every result with the file it matched. Use `--print-only` to see the hashes and queries without calling the API. See the [favicon command docs](./docs/commands/FAVICON.md) for more details.

### Aggregate

The `aggregate` command allows you to perform aggregate queries, either globally or within a collection. See the [aggregate command docs](./docs/commands/AGGREGATE.md) for more details.

![aggregate](examples/aggregate/aggregate.gif)

### Censeye

The `censeye` command allows you to perform a Censeye scan on a host. See the [censeye command docs](./docs/commands/CENSEYE.md) for more details.

![censeye](examples/censeye/censeye-interactive.gif)

### History

See how a host, web property, or certificate has changed over time: timeline events for hosts, daily snapshots for web properties (or scan timeline events with `--mode events`), and observation ranges for certificates. See the [history command docs](./docs/commands/HISTORY.md) for more details.

### Tags

The `tags` command lets you label and organize assets. You can manage tags themselves (`list`, `get`, `create`, `update`, `delete`), assign and unassign them on hosts, certificates, and web properties, and list what a tag is assigned to. Assets can be given as arguments, read from a file or STDIN, or selected in bulk by a CenQL query — bulk changes run as asynchronous jobs you can track, wait on, and cancel with `censys tags operations`. See the [tags command docs](./docs/commands/TAGS.md) for more details.

### Scan

The `scan` command requests a live rescan of a web property (`censys scan rescan example.com:443`, 10 credits per accepted request) and tracks scans until they complete (`censys scan get <scan-id> --wait`, free). Rescans require an organization and are never retried automatically. See the [scan command docs](./docs/commands/SCAN.md) for more details.

### Other Commands

- `$ censys org`: manage and view organization details. See the [org command docs](./docs/commands/ORG.md) for more details.
- `$ censys credits`: display credit details for your free user Censys account. See the [credits command docs](./docs/commands/CREDITS.md) for more details.
- `$ censys completion <bash|zsh|fish|powershell>`: generates shell completion scripts
- `$ censys version`: prints version information

## License

This project is licensed under the Apache License 2.0.
