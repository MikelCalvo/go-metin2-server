# PvE vertical authored cube-recipe FileStore — 2026-09-08

## Offline import-result status contract

`import-export-status` accepts insert-only `cube-recipe-state` 0031 metadata:
all fields are required, with unique JSON keys, exact migration identity,
nonnegative counts and sorted unique positive NPC identifiers. NPC rows cannot
exceed the declared scope; recipes need NPC rows and materials need recipes.
Alternative rows require a nonempty base and another nonempty alternative;
for a single recipe their count must exceed the base material count. Scope-only
NPCs are valid. Replace results are outside this slice. Status reads at most 128 KiB
from a regular file, without following symlinks in any path component; missing
paths remain absent. Errors must not expose paths, payloads, SQL or DSNs. It
returns metadata and the SHA-256 of exact file bytes, never touches SQL or live
stores, and does not attest tree completeness or integrate a drill.

## Objective

Close the remaining honesty gap after
`TestPveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn` already
rebuilds a fresh `gamed` runtime from persisted static-actor / interaction /
item-template / quest-state FileStores: authored `cube_recipes` still lived in
a hermetic MemoryStore, so daemon restart could only prove closed-window
silence plus the lab fallback.

This slice wires `config.Service.CubeRecipeStorePath` /
`METIN2_CUBE_RECIPE_STORE_PATH` / `METIN2_GAMED_CUBE_RECIPE_STORE_PATH` and
persists imported recipes through `cubestore.FileStore`. A later simulated
daemon restart against that same path rematerializes `cubeRecipesAuthored`
and `/cube r_info` `cube r_list 20022 1 27001,1` after a fresh CubeMaster
`INTERACT`.

## Contract frozen by this slice

1. `gamed` owns a dedicated file-backed cube-recipe parent
   (`go-metin2-server-cube-recipes/cube-recipes.json` by default; lab sample
   `/var/metin2/data/cube-recipes/cube-recipes.json`).
2. Importing portable `cube_recipes` Save()s the authored snapshot instead of
   keeping it in MemoryStore. Empty imports Save an empty snapshot so the next
   process does not keep stale rows.
3. Missing / empty FileStore snapshots still fall back to the in-memory lab
   bootstrap and mark `cubeRecipesAuthored = false`.
4. The composed PvE restart proof shares one explicit `CubeRecipeStorePath`
   across both runtimes, asserts `cubeRecipesAuthored`, and after the closed
   `/cube r_info` smoke reopens CubeMaster to emit the authored `r_list`.
5. `GET /local/runtime-config` reports `persistence.cube_recipe_store_path`.
   The backup-restore drill decoder accepts that optional field so unknown-field
   rejection cannot break retained runtime-config JSON, but it does **not** add
   `/local/cube-recipe*` backup/restore endpoints.

## What this is not yet

- cube-recipe backup / validate / restore ops endpoints
- `/cube make all`, injected-roll `1..99`, or authored `percent = 0`
- merchant sell-back of leftover cube materials
- binary cube headers / OR-materials

## SQL catalog companion (`0031_cube_recipe_state`)

The initial SQL catalog companion was schema-only beside the already-owned
`cubestore.FileStore`. FileStore remains the default live rematerialize / backup
path. That companion did not introduce extra `/local/cube-recipe*` backup
endpoints, CLI kinds, a stock production driver, remote admin, or secrets in git.
The later offline quarantine and import CLI contracts are described below.

Contract:

1. Embedded catalog adds `0031_cube_recipe_state` after
   `0030_bootstrap_ground_item_ownership_timer` (catalog tip moves to `31`).
2. `up` creates:
   - `cube_recipe_npcs` (`PRIMARY KEY (npc_vnum)`)
   - `cube_recipes` (`PRIMARY KEY (npc_vnum, position)`, FK to npcs)
   - `cube_recipe_materials` (`PRIMARY KEY (npc_vnum, recipe_position, material_position)`)
   - `cube_recipe_material_options` (`PRIMARY KEY (npc_vnum, recipe_position, option_index, material_position)`)
   with FileStore CHECKs: npc/reward/item vnum `1..4294967295`, counts
   `1..65535`, percent `0..100`, gold `0..9223372036854775807` (signed BIGINT).
3. `down` drops child tables before parents.
4. `cubestore` owns:
   - `ExportCubeRecipeState` / `FileStore.ExportCubeRecipeState`
   - `Validate` / `QuarantineCubeRecipeStateExport`
   - `ImportCubeRecipeState` (quarantine → require ledger `31` /
     `cube_recipe_state` → parameterized INSERT; opt-in scoped replace)
5. At that stage CLI kinds stayed the closed ten-kind set; later standalone
   cube quarantine and import are described below.
6. At this schema/import-only stage, upsert-by-default, stock production
   driver, DB-backed live cube loading, and extra `/local/cube-recipe*` backup
   routes remained deferred. The opt-in repository below is the later slice.

## Opt-in live SQL repository (after 0031)

`cubestore.SQLStore` implements the existing `Store` Load/Save interface with a
caller-supplied transaction executor. `SelectRematerializeStore(file, nil)` keeps
the stock FileStore; supplying a SQLStore opts one caller in explicitly (no daemon
cutover or driver/DSN selection). Load reads all four 0031 tables in a single
transaction, checks the 0031 ledger and quarantines the reconstructed export;
empty SQL tables yield an empty authored snapshot, not the lab fallback.
Malformed or sparse positions and invalid OR groups fail closed rather than
silently changing recipe order or crafting materials. Save validates the whole
snapshot, including signed BIGINT gold, before starting a transaction; it
replaces all four catalog tables children-first, including on empty saves, and
rolls back on insertion failure. This is whole-catalog replacement, not the
import primitive's per-NPC scoped replace. Back up the SQL target before
switching a caller to it; no automatic FileStore-to-SQL migration, extra local
backup route, stock production driver, or remote administration is added.

