# Migration Apply Runbook

This runbook freezes the current production-safe ordering for the project-owned SQL migration tooling. It is an operator workflow for `cmd/metin2-migrate`, not daemon startup policy and not a DB-backed runtime claim.

## Scope and guardrails

Use this workflow when you need to apply the embedded `db/migrations` catalog to an operator-managed `database/sql` target.

The current boundary is deliberately narrow:

- mutating migration execution is CLI-only through `metin2-migrate apply`;
- shipped daemon ops endpoints remain read-only (`catalog`, `status`, `ledger-snapshot`, and offline plan helpers);
- stock CLI/daemon binaries do not register or select a production DB engine/driver (a build-tagged SQLite harness proves live ledger apply/read/snapshot under `go test -tags=sqlite_harness ./db/migrations -run SQLiteHarness`, programmatic `0002` roster SQL import under `go test -tags=sqlite_harness ./internal/accountstore -run SQLiteHarnessRosterImport`, programmatic `0003` item-state SQL import (including additive `0024` presence-aware instance sockets and additive `0027` presence-aware instance attributes) under `go test -tags=sqlite_harness ./internal/accountstore -run SQLiteHarnessItemStateImport`, programmatic `0004` quest-state SQL import under `go test -tags=sqlite_harness ./internal/queststate -run SQLiteHarnessQuestStateImport`, programmatic `0011` point-state SQL import under `go test -tags=sqlite_harness ./internal/accountstore -run SQLiteHarnessPointStateImport`, programmatic `0023` myshop unit-prices SQL import under `go test -tags=sqlite_harness ./internal/accountstore -run SQLiteHarnessMyShopUnitPricesImport`, programmatic `0015` safebox-state SQL import (including additive `0025` presence-aware safebox cell instance sockets and additive `0028` presence-aware safebox cell instance attributes) under `go test -tags=sqlite_harness ./internal/safeboxstore -run SQLiteHarnessSafeboxStateImport`, programmatic `0010` ground-item-state SQL import (including additive `0026` presence-aware instance sockets and additive `0029` presence-aware instance attributes) under `go test -tags=sqlite_harness ./internal/worldruntime -run SQLiteHarnessGroundItemStateImport`, and programmatic `0009` item-template-state SQL import under `go test -tags=sqlite_harness ./internal/itemstore -run SQLiteHarnessItemTemplateStateImport`, programmatic `0007` auth-login-ticket-handoff SQL import under `go test -tags=sqlite_harness ./internal/loginticket -run SQLiteHarnessAuthLoginTicketHandoffImport`, and programmatic tip-`0013` static-actor content-state SQL import under `go test -tags=sqlite_harness ./internal/staticstore -run SQLiteHarnessStaticActorContentStateImport`; see [SQLite schema_migrations driver-backed harness](../plans/2026-08-25-sqlite-schema-migrations-driver-harness.md), [account/character roster SQL import/backfill](../plans/2026-08-25-account-character-roster-sql-import-backfill.md), [character item-state SQL import/backfill](../plans/2026-08-26-character-item-state-sql-import-backfill.md), [seeded item instance-sockets tip sync](../plans/2026-08-30-seeded-item-instance-sockets-import-export-drill.md), [character item instance-attributes SQL additive](../plans/2026-08-30-character-item-instance-attributes-sql-additive.md), [seeded item instance-attributes tip sync](../plans/2026-08-31-seeded-item-instance-attributes-import-export-drill.md), [character quest-state SQL import/backfill](../plans/2026-08-26-character-quest-state-sql-import-backfill.md), [character point-state SQL import/backfill](../plans/2026-08-26-character-point-state-sql-import-backfill.md), [character myshop unit-prices migration](../plans/2026-08-29-character-myshop-unit-prices-migration.md), [character safebox-state SQL import/backfill](../plans/2026-08-26-character-safebox-state-sql-import-backfill.md), [seeded safebox cell instance-sockets tip sync](../plans/2026-08-30-seeded-safebox-cell-instance-sockets-import-export-drill.md), [safebox cell instance-attributes SQL additive](../plans/2026-08-30-character-safebox-item-instance-attributes-sql-additive.md), [seeded safebox cell instance-attributes tip sync](../plans/2026-08-31-seeded-safebox-cell-instance-attributes-import-export-drill.md), [bootstrap ground-item-state SQL import/backfill](../plans/2026-08-26-bootstrap-ground-item-state-sql-import-backfill.md), [seeded ground-item instance-sockets tip sync](../plans/2026-08-30-seeded-ground-item-instance-sockets-import-export-drill.md), [bootstrap ground-item instance-attributes SQL additive](../plans/2026-08-31-bootstrap-ground-item-instance-attributes-sql-additive.md), [item-template-state SQL import/backfill](../plans/2026-08-26-item-template-state-sql-import-backfill.md), and [auth-login-ticket-handoff SQL import/backfill](../plans/2026-08-26-auth-login-ticket-handoff-sql-import-backfill.md), [static-actor content-state SQL import/backfill](../plans/2026-08-27-static-actor-content-state-sql-import-backfill.md));
- account, character, item, quest, content, login-ticket, and world runtime stores are still bootstrap/file-backed unless a later repository slice says otherwise;
- executable SQL and DSNs must not be copied into logs, tickets, or audit summaries.

