# jikido: design

`jikido` is a command line, in Go, and a desktop app, in Kotlin, that organizes my Claude Code sessions into nested groups and reminds me before a session's prompt cache goes cold. It's a local, single-user tool for Linux and macOS, in its own repo.

It does one thing: keeps sessions in order and watches their clocks. `sesshin` (https://github.com/phansen314/sesshin) owns the sessions and the terminal. jikido manages no work: no tasks, statuses, due dates or notes. It never depends on koan or shingi; the only link is two commands in its config.

kitty is the only terminal supported for now, on both Linux and macOS.

## Structure
- **CLI**: `jikido`, in Go. Holds every rule below, makes all calls to other programs, and prints JSON.
- **App**: the window, in Kotlin with Compose Multiplatform for desktop. It runs `jikido` and nothing else, and makes no decisions itself.

Check current versions; don't rely on memory.

## Groups
**A session's group** is one key in its sesshin `extra`: `{"jikido": {"group": 41}}`. Write it with `sesshin update --extra-merge`, and leave other keys alone. The merge is shallow, so keep only jikido's own data under `jikido`. A session is in at most one group; a group can hold any number.

**The groups** are in jikido's own file: ID, name, parent, order among siblings, and an optional bookmark command. IDs are integers and never reused, so renaming or moving a group touches no session. Names are one line, and may repeat.

**Unfiled** means no `jikido` key, a null group, or a group that no longer exists. Choosing no group writes `{"jikido": {"group": null}}`, so it can be told apart from never having been filed. A brand-new session can have a null `extra`, and `update` then fails with `no-sesshin-file`: show it as unfiled, and say it can't be filed yet.

**Deleting a group:** refuse while it has subgroups. Otherwise its sessions become unfiled, without being changed themselves; confirm first, with the count. `group delete` alone changes nothing and fails with `needs-confirmation`, giving the numbers of live and ended sessions. With `--yes` it deletes. If sesshin can't give the count, it fails.

**If the groups file is lost,** old sessions still name their groups. So when jikido creates the file, IDs start above the highest group any session names.

## Files
Use the standard config and state locations: XDG on Linux, `~/Library/Application Support/jikido` on macOS. Several `jikido` processes can run at once, some of them started by the app, so take a lock, re-read, then write atomically. The app picks up changes made outside it. If a file is corrupt, stop and say so; never start again from empty.

- `groups.json`, with the config: the user sets groups up, and they're worth backing up. Each group holds its subgroups, so its place in the file is its parent and order. `next_id` is above every ID ever given out. If the file is a symlink, write to what it points to, and keep the link. A link to a missing file, or a field jikido doesn't know, stops it as a corrupt file does.
- `config.toml`, with the config. The user edits it, and jikido only reads it. A missing file means the defaults, and an unknown setting is a warning. Paths in it are absolute, without `~`.
- `lock`, with the state. Give up on it after 5 seconds.

Settings, with defaults:
- `bookmark_command`: `/shingi:bookmark`, the text sent to a session
- `bookmarks_command`: unset. I'll point it at shingi's `recipes/bookmarks/bookmarks.sh`
- `lead_secs`: 90
- `min_recache_tokens`: 50000
- `notifications`: on
- `sesshin`: `sesshin`, a name to find on `PATH` or an absolute path
- `extra_path`: none. Directories to search before `PATH`, since desktop apps often start with a short `PATH`

## Commands
```
jikido group list | create <name> [--parent <id>] | rename <id> <name>
jikido group move <id> --parent <id>                  # or --top, --before <id>, --after <id>
jikido group delete <id> [--yes]
jikido group set <id> --bookmark-command <text>       # or --clear
jikido sessions [--unfiled | --group <id>] [--all]    # --all includes ended ones; --group leaves out subgroups
jikido file <session> --group <id>                    # or --none; <session> can be self
jikido new --group <id> --cwd <dir>                   # sesshin spawn, already filed
jikido due                                            # sessions due a bookmark now
jikido bookmark <session>
```
Each prints one line, in the form sesshin and koan use: `{"ok": true, "result": …, "warnings": []}`, or `{"ok": false, "error": {"kind", "message", "details"}, "warnings": []}`. The exit code is 0, 1 for a failure, or 2 for a usage error. Programs go by `kind`; `message` is for people.

`sessions` gives each session's group, why an unfiled one is unfiled (never filed, set to none, its group is gone, or jikido's key holds something else), and whether it can be filed yet. A session whose liveness sesshin can't tell counts as live. sesshin's own warnings are passed on.

Headless sessions (`claude -p`, and those started by other sessions) are never listed or counted.

Measure the CLI's startup time and tell me.

