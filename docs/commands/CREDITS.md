# Credits Command

The `credits` command displays credit details for your free user Censys account.

## Usage

```bash
$ censys credits  # show free user credits
```

## Description

This command shows your personal free user credit balance and usage information. Free user credits are associated with your individual Censys account, not an organization.

**Note:** This command only shows free user credits. If you want to see organization credits for a paid account, use [`censys org credits`](ORG.md#org-credits) instead.

With a personal access token that has a default organization, the command also prints a reminder on stderr that these are free account credits. `--quiet` hides it.

**Bound credentials:** A browser login bound to an organization, or a service account, cannot read free user credits. This command then fails and points you to `censys org credits`. To view free user credits, log in to your free account with another profile, such as `censys auth login --profile personal`, or use a personal access token profile. See [Choosing the organization](AUTH.md#choosing-the-organization).

## Output Formats

The `credits` command defaults to **`short`** output format, which displays results in a human-readable format. You can override this with the `--output-format` flag (or `-O`).

**Default:** `short`  
**Supported formats:** `json`, `yaml`, `tree`, `short`

### Examples

```bash
# Default: human-readable output
$ censys credits

# JSON output
$ censys credits --output-format json
$ censys credits -O json

# YAML output
$ censys credits --output-format yaml
```

## Free User vs Organization Credits

| Command | Description |
|---------|-------------|
| `censys credits` | Shows free user credits for your personal account |
| `censys org credits` | Shows organization credits for paid accounts |

If you have a paid organization account and want to check your organization's credit balance, use `censys org credits` instead.