CLI stderr contract: `writeMigrationCommandError` replaces the exact nonempty
operator DSN with `<redacted-dsn>` and also masks standalone `password=<value>`
(including quoted values) and `user:<password>@` userinfo fragments in driver
errors. A missing/whitespace-only DSN still follows the existing empty-DSN
error path; this is a defensive stderr scrub, not permission to log credentials
or a change to apply/rollback, backups, or the CLI-only mutation boundary.

## Required artifacts

Keep these files together for each migration run:

- `migration-catalog.json` — metadata-only `go-metin2-migration-catalog-summary-v1` inventory retained from `metin2-migrate catalog` or loopback `GET /local/db/migrations/catalog`;
- `migration-catalog-status.json` — optional `go-metin2-migration-catalog-status-v1` output from re-validating a retained catalog without opening a database — see [CLI catalog-status](../plans/2026-09-05-cli-catalog-status-contract-freeze.md);
- `ledger-snapshot.json` — strict `go-metin2-schema-migrations-ledger-v1` input exported from the target before mutation;
- `ledger-snapshot-status.json` — optional `go-metin2-schema-migrations-ledger-snapshot-status-v1` output from re-validating a retained ledger snapshot before planning, preflight, or apply;
- `migration-plan-artifact.json` — strict `go-metin2-migration-plan-artifact-v1` output reviewed before mutation;
- `plan-artifact-status.json` — optional `go-metin2-migration-plan-artifact-status-v1` output from re-validating a retained plan artifact before handoff review, preflight, or apply;
- `apply-preflight.json` — strict `go-metin2-migration-apply-preflight-v1` output generated immediately before backup validation and mutation;
- `apply-preflight-status.json` — optional `go-metin2-migration-apply-preflight-status-v1` output from re-validating a retained preflight artifact before handoff review, release evidence collection, or incident triage;
- `migration-apply.lock` — an operator-chosen local lock path that should not already exist; while reserved, it contains metadata-only `go-metin2-migration-apply-lock-v1` JSON with the local PID, hostname, stamped build identity, target version, plan checksum, and ledger-snapshot checksum, but never the DSN or executable SQL;
- `apply-lock-status.json` — optional `go-metin2-migration-apply-lock-status-v1` output from inspecting an existing lock before any stale-lock decision;
- `apply-lock-aside.json` — optional `go-metin2-migration-apply-lock-aside-v1` output from confirmation-gated lab aside-rename when recovering a leftover lock;
- `apply-lock-aside-status.json` — optional `go-metin2-migration-apply-lock-aside-status-v1` output from re-validating a retained aside JSON without opening a database or renaming another lock — see [CLI apply-lock-aside-status](../plans/2026-09-05-cli-apply-lock-aside-status-contract-freeze.md);
- `advisory-lock-probe.json` — optional `go-metin2-migration-advisory-lock-probe-v1` output from the disabled-by-default read-only Postgres `pg_locks` probe (`probe=postgres_pg_locks_v1`); retain it only when the operator explicitly passed `--driver postgres` and `--i-confirm-read-only-advisory-probe`. Other engines fail closed before open. It never replaces `apply-lock-aside.json` and never proves the live lock file is free — see [lab stale-lock recovery](lab-stale-lock-recovery.md);
- `migration-apply-audit.json` — exclusive metadata-only audit output written after a successful non-empty apply;
- `apply-audit-status.json` — optional `go-metin2-migration-apply-audit-status-v1` output from re-validating a retained apply audit during release evidence review or incident triage;
- deployment-specific DB backup evidence, kept outside this repo (host-local engine dump + restoreability proof; never the DSN, never executable SQL).

`apply-preflight.json` reports both:

- `ledger_snapshot_sha256` — checksum over the exact offline ledger snapshot bytes;
- `plan_sha256` — checksum over the exact reviewed dry-run plan bytes.

Those two checksums let an operator correlate the preflight with the plan artifact and the later apply audit without storing executable SQL or DSNs in the audit trail. `migration-apply-audit.json` records `plan_sha256` for the exact plan applied, `ledger_snapshot_sha256` for the exact ledger snapshot supplied to `apply`, and `confirmed_plan_sha256` when the run used `--plan-sha256`, `--plan-artifact`, or `--apply-preflight`.

