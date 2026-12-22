# Auth Command

The `auth` command saves credentials as named **profiles** and chooses which one commands use. A profile holds one credential:

- a **browser login**, which you create with your web browser;
- a **personal access token**;
- a **service account** client ID and secret.

Commands use the **active profile**. `--profile` chooses another saved profile for one command. When credential environment variables are set, commands use them instead of the active profile.

## Usage

```bash
$ censys auth login                                   # log in with your browser
$ censys auth login --with-token < token.txt          # save a personal access token
$ censys auth login --client-id <id> < secret.txt     # save a service account
$ censys auth status                                  # show the credential the next command uses
$ censys auth list                                    # list saved profiles
$ censys auth switch <profile>                        # make a saved profile active
$ censys auth set-org <org-id>                        # set a token profile's default organization
$ censys auth logout [<profile>]                      # remove a profile
$ censys auth token                                   # print the current access token
```

`--profile <name>` works on every command, including `auth login`, where it names the profile to create.

## Subcommands

### `auth login`

Saves a credential as a profile and makes it the active profile. The profile is named `default` unless `--profile` names another one.

#### Browser login

```bash
$ censys auth login
Opening your browser to:

    https://oauth2.censys.io/oauth2/auth?client_id=censys-cencli&...

Waiting for login to complete...

Saved your browser login as the profile "default". It is now active.
It is bound to the organization "Example Org".
```

The CLI starts a listener on `127.0.0.1:5555`, opens your browser, and saves the tokens when you finish. Port `5555` must be free. The login waits up to 5 minutes.

