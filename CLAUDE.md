# jikido

A command line, in Go, and a desktop app, in Kotlin, that organizes Claude Code sessions into nested groups and reminds the user before a session's prompt cache goes cold.

**Read [docs/design.md](docs/design.md) first.** It says what jikido does and every rule it keeps. If the code and the design disagree, stop and ask: don't pick one.

- Never push.
- Never send to a real session (`sesshin send`, or anything that calls it) without asking the user first.
- Tests never touch the user's real sessions, config or state. Use a fake `sesshin`, a fake `bookmarks_command`, a fake clock and temporary directories.
