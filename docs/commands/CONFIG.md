# Config Command

The `config` command shows the CLI's configuration. Credentials and organizations are managed with the [`auth` command](./AUTH.md).

## Usage

```bash
$ censys config print         # print current configuration
```

> [!NOTE]
> `censys config auth` and `censys config org-id` were removed in v1.3.0. Running them prints the command that replaces them. See [Upgrading from v1.2](./AUTH.md#upgrading-from-v12).

## Subcommands

### `config print`

Print the current configuration in YAML format, including all settings from your configuration file. See the [global configuration docs](../GLOBAL_CONFIGURATION.md) for details on all available configuration options.

