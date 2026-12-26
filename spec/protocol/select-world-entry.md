# Selection to world entry

This document freezes the minimal packet and phase choreography needed to move from the selection surface into the live world.

The goal of this slice is narrow:
- accept `CHARACTER_CREATE` in `SELECT`
- return `PLAYER_CREATE_SUCCESS` or `PLAYER_CREATE_FAILURE`
- accept `CHARACTER_DELETE` in `SELECT`
- return `PLAYER_DELETE_SUCCESS` or `PLAYER_DELETE_FAILURE`
- accept `EMPIRE` selection in `SELECT` when the account is empty
- accept `CHARACTER_SELECT`
- enter `LOADING`
- send the minimum bootstrap packets
- accept `ENTERGAME`
- transition into `GAME`
- hand off to the exact loading-to-game bootstrap burst owned by `loading-to-game-bootstrap-burst.md`

It does not yet freeze the broader long-term visible-world contract beyond that current bootstrap burst.

## Covered packets

- `CHARACTER_CREATE`
- `PLAYER_CREATE_SUCCESS`
- `PLAYER_CREATE_FAILURE`
- `CHARACTER_DELETE`
- `PLAYER_DELETE_SUCCESS`
- `PLAYER_DELETE_FAILURE`
- `CHARACTER_SELECT`
- `CLIENT_VERSION`
- `ENTERGAME`
- `MAIN_CHARACTER`
- `PLAYER_POINTS`
- `CHARACTER_ADD`
- `CHAR_ADDITIONAL_INFO`
- `CHARACTER_UPDATE`
- `PLAYER_POINT_CHANGE`

## Envelope

All packets in this document use the project-wide CG/GC frame envelope:

- `header` — `uint16`, little-endian
- `length` — `uint16`, little-endian, total frame size including the 4-byte envelope
- `payload` — packet-specific bytes

See `frame-layout.md` for the envelope contract.

## Working flow

The current project-owned selection/world-entry flow is:

1. the session is in `SELECT`
2. if the account is empty and has no chosen empire yet, the client may send `EMPIRE` selection (`0x010A`)
3. on accepted empire selection, the server emits `EMPIRE` and stays in `SELECT`
4. the client may send `CHARACTER_CREATE`
5. on create success, the server emits `PLAYER_CREATE_SUCCESS` and stays in `SELECT`
6. on create failure, the server emits `PLAYER_CREATE_FAILURE` and stays in `SELECT`
7. the client may send `CHARACTER_DELETE`
8. on delete success, the server emits `PLAYER_DELETE_SUCCESS` and stays in `SELECT`
9. on delete failure, the server emits `PLAYER_DELETE_FAILURE` and stays in `SELECT`
10. the client sends `CHARACTER_SELECT`
11. the server validates the slot and transitions to `LOADING`
12. the server emits:
   - `PHASE(LOADING)`
   - `MAIN_CHARACTER`
   - `PLAYER_POINTS`
13. the client may send `CLIENT_VERSION` metadata while staying in `LOADING`
14. the client sends `ENTERGAME`
15. the server transitions to `GAME`
16. the server emits the current loading-to-game bootstrap burst defined in `loading-to-game-bootstrap-burst.md`