## Production DB configuration, backup, and rollback policy

This is the production-ops policy for an operator-managed `database/sql` apply target beside already-owned CLI `apply` and linked-driver discovery. It is **not** a live FileStore-to-SQL cutover of gamed stores, a stock engine choice, remote admin, or token auth.

### Configuration

1. Stock `gamed` / `authd` / `metin2-migrate` keep `drivers: []`. Prove the applying binary with `metin2-migrate drivers --require-empty-stock-release` (stock release) or `metin2-migrate drivers --require-driver "$DRIVER"` (deliberately linked lab/harness binary) **before** expanding `DSN`. Combining those flags is usage. See [CLI sql-drivers](../plans/2026-09-07-cli-sql-drivers-contract-freeze.md).
2. Daemon read-only preflight stays optional: both `METIN2_DB_DRIVER` / `METIN2_GAMED_DB_DRIVER` and `METIN2_DB_DSN` / `METIN2_GAMED_DB_DSN` empty disables it; both set enables ledger-status reads; partial values fail startup. `/local/runtime-config` reports `database.configured`, `database.driver`, and `database.dsn_configured` only — never the DSN value.
   Library or daemon wiring may explicitly own one `internal/ops.MigrationStatusPool` for repeated read-only status requests. The pool is disabled when its DSN is empty, requires caller-supplied bounded connection limits when enabled, and must be closed by its owner. It never pings or applies migrations during construction, registers no driver, and is not a live-store SQL cutover.
3. Mutating apply/rollback stays CLI-only through `metin2-migrate apply`. Do not invent `/local/db/migrations/apply`, daemon startup auto-migration, or remote admin.
4. Export `DRIVER` and `DSN` in the operator shell for the printed DB-touching commands. Never commit them, never paste them into `/var/metin2/{backups,migration-runs,exports}` trees, tickets, notes, or git. Printed printers never embed a DSN.
5. Lab SQL stays `//go:build sqlite_harness` (`sqlite` via `modernc.org/sqlite`). Choosing MySQL / Postgres / SQLite as a later stock default is a new ticket and must not rewrite this policy in place.

### Backup (before mutate)

`apply-preflight` proves the reviewed ledger snapshot, target, and plan still match. It is **not** a database backup.

Before `apply` (forward or `--allow-rollback`):

1. Take a host-local engine dump of the target with that engine's own tooling (for example `sqlite3 "$FILE" ".backup '$DUMP'"` on a harness file, or the operator's MySQL/Postgres dump once a later ticket links that engine). Keep the dump **beside** `/var/metin2/migration-runs/`, never inside this repository.
2. Prove restoreability on a scratch copy of that dump **before** mutating the live target. A dump that has never been restored is not a backup.
3. Record only metadata in `$RUN/notes.md`: dump path on the host, engine name (not DSN), UTC stamp, and binary `commit`. Do not paste credentials or SQL.
4. Validate FileStores that matter to the window (`/local/*/validate` and `/local/*/backup/validate` when using a store backup). Combined JSON-store preservation uses [file-store backup/restore drill](file-store-backup-restore-drill.md); that drill does not dump SQL.
5. Stop if restoreability is unproven, the linked-driver gate fails, or FileStore validation fails. Do not treat `apply-preflight` / `ledger-snapshot-status` as substitutes.

### Rollback

Preferred rollback is **restore the proven dump**, then take a fresh `ledger-snapshot` and re-plan. Schema-down `apply --allow-rollback` is a catalog walk, not a data restore: it cannot recover rows lost to a failed import or a dropped table.

1. Restore the dump onto the target (or a replacement file/volume) using the engine's own tooling. Keep gamed FileStores on their FileStore restore path; do not silently switch live rematerialize to SQL.
2. Export a new `ledger-snapshot.json` from the restored target and re-run catalog / plan / preflight against the restored ledger.
3. Schema-down `--allow-rollback` is allowed only after step 1 is proven, with an explicit non-`latest` `--target-version`, reviewed plan confirmation, and `--allow-rollback` on both preflight and apply.
4. Rollback to zero drops `schema_migrations`. Treat it as a destructive drill unless the dump restore in step 1 is already proven.
5. If the database reports an unknown or drifted ledger row, do not edit `schema_migrations` by hand. Compare `migration-catalog.json`, the deployed binary, and the dump. Restore the dump rather than rewriting ledger rows.
6. Failed `apply` rolls back the SQL **transaction** when the engine supports it. That is not a substitute for the dump. Keep stderr, the original ledger snapshot, the failed plan, and the failed preflight.

## Forward apply workflow

From a clean checkout of the release you intend to run:

