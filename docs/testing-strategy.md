# Testing strategy

This project uses tests to freeze compatibility behavior, not just to catch accidental regressions.

## Principles

1. Protocol behavior is part of the public contract.
2. Every code change starts with a failing test.
3. Tests should describe externally visible behavior whenever possible.
4. Captured fixtures and golden data must be owned by this project.
5. Manual testing complements the suite; it never replaces it.

## Test layers

## 1. Golden packet tests

Use golden tests when the exact bytes matter.

Typical use cases:
- frame envelope encoding and decoding
- control packets
- login and selection packets
- main-character bootstrap packets
- movement packets
- inventory/equipment bootstrap packets frozen by `internal/proto/item` golden tests

Golden tests answer:
- “does this packet match the expected wire format exactly?”

Store project-owned fixtures under package-local `testdata/` directories unless a shared cross-package fixture set is explicitly needed.
Current protocol fixtures live beside their codec packages (for example `internal/proto/item/testdata/`).

## 2. Unit tests

Use unit tests for:
- frame parsers
- packet validators
- state transitions
- config loaders
- repositories and data mappers
- helper functions used by the protocol layer

Persistence unit tests should prove both accepted round trips and fail-closed rejection of malformed durable snapshots. For account snapshots that means testing invalid item payloads, out-of-range carried slots, duplicate equipped-slot claims, malformed quickslot tuples, duplicate quickslot positions, unknown top-level fields, trailing JSON values, symlinked committed snapshot files, duplicate non-zero character identities, reusable all-zero empty character slots, and zero-ID slots with leftover non-empty state as durable-data contracts. Login-ticket tests should cover one-shot handoff integrity as well as payload validation: issuing a ticket must not overwrite a ticket that becomes committed for the same login key after the preflight existence check, empty-login and zero-key tickets are rejected, committed ticket filenames must match the embedded login key, symlinked committed ticket files fail closed before JSON decode, malformed tickets must not be consumed/deleted, multiple empty select-screen slots must not look like duplicate character IDs, non-empty zero-ID slots must fail closed, successful consume should still sync the directory after removing the ticket, and dry-run validation should summarize pending tickets without consuming them while ignoring hidden crash-temp files and reporting the embedded select-screen character / empty-slot counts. Backup/restore tests should also prove the operator integrity boundary: restore preflight requires the deterministic backup manifest, verifies checksums/summary metadata before mutating a destination, rejects backup destinations equal to or nested under the active source store including symlink-resolved destinations, rejects restore destinations equal to or nested under the backup source including symlink-resolved destinations, rejects backup-entry symlinks, untracked non-temp files/directories, or crash-temp-shaped directories that are not named by the manifest, reports ignored crash-temp regular files in backup-validation summaries so operators can see residue before restore, and leaves backup/restore destinations empty on committed-copy/sync, missing-manifest, corrupt-manifest, symlink-entry, or closed-directory-coverage failures. When restore leaves a backup manifest in an active replacement store, normal validation and persistence-status tests should also fail closed if the manifest becomes malformed or stale against the current committed account/item-template snapshot bytes. Some runtime recovery tests still seed duplicate carried-slot or duplicate live-item-ID snapshots deliberately; keep those as narrow runtime-state tests instead of relaxing the durable stores.

Unit tests should be fast and deterministic.

The high-volume `internal/minimal` runtime harness disables package-level durable
sync for account, cube recipe, interaction, item, login ticket, quest state, and
static stores in `TestMain`, restoring each setting after `m.Run`. These tests
assert protocol/runtime behavior, not crash survival of temporary snapshots. This
test-only setting does not change production durability. Store package tests run
in separate test processes and retain their own durability coverage, including
`internal/cubestore`; individual store tests may disable sync when durability is
not under test. The complete integration suite, vet, independent review, and
public CI on the exact published head remain required.

## 3. End-to-end socket tests

Use E2E tests for behaviors that only make sense across the wire:
- connect
- handshake
- login
- character list
- create character
- select character
- enter game
- move

E2E tests answer:
- “does the server behave correctly as a networked system?”

The preferred test harness is a small Go test client that:
- opens a TCP connection
- writes raw frames or packet structs
- reads responses
- asserts bytes, fields, and phase transitions

## 4. Fuzz tests

Use fuzzing for:
- frame decoding
- packet decoding
- boundary checking
- malformed lengths
- truncated payloads

Fuzzing helps harden the server against malformed or hostile input early.

## 5. Manual validation

Manual validation is still required for milestone closures, especially when a real client is involved.

Manual validation should confirm:
- the target client connects
- the visible phase flow is correct
- the client does not hang or disconnect unexpectedly
- `pprof` and logs remain usable when the server is under interaction

The reusable manual checklist for current real-client coverage lives at:
- `docs/qa/manual-client-checklist.md`

Manual validation must be documented in commit messages, issue notes, or follow-up docs when it proves something important.

## Test-first rule

For code changes, the workflow is:

1. add or refine the spec
2. write the failing test
3. run the test and confirm it fails for the expected reason
4. implement the minimum code required
5. run the test again
6. run the broader suite

No production code should be added without a failing test first.

## Commands

Base suite:

```bash
go test ./... -count=1 -timeout=120s
```

Target a single package or pattern:

```bash
go test ./internal/ops
go test ./... -run TestName
```

Fuzzing example:

```bash
go test ./... -fuzz=Fuzz -run=^$
```

Coverage example:

```bash
go test ./... -cover
```

## Fixture policy

Fixtures in this repository must be project-owned artifacts.

Allowed fixture sources:
- packet captures produced in the lab
- byte sequences rewritten into project-owned files
- fixtures derived from current observed behavior and rewritten here in our own format

Not allowed:
- vendoring external client or server source trees into this repo
- pasting large legacy code fragments as “test helpers”
- storing proprietary assets that are not required for protocol validation

## Recommended first wave of tests

The first wave of protocol work should add tests in this order:

1. frame decoder golden tests
2. frame encoder golden tests
3. session phase transition tests
4. handshake E2E tests
5. login/auth E2E tests
6. character list E2E tests
7. create character E2E tests
8. select character E2E tests
9. enter game E2E tests
10. movement E2E tests

## Debugging tools during test work

Use:
- `dlv` for stepping through handlers and decoders
- `pprof` for memory, goroutine, blocking, and mutex analysis
- structured logs for packet-level debugging

If a test failure requires a long manual debugging session, add a regression test before changing the code.

## Documentation-only changes

Documentation-only changes do not need a failing automated test, but they still need validation:
- the document must match current repo reality
- commands must be runnable or clearly marked as future work
- links and file paths must exist after the change