On the consent page you choose **one organization** or your **free account**. The profile is bound to that choice, as described in [Choosing the organization](#choosing-the-organization). The CLI refreshes the access token automatically.

To keep logins for several organizations, give each one its own profile:

```bash
$ censys auth login --profile acme
$ censys auth login --profile personal
```

#### Personal access token

```bash
$ censys auth login --with-token < token.txt
$ censys auth login --with-token --org-id <org-id> --profile work
```

`--with-token` reads the token from stdin. In a terminal it asks for the token with hidden input instead. The CLI never reads the token from a command-line argument, so it does not appear in your shell history.

Before saving, the CLI checks the token with a free API call. With `--org-id`, the check reads that organization, and the organization becomes the profile's default.

#### Service account

```bash
$ censys auth login --client-id <client-id> --profile ci < secret.txt
```

`--client-id` reads the client secret from stdin, or asks for it with hidden input in a terminal. The CLI requests a token, asks the authorization server which organization the service account belongs to, and binds the profile to it. Create and manage service accounts in your [Organization Settings](https://accounts.censys.io/settings/organization/service-accounts). See [service accounts](https://docs.censys.com/docs/platform-service-accounts) for details.

#### Replacing a profile

If the profile name already exists, the CLI asks before replacing it in a terminal. Outside a terminal, pass `--replace`. The CLI checks the new credential before it replaces the old one. Logging in again with the same name is how you store a rotated token or secret.

#### Flags for `auth login`

- **`--with-token`**: Save a personal access token, read from stdin or a hidden prompt.
- **`--client-id <id>`**: Save a service account with this client ID. The secret is read from stdin or a hidden prompt.
- **`--org-id <id>`, `-o`**: Set the default organization of a personal access token profile. Use it with `--with-token`.
- **`--replace`**: Replace an existing profile with the same name without asking.
- **`--no-browser`**: Print the login URL instead of opening a browser. The redirect still targets `127.0.0.1:5555`, so the browser must run on, or forward to, the machine that runs `censys`.

### `auth status`

Shows the credential the next command will use and where it came from: `--profile`, environment variables, `CENSYS_PROFILE` or the active profile. It also shows the profile, its kind, the account or client ID, and the organization.

It exits with code 1 when there is no credential to use, so scripts can check for one. JSON output still prints in that case, with `"configured": false`.

`auth status` does not check that the credential is valid. It makes no network call, except for a service account from environment variables, where it asks the authorization server for the organization.

```bash
$ censys auth status --output-format json
{
  "configured": true,
  "source": "active_profile",
  "profile": "default",
  "kind": "browser",
  "account": "you@example.com",
  "scope": "organization",
  "organization_id": "8c96558b-e12b-450b-91df-098960153f13",
  "organization_name": "Example Org",
  "expires_at": "2026-01-01T12:00:00Z"
}
```

The fields are:

| Field | Values |
|---|---|
| `configured` | Whether there is a credential to use. It does not mean that the API accepts it. |
| `source` | `flag`, `environment`, `profile_environment` or `active_profile` |
| `kind` | `browser`, `personal_access_token` or `service_account` |
| `scope` | `organization` for a bound credential, `free_account` for a browser login bound to the free account, or `per_command` for a personal access token |
| `expires_at` | When the saved access token expires. The CLI gets a new one automatically, so this is not when you must log in again. It is absent for personal access tokens. |

### `auth list`

Lists saved profiles with their kind, account or client ID, organization name and organization ID. An asterisk marks the active profile. Secrets are never shown. `--output-format json` returns the same data.

### `auth switch <profile>`

Makes a saved profile active.

### `auth set-org`

Sets the default organization of a personal access token profile. The CLI first checks that the token can read the organization.

```bash
$ censys auth set-org <org-id>                  # set the default
$ censys auth set-org --no-org                  # clear it, so commands use your free account
$ censys auth set-org <org-id> --profile work   # change another profile
```

Browser logins and service accounts are bound when you log in, so `set-org` fails for them.

### `auth logout [<profile>]`

Removes a profile and its credential from disk. With no name, it removes the profile the next command would use. Pass a name or `--profile`, not both. For a browser login it also revokes the login with the authorization server.

If you remove the active profile, no profile is active afterwards. Run `censys auth switch` or `censys auth login` to choose one. If the credential comes from environment variables, `logout` fails and tells you which variables to unset.

### `auth token`

Prints the access token that the next command would send, so you can call the API with other tools. It refreshes or requests the token first if needed. For a personal access token, it prints the token itself.

```bash
$ curl -H @- https://api.platform.censys.io/v3/global/asset/host/8.8.8.8 <<< "Authorization: Bearer $(censys auth token)"
```

This example sends the header on stdin, so the token does not appear in the process list.

The output is a secret. Do not paste it into logs or chats.

## Choosing the credential

The CLI picks the credential for each command in this order:

1. The profile named by `--profile`.
2. Credentials in environment variables: `CENSYS_API_TOKEN` for a personal access token, or `CENSYS_CLIENT_ID` with `CENSYS_CLIENT_SECRET` for a service account.
3. The profile named by `CENSYS_PROFILE`.
4. The active profile.

Setting a token and a client ID together is an error. Setting only one of the client ID and the client secret is also an error.

### CI and scripts

Set environment variables to authenticate without saving a profile:

```bash
export CENSYS_API_TOKEN=...        # a personal access token
export CENSYS_ORG_ID=...           # optional: its organization
censys view 8.8.8.8
```

```bash
export CENSYS_CLIENT_ID=...        # a service account
export CENSYS_CLIENT_SECRET=...
censys org details
```

The CLI never writes credentials from environment variables to disk. A service account from environment variables requests a new access token for each command.

| Variable | Meaning |
|---|---|
| `CENSYS_API_TOKEN` | A personal access token. |
| `CENSYS_CLIENT_ID`, `CENSYS_CLIENT_SECRET` | A service account. |
| `CENSYS_ORG_ID` | The organization for a personal access token. Browser logins and service accounts ignore it. |
| `CENSYS_PROFILE` | The saved profile to use. |

## Choosing the organization

| | Browser login | Personal access token | Service account |
|---|---|---|---|
| Where the organization comes from | the consent page | `--org-id` at login, or `censys auth set-org` | the service account itself |
| `--org-id` or `--no-org` on a command | error | used for that command | error |
| `CENSYS_ORG_ID` | ignored | used when no flag is given | ignored |
| No organization | the free account, if you chose it on the consent page | the free account | not possible |

`--no-org` is only on commands that can use your free account, such as `view` and `search`. Commands that need an organization, such as `org`, `enrich` and `scan`, take only `--org-id`.

For a personal access token, the order is `--org-id` or `--no-org`, then `CENSYS_ORG_ID`, then the profile's default organization, then your free account. If you have no organization, you need no setting at all.

A browser login is strict in both directions:

- A login bound to an **organization** cannot use free-account commands such as `censys credits`.
- A login bound to your **free account** cannot use organization commands such as `censys org` and `censys enrich`.

To act on another organization, log in to it with another profile, such as `censys auth login --profile acme`, or use a personal access token profile.

## Storage

Profiles are stored in a SQLite database in the CLI data directory, which is `~/.config/cencli/cencli.db` by default. On macOS and Linux, the CLI creates the directory and the database readable only by your user. On Windows, the directory is in your user profile, which other users cannot read by default.

## Upgrading from v1.2

The first run of v1.3.0 moves your stored credentials into profiles:

- Each personal access token becomes a profile named from its description.
- The browser login becomes the profile `default`, or `browser` if a token already uses that name.
- The active organization ID becomes the default organization of each token profile. The CLI prints the organization IDs it does not keep.
- The credential you used last becomes the active profile.

The move is one way. If you go back to v1.2, it sees no stored credentials.

The old commands now print their replacement:

| Old command | New command |
|---|---|
| `censys config auth add` | `censys auth login --with-token` |
| `censys config auth add --value-file <file> --name <name>` | `censys auth login --with-token --profile <name> < <file>` |
| `censys config auth` | `censys auth list` |
| `censys config auth activate <id>` | `censys auth switch <profile>` |
| `censys config auth delete <id>` | `censys auth logout <profile>` |
| `censys config org-id add`, `activate` | `censys auth set-org <org-id>`, or `--org-id` at login |
| `censys config org-id delete` | `censys auth set-org --no-org` |

In the JSON output of `censys auth status`, `authenticated` is now `configured`, and `method` is now `kind`. The command now exits with code 1 when there is no credential.