Proof: `go test ./internal/cubestore -count=1` and
`go test -tags=sqlite_harness ./internal/cubestore -count=1`.

## Offline quarantine CLI contract

`quarantine-export --kind cube-recipe-state --export <path|->` accepts the
0031 migration-shaped JSON, strictly decodes and quarantines it with cubestore,
and emits the canonical `summary`/`export` JSON. Input is bounded, UTF-8,
and a file must be regular and not a symlink. Missing collections, malformed
rows, sparse option indexes or material positions and invalid OR groups fail
closed. This is offline only: no SQL execution, driver, daemon mutation or
automatic migration. The shared ten-kind import, status, tree and drill sets
remain unchanged except for the explicit offline import described below.

## Offline cube import contract

`import-export --kind cube-recipe-state` accepts raw or quarantined 0031
exports with the same bounded input and contiguous-position quarantine rules.
It requires `--driver`, `--dsn`, `--i-confirm-sql-import` and an applied 0031
ledger. Insert-only is the default; duplicate keys roll back. Explicitly adding
`--i-confirm-scoped-replace` deletes children and parents only for the export's
quarantined NPC scope, then inserts canonical rows in the same transaction.
Unlisted NPCs remain untouched; an explicit scoped NPC without rows wipes that
NPC, while an empty scope changes nothing. Failures roll back the scope.
Success emits metadata only; failures must not expose recipe data, SQL or DSNs.
Import-result status, tree and drill sets stay closed; no daemon wiring,
production driver or automatic import is added.

## Verification

```bash
gofmt -w \
  internal/config/service.go \
  internal/config/service_test.go \
  internal/minimal/factory.go \
  internal/minimal/factory_test.go \
  internal/minimal/pve_vertical_authoring_test.go \
  internal/migratecli/backup_restore_drill.go \
  internal/migratecli/backup_restore_drill_test.go \
  internal/migratecli/contrib_lab_daemons_test.go
go test ./internal/config ./internal/migratecli ./internal/minimal -count=1 \
  -run 'Test(LoadServiceUsesBootstrapPersistenceDefaultsWhenEnvIsMissing|LoadServiceUsesGlobalBootstrapPersistenceOverrides|LoadServicePrefersServiceSpecificBootstrapPersistenceOverrides|ValidatePersistenceConfigAcceptsDistinctExplicitPaths|GameRuntimeConfigSnapshotReportsPersistenceStoreLocations|PveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn|RunBackupRestoreDrillAcceptsOptionalCubeRecipeStorePathWithoutBackupEndpoints|ContribLabDaemons)$'
gofmt -w \
  db/migrations/catalog_test.go \
  db/migrations/plan_test.go \
  internal/cubestore/migration_export.go \
  internal/cubestore/migration_export_quarantine.go \
  internal/cubestore/migration_export_test.go \
  internal/cubestore/cube_recipe_state_import.go \
  internal/cubestore/cube_recipe_state_import_sqlite_harness_test.go \
  internal/migratecli/quarantine_export.go \
  internal/migratecli/cube_recipe_state_kind_test.go \
  internal/minimal/factory_test.go \
  internal/minimal/gamed_migration_ops_test.go
go test ./db/migrations ./internal/cubestore ./internal/migratecli -count=1 \
  -run 'Test(BuiltInCatalogIsValid|CatalogSummaryUsesBuiltIn|PlanUpToLatestUsesBuiltIn|ExportCubeRecipeState|QuarantineCubeRecipeState|ImportCubeRecipeState|FileStoreExportCubeRecipeState|ExportQuarantineKindsRemainClosedWithoutCubeRecipeState|RunQuarantineExportRejectsCubeRecipeStateKind|RunImportExportRejectsCubeRecipeStateKind|RunImportExportStatusRejectsCubeRecipeStateKind)$'
go test ./internal/minimal -count=1 -timeout=360s \
  -run 'Test(GameRuntimeMigrationStatusPlansBuiltInCatalogWithoutExecutingSQL|GameRuntimeMigrationCatalogSummaryReturnsMetadataOnlyCatalog|RegisterGamedMigrationQuarantineExportOpsServesCatalogExportQuarantineAndDrivers)$'
go test -tags=sqlite_harness ./db/migrations ./internal/cubestore -count=1 \
  -run 'TestSQLiteHarness(AppliesCatalogAndReadsLedgerSnapshot|CubeRecipeStateImport)'
git diff --check
```
# Offline export-tree cube inspection contract

The inspector reports `cube_recipe_state` separately from the ten legacy kinds:
their counts, completeness and existing gates retain their exact meaning. A present
tree always reports the cube child and its quarantine, import-result, and retained
import-result-status presence; an absent child is not complete. The opt-in
`--require-cube-quarantine-complete` requires its quarantine and
`--require-cube-import-result-artifacts-complete` requires both import artifacts.
Both fail closed for absent trees and children. Cube is not a two-phase wipe kind.
Retained snapshots remain readable when the separate cube field is absent, but cube
gates fail in that case. Existing quarantine and import-status validation, including
identity, checksum and symlink rejection, applies; output contains metadata only.