## Bookmarks
jikido doesn't make or store bookmarks. `bookmarks_command` prints `{"ok": true, "result": {"bookmarks": [...]}}`, newest first. Each has `path`, `name`, `waiting`, `made` and `continued`; `made`, and each entry in `continued`, has `at` and, when known, the session's `uuid`, which is sesshin's `session_id`. On failure it prints `{"ok": false, "error": {"message": ...}}` and exits 1. Run it about every 15 seconds, and just after a turn that jikido sent a bookmark command to. If it isn't set, hide Bookmark, Copy continue command and `jikido bookmark`, and keep everything else working, reminders included. If it fails, say so and keep the last list.

**Bookmarked:** making a bookmark is itself a turn, which refreshes the cache and advances `event_seq`. A session counts as bookmarked from its newest bookmark's `made.at` until a turn after that one ends. Record the `event_seq` at which the bookmark turn ended, and compare against it. If jikido wasn't running to see that, take the last turn as the bookmark turn when `last_event_at` is within two minutes of `made.at`. Compaction also advances `event_seq`, but isn't a turn. It doesn't matter whether I clicked Bookmark or ran the command myself.

**Sending:** send the command of the session's group, or of its nearest parent group that has one, or else `bookmark_command`. For example, my one-offs group sends `/shingi:bookmark /one-offs`.
- Record that it was sent before sending, and don't send again while that turn may still be running.
- If the turn ends with no new bookmark, show "Bookmark needs you". I can then click Bookmark again.
- If `send` fails with nothing typed, drop the record. If text may have been typed, keep it and tell me.
- Never retry a `send` by itself, and never use `--force`.

**Across `/clear`:** a cleared session's successor starts unfiled. When a session's `uuid` appears in a bookmark's `continued`, and that session has no `jikido` key, put it in the group of the session in `made`. If it appears in several, use the latest. Never override a group I chose, including none. Otherwise, don't guess.

**Copy continue command:** for a session with a waiting bookmark, live or ended, copy `/shingi:continue <path>`. Make that text configurable too.

## Due
A session is due when all of these hold:
- `attention` is `your_turn` and `last_event_type` is `stop`
- `prompt_cache.state` is `warm`, and `expires_at` is less than `lead_secs` away
- `prompt_cache.recache_tokens` is at least `min_recache_tokens`; null is not due
- it isn't bookmarked, as above

`expires_at` already reflects a 5-minute or 1-hour cache, so add no TTL setting.

## The window
A narrow column that stays visible beside other windows.
- **Top strip:** the next three warm sessions going cold, from any group, with large countdowns. Leave out working and bookmarked sessions.
- **Below:** the group tree, then Unfiled. Groups collapse, and show how many of their sessions are due. Create, rename, reorder and nest them here, set a group's bookmark command, and drag sessions between them.
- **Session row, one line:** name, attention, countdown or "cold", tokens to re-cache, Bookmark, Focus. Clicking the name shows the directory, branch, sesshin ID, a group picker, and Copy continue command.
- **Bookmark** appears on any idle, warm session, due or not. Hide it when the session is working, blocked, cold or bookmarked.
- **Order:** rows don't move by urgency; the strip handles that. Dim cold sessions in place.
- **Ended sessions:** hidden, with a toggle on each group.
- **Reminder:** when a session becomes due, highlight it and send one desktop notification. Once per idle spell.

Poll live sessions every few seconds, and ended ones much less often. Run countdowns locally. If sesshin fails, keep the last data and mark it stale.

## Event log
This is how I'll decide whether to automate bookmarking. Append a JSON line with time, session, group and `recache_tokens` when a session becomes due, when it's bookmarked (before or after the reminder), when I return to it without bookmarking, and when it goes cold without a bookmark. Put a `jq` command in the README that counts each outcome.

Don't build automatic bookmarking, or a setting for it.

## Calling other programs
Use sesshin's commands, never its files. Pass arguments as a list, never through a shell. Ignore unknown JSON fields, and treat unknown values as "unknown". Use timeouts (10 seconds for sesshin), keep calls off the UI thread, and never overlap polls.

## Tests
Test the CLI against a fake `sesshin`, a fake `bookmarks_command` and a fake clock, never my real sessions, config or state. Cover:
- filed, unfiled, set to none, missing-group and null-`extra` sessions
- filing keeps other `extra` keys
- group IDs aren't reused; a group can't move inside itself
- several `jikido` processes writing at the same time
- each due rule on both sides of its limit, both cache lengths, and compaction
- a bookmarked session isn't due again until a later turn ends, whether jikido sent the command or I ran it, and across a restart
- a sent command that makes no bookmark, and both kinds of `send` failure
- the bookmark command: from the group, from a parent, and the default
- filing across `/clear`: a continued session, one I'd already filed or set to none, and one whose old session is gone
- `bookmarks_command` unset, failing, and slow
- each event log outcome
