# Engine database changes

This source revision uses an initial baseline for pre-launch development.
In the Inshopa workspace follow the owner-controlled database lifecycle
switch in the workspace AGENTS.md. Edit shared tables once in
`commercepg/migrations/001_initial.sql` and standalone-only tables and
bindings in `internal/database/migrations/001_initial.sql`. Do not add
incremental revisions during this phase. Keep platform-specific SQL private.
Recheck both consumers after common edits. Verify a fresh disposable local
installation, dry-run, replay and rejection of changed history. Recreate
affected disposable local development databases when the baseline changes.
Never reset an operator's installation. See [database upgrades](README.md#database-upgrades).