Optionally print a path-aware retention script that creates the lab
`/var/metin2/migration-runs/YYYYMMDDTHHMMSSZ-<commit12>/` tree documented in
[lab deployment topology](lab-deployment-topology.md):

```bash
metin2-migrate version \
  | metin2-migrate migration-run-retention --build-info - \
  > migration-run-retention.sh
```

The printer never opens a database, never embeds a DSN, and never executes
apply itself. Hermetic `/bin/sh` proofs cover forward apply-to-tip, rollback-to-zero, and intermediate targets empty→`7` / tip→`8` under `go test -tags=sqlite_harness ./internal/migratecli -run MigrationRunRetentionSQLite` — see [hermetic migration-run-retention SQLite apply](../plans/2026-08-28-hermetic-migration-run-retention-sqlite-apply.md) and [intermediate-target twin](../plans/2026-08-28-hermetic-migration-run-retention-intermediate-target-sqlite.md). It retains both-daemon build-info, optional
`/var/log/metin2/{gamed,authd}.log` copies when present (`--gamed-log-path` /
`--authd-log-path`; missing files stay non-fatal), runtime-config, persistence
status before/after mutation plus matching ungated `persistence-status-status`
companions (`persistence-status-before-status.json` /
`persistence-status-after-status.json`; no `--require-ok` / `--require-drained` /
`--require-no-crash-temps` on those redirects), and a `notes.md` stub beside the
migration metadata artifacts. See [CLI migration-run-retention persistence-status-status](../plans/2026-09-07-cli-migration-run-retention-persistence-status-status-contract-freeze.md).
Printed scripts also emit gated `status-status` companions immediately after
those post-apply / post-rollback retains (`post-apply-status-status.json` /
`post-rollback-status-status.json` with `--require-up-to-date` and
`--require-matches-embedded-latest`). `$RUN/daemon-migrations-status.json`
stays ungated. The hermetic SQLite curl stub now emits a valid empty-ledger
Plan for that optional retain so operators can later inspect it by hand.
See
[CLI status-status](../plans/2026-09-07-cli-status-status-contract-freeze.md).
The printed script requires `DRIVER`, then runs
`metin2-migrate drivers --require-driver "$DRIVER"` and retains its complete
envelope as `$RUN/sql-drivers.json` **before it expands or requires `DSN`**.
Only a successful linked-driver gate permits the later DSN requirement and
`ledger-snapshot` target open. This lets an unlinked binary/driver failure stop
without supplying target credentials; it does not curl `GET /local/db/drivers`
or emit `sql-drivers-status.json`. A failed driver-gate redirection can leave
an empty or incomplete `sql-drivers.json` in an otherwise partial `$RUN` tree;
the nonzero script exit is authoritative, and the operator must discard and
restart that tree after correcting the binary or driver selection.
See [CLI sql-drivers contract freeze](../plans/2026-09-07-cli-sql-drivers-contract-freeze.md).
Export `DRIVER` / `DSN` before running any printed
DB-touching commands, then retain the redirected artifacts under `$RUN`.

```bash
metin2-migrate catalog > migration-catalog.json
metin2-migrate catalog-status \
  --catalog migration-catalog.json \
  --require-matches-embedded \
  > migration-catalog-status.json
metin2-migrate drivers \
  --require-driver <database/sql-driver> \
  > sql-drivers.json
metin2-migrate ledger-snapshot \
  --driver <database/sql-driver> \
  --dsn <dsn> \
  > ledger-snapshot.json
metin2-migrate ledger-snapshot-status \
  --ledger-snapshot ledger-snapshot.json \
  > ledger-snapshot-status.json
metin2-migrate plan-artifact \
  --ledger-snapshot ledger-snapshot.json \
  --target-version latest \
  > migration-plan-artifact.json
metin2-migrate plan-artifact-status \
  --plan-artifact migration-plan-artifact.json \
  > plan-artifact-status.json
metin2-migrate apply-preflight \
  --ledger-snapshot ledger-snapshot.json \
  --target-version latest \
  --plan-artifact migration-plan-artifact.json \
  > apply-preflight.json
metin2-migrate apply-preflight-status \
  --apply-preflight apply-preflight.json \
  > apply-preflight-status.json
```

