# jikido: design

`jikido` is a desktop app and command line, in Kotlin, that organizes my Claude Code sessions into nested groups and reminds me before a session's prompt cache goes cold. It's a local, single-user tool for Linux and macOS, in its own repo.

It does one thing: keeps sessions in order and watches their clocks. `sesshin` (https://github.com/phansen314/sesshin) owns the sessions and the terminal. jikido manages no work: no tasks, statuses, due dates or notes. It never depends on koan or shingi; the only link is two commands in its config.

kitty is the only terminal supported for now, on both Linux and macOS.

## Structure
Kotlin, with Compose Multiplatform for desktop. Check current versions; don't rely on memory.
- **core**: no UI dependency. Holds every rule below, and all calls to other programs.
- **cli**: thin commands over core, printing JSON.
- **app**: the Compose UI over core. It makes no decisions itself.

## Groups
**A session's group** is one key in its sesshin `extra`: `{"jikido": {"group": 41}}`. Write it with `sesshin update --extra-merge`, and leave other keys alone. The merge is shallow, so keep only jikido's own data under `jikido`. A session is in at most one group; a group can hold any number.

**The groups** are in jikido's own file: ID, name, parent, order among siblings, and an optional bookmark command. IDs are integers and never reused, so renaming or moving a group touches no session.

**Unfiled** means no `jikido` key, a null group, or a group that no longer exists. Choosing no group writes `{"jikido": {"group": null}}`, so it can be told apart from never having been filed. A brand-new session can have a null `extra`, and `update` then fails with `no-sesshin-file`: show it as unfiled, and say it can't be filed yet.

**Deleting a group:** refuse while it has subgroups. Otherwise its sessions become unfiled; confirm first, with the count.

## Files
Use the standard config and state locations: XDG on Linux, `~/Library/Application Support/jikido` on macOS. The app and CLI can run at once, so take a lock, re-read, then write atomically. The app picks up changes the CLI makes. If a file is corrupt, stop and say so; never start again from empty.

Config, with defaults:
- `bookmark_command`: `/shingi:bookmark`, the text sent to a session
- `bookmarks_command`: unset. I'll point it at shingi's `recipes/bookmarks/bookmarks.sh`
- `lead_secs`: 90
- `min_recache_tokens`: 50000
- `notifications`: on
- a path to sesshin, and extra `PATH` entries, since desktop apps often start with a short `PATH`

## Commands
```
jikido group list | create <name> [--parent <id>] | rename | move | delete
jikido group set <id> --bookmark-command <text>       # or --clear
jikido sessions [--unfiled | --group <id>] [--all]    # --all includes ended ones
jikido file <session> --group <id>                    # or --none; <session> can be self
jikido new --group <id> --cwd <dir>                   # sesshin spawn, already filed
jikido due                                            # sessions due a bookmark now
jikido bookmark <session>
```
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
Use sesshin's commands, never its files. Pass arguments as a list, never through a shell. Ignore unknown JSON fields, and treat unknown values as "unknown". Use timeouts, keep calls off the UI thread, and never overlap polls.

## Tests
Test core and the CLI against a fake `sesshin`, a fake `bookmarks_command` and a fake clock, never my real sessions, config or state. Cover:
- filed, unfiled, set to none, missing-group and null-`extra` sessions
- filing keeps other `extra` keys
- group IDs aren't reused; a group can't move inside itself
- the app and CLI writing at the same time
- each due rule on both sides of its limit, both cache lengths, and compaction
- a bookmarked session isn't due again until a later turn ends, whether jikido sent the command or I ran it, and across a restart
- a sent command that makes no bookmark, and both kinds of `send` failure
- the bookmark command: from the group, from a parent, and the default
- filing across `/clear`: a continued session, one I'd already filed or set to none, and one whose old session is gone
- `bookmarks_command` unset, failing, and slow
- each event log outcome
