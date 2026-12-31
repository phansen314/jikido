# jikido

A command line that organizes [Claude Code](https://claude.com/claude-code) sessions into nested groups. [sesshin](https://github.com/phansen314/sesshin) owns the sessions; jikido only says which group each is in. A desktop window, and reminders before a session's prompt cache goes cold, are still to come: [docs/design.md](docs/design.md) is the whole plan.

For Linux and macOS. It has been run on Linux only: the macOS build compiles, and is otherwise untried.

## Install

It needs sesshin v1.2 or later on `PATH`, and Go 1.26 to build.

```sh
go build -o ~/.local/bin/jikido ./cmd/jikido
```

## Use

```sh
jikido group create Work                      # {"ok":true,"result":{"id":1},"warnings":[]}
jikido group create API --parent 1
jikido group list
jikido group rename 2 'API v2'
jikido group move 2 --top                     # or --parent, --before or --after, and a group's ID
jikido group set 1 --bookmark-command '/shingi:bookmark /work'    # or --clear
jikido group delete 2                         # says how many sessions it would unfile
jikido group delete 2 --yes                   # deletes it

jikido file 12 --group 1                      # any session, as sesshin names it
jikido file self --group 1                    # the session this runs in
jikido file 12 --none

jikido sessions                               # live ones, each with its group
jikido sessions --unfiled --all               # ended ones too
jikido sessions --group 1                     # its own, not its subgroups'
```

Every command prints one line of JSON: `result` when `ok` is true, or an `error` with a `kind` for programs and a `message` for people. It exits 0, 1 for a failure, or 2 when it couldn't read the command line.

In `sessions`, `group` is null for an unfiled session, and `filing` says why:

| `filing` | |
|---|---|
| `filed` | It's in `group`. |
| `never` | Nobody has filed it. |
| `none` | You chose no group. |
| `missing-group` | Its group was deleted. |
| `invalid` | jikido's key in its sesshin `extra` holds something jikido didn't write. |

`can_file` is false while sesshin hasn't recorded the session yet, so it can't be filed.

## Files

| | Linux | macOS |
|---|---|---|
| `groups.json`, `config.toml` | `~/.config/jikido`, or in `$XDG_CONFIG_HOME` | `~/Library/Application Support/jikido` |
| `lock` | `~/.local/state/jikido`, or in `$XDG_STATE_HOME` | the same |

If `groups.json` or `config.toml` is damaged, jikido stops and says so, and leaves the file as it is.

`config.toml` is optional, and so is everything in it. These are read now:

```toml
sesshin = "sesshin"                  # a name to find on PATH, or an absolute path
extra_path = ["/opt/homebrew/bin"]   # searched before PATH; none by default
```

`bookmark_command`, `bookmarks_command`, `lead_secs`, `min_recache_tokens` and `notifications` are accepted, but nothing uses them yet.

## Speed

Median of 30 runs, on Fedora 44 with 342 sessions recorded:

| | jikido | sesshin's own `list`, which it waits for |
|---|---|---|
| `jikido group list` | 1.6 ms | not run |
| `jikido sessions` | 47 ms | 47 ms |
| `jikido sessions --all` | 67 ms | 66 ms |

## Develop

```sh
go test -race -count=1 ./...
```

`-count=1` matters: Go's test cache doesn't notice a change to the fake sesshin. Tests run that fake, and use temporary directories. A test that reaches for the real `HOME`, or the `sesshin` on `PATH`, fails the run.