Before applying, follow [Production DB configuration, backup, and rollback policy](#production-db-configuration-backup-and-rollback-policy): retain a host-local engine dump outside this repo, prove restoreability on a scratch copy, then validate FileStores. `apply-preflight` is not that dump. For this bootstrap server, also validate any file-backed stores that matter to the deployment before running DB migrations:

- account snapshots (`/local/account-store/validate`, `/local/account-store/backup/validate` when using a store backup);
- login-ticket snapshots (`/local/login-tickets/validate`, `/local/login-tickets/backup/validate` when using a store backup);
- item-template snapshots (`/local/item-templates/validate`, `/local/item-templates/backup/validate` when using a store backup);
- interaction definitions (`/local/interaction-store/validate`, `/local/interaction-store/backup/validate` when using a store backup);
- static actors (`/local/static-actor-store/validate`, `/local/static-actors/backup/validate` when using a store backup);
- quest state (`/local/quest-state/validate`, `/local/quest-state/backup/validate` when using a store backup);
- pending ground item/gold handles (`/local/ground-item-store/validate`, `/local/ground-item-store/backup/validate` when using a store backup);
- durable safebox cells + warehouse gold (`/local/safebox-store/validate`, `/local/safebox-store/backup/validate` when using a store backup; tip `0015_character_safebox_money`).

When the window needs a combined multi-store file backup or a drained-session restore drill across the manifested JSON stores (accounts, login tickets, item templates, interactions, static actors, quest state, ground items, safebox, plus cube recipes when that drill surface is in use), follow the detailed [file-store backup/restore drill](file-store-backup-restore-drill.md) instead of improvising per-store ordering. That drill does not replace the host-local SQL dump.

Then run the mutating apply with an exclusive local lock and audit file:

```bash
metin2-migrate apply \
  --driver <database/sql-driver> \
  --dsn <dsn> \
  --ledger-snapshot ledger-snapshot.json \
  --target-version latest \
  --apply-preflight apply-preflight.json \
  --lock-file migration-apply.lock \
  --audit-file migration-apply-audit.json
```

After success:

1. confirm the lock file was removed;
2. retain `migration-apply-audit.json` with the release artifacts;
3. optionally re-validate the retained audit with `metin2-migrate apply-audit-status --audit-file migration-apply-audit.json > apply-audit-status.json`;
4. run `metin2-migrate status --driver <driver> --dsn <dsn> --target-version latest` and confirm `up_to_date: true`;
5. if a daemon is running against that target, confirm `GET /local/db/migrations/status` reports the same metadata-only boundary.

## Rollback drill workflow

Rollback/down plans require an explicit direction acknowledgement and reviewed-plan confirmation. Optionally print a path-aware retention script for the same lab `/var/metin2/migration-runs/YYYYMMDDTHHMMSSZ-<commit12>/` tree with rollback artifact names:

```bash
metin2-migrate version \
  | metin2-migrate migration-run-retention \
      --build-info - \
      --target-version <rollback-version> \
      --allow-rollback \
  > migration-rollback-run-retention.sh
```

`--allow-rollback` requires an explicit non-`latest` `--target-version`. When `--lock-file` is omitted the printed default becomes `migration-rollback.lock`. The printer still retains both-daemon build-info, optional `/var/log/metin2/{gamed,authd}.log` copies when present, runtime-config, persistence status before/after mutation, and a `notes.md` stub beside the rollback metadata artifacts. It never opens a database, never embeds a DSN, and never executes rollback itself.

Preview first:

```bash
metin2-migrate ledger-snapshot \
  --driver <database/sql-driver> \
  --dsn <dsn> \
  > ledger-snapshot.json
metin2-migrate ledger-snapshot-status \
  --ledger-snapshot ledger-snapshot.json \
  > ledger-snapshot-status.json
metin2-migrate plan-artifact \
  --ledger-snapshot ledger-snapshot.json \
  --target-version <rollback-version> \
  > rollback-plan-artifact.json
metin2-migrate plan-artifact-status \
  --plan-artifact rollback-plan-artifact.json \
  > rollback-plan-artifact-status.json
metin2-migrate apply-preflight \
  --ledger-snapshot ledger-snapshot.json \
  --target-version <rollback-version> \
  --plan-artifact rollback-plan-artifact.json \
  --allow-rollback \
  > rollback-apply-preflight.json
metin2-migrate apply-preflight-status \
  --apply-preflight rollback-apply-preflight.json \
  > rollback-apply-preflight-status.json
```

Only after the host-local dump restoreability is proven (preferred: restore that dump first), execute schema-down rollback:

```bash
metin2-migrate apply \
  --driver <database/sql-driver> \
  --dsn <dsn> \
  --ledger-snapshot ledger-snapshot.json \
  --target-version <rollback-version> \
  --apply-preflight rollback-apply-preflight.json \
  --allow-rollback \
  --lock-file migration-rollback.lock \
  --audit-file migration-rollback-audit.json
```

Rollback to zero is allowed by the current primitive, but it drops the `schema_migrations` ledger. Treat it as a destructive drill unless the host-local dump restore in the policy above is already proven. Schema-down is not a data restore.

## Failure handling

- If `ledger-snapshot`, `ledger-snapshot-status`, `status`, or daemon-local migration status fails, stop before planning and inspect the configured driver/DSN and `schema_migrations` metadata. A missing `schema_migrations` relation (first-time target or after rollback-to-zero) is treated as an empty applied ledger by `ledger-snapshot` / `status` so operators can plan from version zero without hand-editing the runbook script; other query failures stay fail-closed. `ledger-snapshot-status` is read-only: it validates the non-symlink regular offline ledger snapshot shape, returns `present: false` for an absent path, verifies catalog name/checksum consistency, reports the exact snapshot checksum plus catalog-relative current/latest status, and never opens the DB target, reserves lock/audit files, or exposes executable SQL / DSNs.
- If `plan-artifact`, `plan-artifact-status`, `apply-preflight`, or `apply-preflight-status` fails, do not run `apply`; regenerate or re-review the ledger snapshot, plan, and preflight artifact. `plan-artifact-status` is read-only: it validates the non-symlink regular plan artifact shape, returns `present: false` for an absent path, verifies the embedded plan checksum and contiguous pending-step sequence, and never opens the DB target, reserves lock/audit files, or exposes executable SQL / DSNs. `apply-preflight-status` is also read-only: it validates the non-symlink regular preflight artifact shape, returns `present: false` for an absent path, verifies the preflight plan checksum plus target/plan endpoint consistency, and never opens the DB target, reserves lock/audit files, deletes the preflight artifact, or exposes executable SQL / DSNs. Passing `apply --apply-preflight <path>` revalidates the retained preflight and requires its ledger checksum, resolved target, plan checksum, and embedded plan to match the supplied `apply` ledger snapshot and target before any database open; prefer that handoff when a migration window retains `apply-preflight.json` as the reviewed final pre-mutation evidence.
- If `--lock-file` already exists, assume another operator or interrupted run owns the migration window. Do not delete it blindly; first run `metin2-migrate apply-lock-status --lock-file <path> > apply-lock-status.json`, then inspect process ownership, the metadata-only lock JSON (`pid`, `hostname`, `build_version`, `build_commit`, `build_date`, `target_version`, `plan_sha256`, `ledger_snapshot_sha256`), retained preflight/audit artifacts, and deployment notes. The status helper is read-only: it validates the non-symlink regular lock file shape, returns `present: false` for an absent path, and never removes the lock, opens the DB target, or exposes the DSN / executable SQL. When the lock is present, status also reports advisory local holder liveness as `holder_pid_alive` / `holder_pid_check=local_signal_0` (signal-0 existence probe against `lock.pid`), advisory hostname locality as `holder_hostname_local` / `holder_hostname_check=local_os_hostname` (exact trimmed compare of `lock.hostname` to the inspecting host's `os.Hostname()`), advisory build-identity match as `holder_build_matches` / `holder_build_check=local_buildinfo_current` (exact trimmed compare of stamped `build_version` / `build_commit` / `build_date` to `buildinfo.Current()` on the inspecting binary), advisory wall-clock age as `lock_age_seconds` / `lock_age_check=local_wall_clock` (non-negative whole-second floor of age since `lock.created_at`; future-dated locks clamp to `0`), and advisory lab recovery triage as `manual_clear_candidate` / `manual_clear_check=lab_stale_lock_policy_v1` (`true` only when PID is absent, hostname is local, build identity matches, and age is at least 3600 seconds). Treat `holder_pid_alive=false`, `holder_hostname_local=false`, `holder_build_matches=false`, a large `lock_age_seconds`, or `manual_clear_candidate=true` as triage evidence only — PID reuse, container namespaces, copied lock files, unstamped `dev` binaries, clock skew, and cross-host leftover locks still require operator judgment, and the helper never auto-deletes the lock. On the single-host lab topology, follow [lab stale-lock recovery](lab-stale-lock-recovery.md) for the confirmation-gated `metin2-migrate apply-lock-aside --lock-file <path> --i-confirm-lab-aside-rename` recovery steps after a true candidate (or the documented manual `mv` fallback).
- If a retained `migration-apply-audit.json` must be checked later, run `metin2-migrate apply-audit-status --audit-file <path> > apply-audit-status.json` before trusting it in release evidence. The helper is read-only: it validates the non-symlink regular audit file shape, returns `present: false` for an absent path, verifies metadata/result/checksum consistency, and never removes the audit, opens the DB target, or exposes the DSN / executable SQL.
- If `apply` fails after reserving the lock or audit path, the CLI attempts to remove the reserved lock/audit files and roll back the SQL transaction. Keep stderr, the original ledger snapshot, the failed plan artifact, and the failed apply-preflight artifact for diagnosis.
- If the database reports an unknown or drifted ledger row, do not edit `schema_migrations` by hand. Compare `migration-catalog.json`, the deployed binary version, and the target database backup.

## Anti-goals

Do not use this runbook to justify:

- daemon-local `/local/db/migrations/apply` or rollback endpoints;
- daemon startup auto-migration;
- committing DSNs or secrets to git;
- DB-backed runtime claims for account, character, item, quest, content, login-ticket, or world state;
- stale-lock or stale-audit auto-removal without following [lab stale-lock recovery](lab-stale-lock-recovery.md) on the single-host lab topology (and never from the CLI/daemons themselves);
- treating `apply-lock-status` or `manual_clear_candidate=true` as authorization to delete an existing lock; status is inspection-only, and lab recovery uses confirmation-gated `apply-lock-aside` (aside-rename, never `rm`) after operator judgment.
- treating a retained `apply-lock-aside.json` as proof that a live lock path is currently free or that a database is migrated; `apply-lock-aside-status` validates a retained aside artifact only — see [CLI apply-lock-aside-status](../plans/2026-09-05-cli-apply-lock-aside-status-contract-freeze.md).
- running `advisory-lock-probe` without `--i-confirm-read-only-advisory-probe`, passing a non-`postgres` driver, or treating `held: false` as permission to rename, `rm`, or unlock a live lock. The probe only reads Postgres `pg_locks`, is disabled by default, fails closed for other engines, and does not select a stock production driver.
- treating `apply-audit-status` as proof that a database is currently migrated; it validates a retained metadata artifact only.
- treating `ledger-snapshot-status` as proof that a live database still matches the retained snapshot; it validates a retained offline artifact against the embedded catalog only.
- treating `catalog-status` as proof that a live database is migrated; it validates a retained catalog JSON against the inspecting binary only.
- treating `apply --apply-preflight` as a substitute for the host-local engine dump, dump restoreability proof, FileStore backup validation, or transaction-local ledger verification;
- treating schema-down `--allow-rollback` as a substitute for restoring the proven dump;
- a silent FileStore-to-SQL cutover of live gamed stores;
- remote admin, token auth, or committing DSNs / secrets to git.

## Related: quarantined export SQL import

For `cube-recipe-state`, use `import-export` explicitly only after applying 0031
and arranging an appropriate linked driver and backup. It accepts a bounded raw
or quarantined export, inserts transactionally by default, and returns
metadata only. With both `--i-confirm-sql-import` and
`--i-confirm-scoped-replace`, it transactionally replaces only the quarantined
NPC scope, including a scoped NPC explicitly supplied without rows (a wipe).
An empty scope changes nothing; unlisted NPCs remain untouched. Offline
`import-export-status --kind cube-recipe-state --import-result <path>` validates
and reports the retained metadata, including `replaced` when true; it does not
open a database. Tree and drill do not support this kind; there is no automatic
FileStore import or daemon cutover.

After schema migrations are applied, operators can backfill retained migration-shaped exports with `metin2-migrate import-export --kind <kind> --export <path> --driver <driver> --dsn <dsn> --i-confirm-sql-import`. This reuses the programmatic `Import*` seams (insert-only by default; no silent upsert) and still does not register a stock production driver. The following shared kinds also accept opt-in `--i-confirm-scoped-replace` to delete-then-insert only that export's scope inside one transaction: tip-`0002` `account-character-roster`, tip-`0003` `character-item-state`, tip-`0004` `character-quest-state`, tip-`0011` `character-point-state`, tip-`0015` `character-safebox-state`, tip-`0023` `character-myshop-unit-prices`, tip-`0010` `bootstrap-ground-item-state`, tip-`0009` `item-template-state`, tip-`0013` `static-actor-content-state`, and tip-`0007` `auth-login-ticket-handoff`. See the matching GREEN plans under `docs/plans/2026-08-31` through `2026-09-03` and [CLI import-export](../plans/2026-08-27-cli-import-export.md).

For a retained `export-quarantine-drill` tree, the printer keeps gated `$BASE/export-tree-status.json` plus `$BASE/export-tree-status-status.json` after the last `quarantine-export` line (`--require-quarantine-complete` only) so operators can fail closed before this import walk — see [CLI export-quarantine-drill export-tree-status contract freeze](../plans/2026-09-08-cli-export-quarantine-drill-export-tree-status-contract-freeze.md). Then print the reviewable import walk without embedding a DSN via:

```bash
export METIN2_IMPORT_DSN='<operator-supplied-dsn>'
metin2-migrate import-export-drill \
  --export-tree /var/metin2/exports/YYYYMMDDTHHMMSSZ-<commit12> \
  --driver <database/sql-driver> \
  --i-confirm-print-sql-import-drill \
  [--i-confirm-print-scoped-replace] \
  [--i-confirm-print-two-phase-wipe-roster-reimport]
```

The printer never executes the imports, never opens a database, and never embeds the DSN value; each printed `import-export` line still requires `--i-confirm-sql-import` at execution time. Before expanding the named DSN environment variable or walking the retained tree, the generated `set -eu` script runs `metin2-migrate drivers --require-driver "$DRIVER" > /dev/null`. That checks the exact importing CLI binary and stops an unlinked driver before target credentials or export-tree writes; it is not a retained driver artifact and does not prove target health. Default output stays insert-only; pass `--i-confirm-print-scoped-replace` to print `--i-confirm-scoped-replace` on every tip-kind line for lab re-backfill after tip rebuild — see [import-export-drill driver preflight](../plans/2026-09-08-cli-import-export-drill-driver-preflight-contract-freeze.md) and [import-export-drill opt-in scoped-replace printer](../plans/2026-09-03-import-export-drill-opt-in-scoped-replace.md). For seeded tip-`0002` inclusive re-backfill, pass `--i-confirm-print-two-phase-wipe-roster-reimport` instead so the printed script synthesizes wipe-scope exports, inspects each retained `wipe-quarantine.json` with `synthesize-wipe-export-status`, wipes character-FK tip kinds, replaces tip-`0002` roster, then reimports every non-roster tip kind; every printer mode also retains before/after `export-tree-status` snapshots beside the tree plus matching ungated/gated `export-tree-status-status` redirects (before stays ungated; after requires quarantine+import-result artifact completeness plus import-result outcomes-complete, and two-phase after also requires all-replaced plus two-phase wipe + wipe-import completeness plus wipe-import outcome completeness and wipe-import all-replaced) — see [import-export-drill two-phase wipe→roster→reimport](../plans/2026-09-03-import-export-drill-two-phase-wipe-roster-reimport.md), [CLI synthesize wipe-export status](../plans/2026-09-03-cli-synthesize-wipe-export-status.md), [CLI export-tree status](../plans/2026-09-04-cli-export-tree-status.md) / [import-result completeness aggregates](../plans/2026-09-04-cli-export-tree-status-import-result-completeness.md), [cutover-artifact gate](../plans/2026-09-04-cli-export-tree-status-cutover-artifact-gate-contract-freeze.md), [import-outcome aggregates](../plans/2026-09-04-cli-export-tree-status-import-outcome-aggregates-contract-freeze.md), [import-outcome require-gate](../plans/2026-09-04-cli-export-tree-status-import-outcome-require-gate-contract-freeze.md), [wipe-import outcome aggregates](../plans/2026-09-05-cli-export-tree-status-wipe-import-outcome-aggregates-contract-freeze.md), [wipe-import outcome require-gate](../plans/2026-09-05-cli-export-tree-status-wipe-import-outcome-require-gate-contract-freeze.md), and [export-tree-status-status](../plans/2026-09-05-cli-export-tree-status-status-contract-freeze.md). The tree-owned print-only helper under `contrib/lab-retention-gc/` can optionally dump the same script as `import-export-drill.sh` when `METIN2_IMPORT_EXPORT_TREE` and `METIN2_IMPORT_DRIVER` are set, forwards the scoped-replace opt-in only when `METIN2_IMPORT_PRINT_SCOPED_REPLACE=YES`, and forwards the two-phase opt-in only when `METIN2_IMPORT_PRINT_TWO_PHASE_WIPE_ROSTER=YES` — see [contrib import-export drill print helper](../plans/2026-08-27-contrib-import-export-drill-print-helper.md) and [lab retention / GC print-only unit samples](lab-retention-gc-unit-samples.md). Hermetic `/bin/sh` execution against build-tagged SQLite is owned by [hermetic import-export drill SQLite execution proof](../plans/2026-08-27-hermetic-import-export-drill-sqlite-execution-proof.md), including the seeded non-empty retained-tree twin in [hermetic import-export drill SQLite seeded tree](../plans/2026-08-27-hermetic-import-export-drill-sqlite-seeded-tree.md), the opt-in scoped-replace twin in [hermetic import-export-drill opt-in scoped-replace SQLite](../plans/2026-09-03-hermetic-import-export-drill-opt-in-scoped-replace-sqlite.md) (empty-tree full replace + seeded omit-roster re-backfill; FK-safe print order puts tip-`0002` last), and the two-phase wipe→roster→reimport twin owned by this plan's hermetic proof (tip-`0003`+`0027` / tip-`0015`+`0028` / tip-`0010`+`0029` attributes already seeded — see [ops docs tip sync after catalog tips 0027/0028/0029](../plans/2026-08-31-ops-docs-0027-0028-0029-attributes-tip-sync.md) and [seeded ground-item instance-attributes tip sync](../plans/2026-08-31-seeded-ground-item-instance-attributes-import-export-drill.md)). See also [CLI import-export](../plans/2026-08-27-cli-import-export.md).