Character creation is all-or-nothing:
- a create rejected by validation (occupied slot, duplicate name, invalid race) keeps its own `PLAYER_CREATE_FAILURE` type (`1` for a duplicate name, `0` otherwise) and writes nothing
- character names are unique across all accounts, compared without regard to case: a `CHARACTER_CREATE` whose name is already held by a character of the same account or of any other account (`MkmkWar` and `mkmkwar` are the same name) answers `PLAYER_CREATE_FAILURE` type `1`, the session stays in `SELECT` with the requested slot still empty, and no account file is written or changed
- a name is held only while its character exists: once the owner deletes that character the name is free again and another account can create it
- when the account store can list accounts but listing them fails, the name cannot be proven free: the create is refused with `PLAYER_CREATE_FAILURE` type `0` and writes nothing; an account store that cannot list accounts has no other account to compare against
- within one runtime, creation reloads the current account roster under the same lock as name and slot validation, identity allocation and save. Sessions already in `SELECT` cannot overwrite one another's successful creates: a duplicate name fails with type `1`, an occupied slot with type `0`, and distinct names in distinct free slots are both retained. An unreadable or missing account fails closed with type `0`; rejected creates leave the file and session roster unchanged and stay in `SELECT`. After success the creating session adopts the current roster. Without an account store the existing session-only behavior remains. This does not serialize other account mutations or separate runtimes/processes.
- when the account store can list accounts, an accepted `CHARACTER_CREATE` assigns an id and a vid greater than those of every existing character in the listed accounts and the session roster. If `MkmkWar` id `1` / vid `0x01020304` and `MkmkSura` id `2` / vid `0x01020305` are the highest values, a character created in another account gets id `3` and vid `0x01020306`. Two first characters created in two empty accounts do not share an id or vid, their roster exports without an id collision, and both sessions can be in `GAME` simultaneously. If either maximum is `0xffffffff`, creation fails with type `0` and writes nothing; no greater uint32 value exists.
- the id and vid are assigned under the same runtime-wide step as the name check and account save; with a listing store, concurrent sessions cannot be given the same id or vid
- a rejected `CHARACTER_CREATE` (duplicate name, occupied slot, account list unreadable with failure type `0`) writes nothing and does not consume an id or a vid: the next valid create receives the ones it would have received without the rejection
- within one account, with slots `0` and `1` holding the highest ids `1` and `2`, an empty slot `2` receives id `3`; a slot freed by `CHARACTER_DELETE` can be created again. An account store that cannot list accounts has no other account to compare against and keeps per-account allocation.
- a create that passes validation but whose account save fails answers `PLAYER_CREATE_FAILURE` type `0`, leaves the slot empty (id `0`) in the durable account and leaves the session roster unchanged
- after such a save failure `CHARACTER_SELECT` of that slot is rejected, the next save never persists the failed character, and repeating the same `CHARACTER_CREATE` once the store works succeeds with the same name, the same slot and the next free character id

This slice keeps the bootstrap minimal on purpose:
- no item stream is required yet
- no quickslot stream is required yet
- no world-entity burst is required yet
- those can be layered in later slices once a client can cross the boundary reliably

## Packet layouts

### `CHARACTER_CREATE`

Direction:
- client -> server

Header:
- `0x0201`

Payload layout:
- `index` — `uint8`
- `name` — fixed `65` bytes (`CHARACTER_NAME_MAX_LEN + 1`)
- `race_num` — `uint16`
- `shape` — `uint8`
- `con`, `int`, `str`, `dex` — `uint8` each

Frame length:
- `76` bytes total (`4 + 72`)

### `PLAYER_CREATE_SUCCESS`

Direction:
- server -> client

Header:
- `0x020C`

Payload layout:
- `index` — `uint8`
- `player` — packed `SimplePlayer` record (`103` bytes)

Frame length:
- `108` bytes total (`4 + 1 + 103`)

Notes:
- the current bootstrap server now places freshly created characters at the legacy empire-specific create positions instead of fake slot-relative coordinates:
  - empire 1 (Shinsoo) -> `map_index 1`, `x 459800`, `y 953900`
  - empire 2 (Chunjo) -> `map_index 21`, `x 52070`, `y 166600`
  - empire 3 (Jinno) -> `map_index 41`, `x 957300`, `y 255200`

### `PLAYER_CREATE_FAILURE`

Direction:
- server -> client

Header:
- `0x020D`

Payload layout:
- `type` — `uint8`

Frame length:
- `5` bytes total (`4 + 1`)

### `CHARACTER_SELECT`

Direction:
- client -> server

Header:
- `0x0203`

Payload layout:
- `index` — `uint8`

Frame length:
- `5` bytes total (`4 + 1`)

### `ENTERGAME`

Direction:
- client -> server

Header:
- `0x0204`

Payload layout:
- none

Frame length:
- `4` bytes total

### `MAIN_CHARACTER`

Direction:
- server -> client

Header:
- `0x0210`

Payload layout:
- `vid` — `uint32`
- `race_num` — `uint16`
- `name` — fixed `65` bytes (`CHARACTER_NAME_MAX_LEN + 1`)
- `bgm_name` — fixed `25` bytes (`24 + 1`)
- `bgm_volume` — `float32`, little-endian IEEE-754
- `x`, `y`, `z` — `int32` each
- `empire` — `uint8`
- `skill_group` — `uint8`

Frame length:
- `118` bytes total (`4 + 114`)

### `PLAYER_POINTS`

Direction:
- server -> client

Header:
- `0x0214`

Payload layout:
- `points` — `255 * int32` (`POINT_MAX_NUM`)

Frame length:
- `1024` bytes total (`4 + 255*4`)

## Slice scope

This slice freezes the minimal `SELECT -> LOADING -> GAME` boundary, including in-phase character creation.

It does not yet freeze:
- quickslot bootstrap
- skill-level bootstrap
- item bootstrap
- visible-world insert packets for other entities after `ENTERGAME`
- time/channel/world metadata packets
