# Character Deletion in Select

This document freezes the first minimal `CHARACTER_DELETE` slice on the selection surface.

The goal of this slice is narrow:
- accept `CHARACTER_DELETE` in `SELECT`
- delete one populated character slot deterministically
- emit a success frame that carries the cleared account slot index
- emit a minimal header-only failure frame when deletion is rejected
- persist the empty slot across fresh auth/game sessions

## Covered packets

- `CHARACTER_DELETE`
- `PLAYER_DELETE_SUCCESS`
- `PLAYER_DELETE_FAILURE`

## Envelope

All packets in this document use the project-wide CG/GC frame envelope:

- `header` — `uint16`, little-endian
- `length` — `uint16`, little-endian, total frame size including the 4-byte envelope
- `payload` — packet-specific bytes

See `frame-layout.md` for the envelope contract.

## `CHARACTER_DELETE`

Direction:
- client -> server

Header:
- `0x0202`

Payload layout:
- `index` — `uint8`
- `private_code` — fixed `8` bytes

Frame length:
- `13` bytes total (`4 + 1 + 8`)

String rules:
- the field is fixed-width
- the current slice expects a NUL-terminated code inside the 8-byte field
- effective maximum string length is `7` bytes in practice for this first implementation

## `PLAYER_DELETE_SUCCESS`

Direction:
- server -> client

Header:
- `0x020E`

Payload layout:
- `account_index` — `uint8`

Frame length:
- `5` bytes total (`4 + 1`)

## `PLAYER_DELETE_FAILURE`

Direction:
- server -> client

Header:
- `0x020F`

Payload layout:
- none

Frame length:
- `4` bytes total

Notes:
- the client family historically associates `0x020F` with a wrong-social-id delete failure path
- this project-owned minimal slice uses it as a generic header-only delete rejection placeholder
- stricter delete-policy semantics can be layered later without changing the success path

## Working flow

The current server-owned behavior is:

1. the session is already in `SELECT`
2. the client sends `CHARACTER_DELETE`
3. the server validates that the slot exists and is populated
4. the server rejects an empty private-code string in the first minimal implementation
5. on success, the server clears the slot and persists the updated account snapshot
6. the server emits `PLAYER_DELETE_SUCCESS(account_index)` and stays in `SELECT`
7. on rejection, the server emits `PLAYER_DELETE_FAILURE` and stays in `SELECT`

## Durable state removal

A successful delete also removes the durable per-character state that the deleted character owned, so a character created later in the same slot never inherits it. This is a server-side persistence rule only: no packet layout, header or length changes.

With an account store that can list accounts, character ids and vids are allocated above the highest ones held by existing characters across listed accounts; a deleted highest value may be handed out again. A store without listing falls back to the account roster and cannot guarantee uniqueness across accounts. Warehouse and mall rows are keyed by `login + character id`, and quest flags are keyed by character name. All three therefore have to be removed with the character.

On a successful delete the server removes, for the deleted character only:
- the durable warehouse row for `login + character id`: its cells, its password and its warehouse gold
- the durable mall cells for `login + character id`, and the in-memory mall seed for the same key
- every durable quest flag whose character name is the deleted character's name (exact name match)

Quest flags have no character id: they are keyed by character name only, so an identically named character on another account shares them. This slice keeps that keying and removes by the deleted character's exact name.

Rules:
- the removal runs after the slot, code and populated-slot checks and before the cleared account snapshot is saved; if any removal fails, the stores already changed are restored and the server answers `PLAYER_DELETE_FAILURE`; if the account snapshot cannot be saved, all removed state is restored the same way and the server answers `PLAYER_DELETE_FAILURE`; in both cases the server stays in `SELECT` and the slot stays populated
- a store that holds nothing for the deleted character is not rewritten and is not created
- other slots of the account, other accounts and other character names keep their warehouse, mall and quest state untouched
- a rejected delete (empty or unknown slot, empty private code) touches no durable state at all
- a character created afterwards in the freed slot, with the same name or another one, starts with an empty warehouse, an empty mall and no quest flags, also after the stores are reloaded from their files
- the freed slot may be created again; when the deleted character held the highest id of the store, the next create may receive that id again, and this slice does not change the packets or the id allocation rule above

## Concurrent selection sessions

Within one runtime, creation and deletion serialize against each other. Before a
stored-account delete purges or saves anything, the server reloads the account
and compares the populated slot the session saw with the current slot by id,
vid and exact name. An empty, different or unreadable current slot is rejected
without writes. A valid delete uses the current roster, preserving other slots;
the session adopts it only on success. A runtime without an account store keeps
its existing session-local behavior. This does not serialize other mutations or
separate processes, and does not change rollback or packet behavior.

## Scope

This slice freezes:
- the delete request layout
- the success response layout
- the minimal failure response layout
- persistence of the cleared slot
- removal of the deleted character's durable warehouse, mall and quest state

It does not yet freeze:
- real social-id validation
- any rename/change-name interaction after delete
- account-wide safety policies beyond the minimal populated-slot check
