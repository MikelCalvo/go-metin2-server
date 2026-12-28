# Item storage guard bootstrap

This note freezes the first clean-room storage-facing item packet boundary for the bootstrap item lane.

The goal is deliberately conservative:

- own the client packet layouts for the TMP4-era safebox and mall item-transfer requests;
- own the first server response codecs the client can receive for safebox/mall open, item refresh, and narrow status updates;
- route those packets through the `GAME` phase without treating them as unknown-header disconnect edges;
- keep the shipped runtime fail-closed for transfer/password/money/item-placement semantics until a later storage/safebox slice owns those behaviors, while freezing the local `/open_safebox` / `/close_safebox` presentation seam needed for exchange busy-window policy, the first lab `/open_mall` / `/close_mall` presentation that emits `GC::MALL_OPEN` plus in-range `MALL_SET`, the first accepted `MALL_CHECKOUT` that places a mall cell into carried inventory, the first same-window mall relocate through already-owned `CG::ITEM_MOVE` / `WindowMall`, and durable same-account mall FileStore rematerialize;

This is not a completed safebox, mall, warehouse, or account-storage system.

## Evidence

The TMP4-compatible client exposes these main game-socket storage headers:

| Packet | Direction | Header | Owned shape |
| --- | --- | ---: | --- |
| `SAFEBOX_CHECKIN` | client -> server | `0x0820` | `safe_pos uint8` + packed `TItemPos` |
| `SAFEBOX_CHECKOUT` | client -> server | `0x0821` | `safe_pos uint8` + packed `TItemPos` |
| `SAFEBOX_ITEM_MOVE` | client -> server | `0x0822` | source packed `TItemPos` + destination packed `TItemPos` + `count uint8` |
| `MALL_CHECKOUT` | client -> server | `0x0840` | `mall_pos uint8` + packed `TItemPos` |
| `SAFEBOX_SET` | server -> client | `0x0830` | owned `ITEM_SET` payload under the safebox header |
| `SAFEBOX_DEL` | server -> client | `0x0831` | owned `ITEM_DEL` payload under the safebox header |
| `SAFEBOX_WRONG_PASSWORD` | server -> client | `0x0832` | header-only status frame |
| `SAFEBOX_SIZE` | server -> client | `0x0833` | `size uint8` |
| `SAFEBOX_MONEY_CHANGE` | server -> client | `0x0834` | `money int32 LE` |
| `MALL_OPEN` | server -> client | `0x0841` | `size uint8` |
| `MALL_SET` | server -> client | `0x0842` | owned `ITEM_SET` payload under the mall header |
| `MALL_DEL` | server -> client | `0x0843` | owned `ITEM_DEL` payload under the mall header |

The server response codecs are codec-owned only in this slice. The shipped runtime still emits no safebox or mall response frames for unsupported storage attempts.

## Shared field: packed `TItemPos`

Current packet tests use the same packed item-position shape already owned by the item lane:

| Offset | Field | Type |
| --- | --- | --- |
| 0 | `window_type` | `uint8` |
| 1 | `cell` | `uint16 LE` |

For the current fail-closed storage guard, the runtime decodes the supplied position but does not interpret it as an authorized storage mutation. The one owned feedback exception is `SAFEBOX_CHECKIN` for a valid carried inventory item whose resolved item template authors both `anti_safebox` and non-empty `safebox_reject_message`: that rejected request returns self-only `CHAT_TYPE_INFO` with the authored text while still performing no storage mutation.

## Client packets

All packets use the standard frame envelope: `header uint16 LE`, `length uint16 LE`, followed by the payload.

### `CG::SAFEBOX_CHECKIN` (`0x0820`)

Payload size is 4 bytes:

| Offset | Field | Type | Notes |
| --- | --- | --- | --- |
| 0 | `safe_pos` | `uint8` | target safebox slot requested by the client |
| 1 | `item_pos` | packed `TItemPos` | client-supplied source item position |

Total frame length is 8 bytes including the common frame envelope.

### `CG::SAFEBOX_CHECKOUT` (`0x0821`)

Payload size is 4 bytes:

| Offset | Field | Type | Notes |
| --- | --- | --- | --- |
| 0 | `safe_pos` | `uint8` | source safebox slot requested by the client |
| 1 | `item_pos` | packed `TItemPos` | client-supplied destination item position |

Total frame length is 8 bytes including the common frame envelope.

### `CG::SAFEBOX_ITEM_MOVE` (`0x0822`)

Payload size is 7 bytes:

| Offset | Field | Type | Notes |
| --- | --- | --- | --- |
| 0 | `source_pos` | packed `TItemPos` | client-supplied source slot |
| 3 | `destination_pos` | packed `TItemPos` | client-supplied destination slot |
| 6 | `count` | `uint8` | requested move count |

The TMP4 client send helper builds the two `TItemPos` fields with the inventory window and safebox-slot byte values, but the owned codec keeps the wire field generic. Accepted open-presentation move semantics are owned below: both positions may use either `WindowInventory` (TMP4 wire) or `WindowSafebox` (explicit tooling), and the cells are always interpreted as open-presentation safebox slot indices while the presentation is open.

Total frame length is 11 bytes including the common frame envelope.

### `CG::MALL_CHECKOUT` (`0x0840`)

Payload size is 4 bytes:

| Offset | Field | Type | Notes |
| --- | --- | --- | --- |
| 0 | `mall_pos` | `uint8` | source mall slot requested by the client |
| 1 | `item_pos` | packed `TItemPos` | client-supplied destination item position |

Total frame length is 8 bytes including the common frame envelope.

## Server packets

These server packets are now owned at the codec boundary so later storage slices can add runtime behavior without rediscovering the wire layouts. Owning the codecs does not mean the minimal runtime emits these frames yet.

### `GC::SAFEBOX_SET` (`0x0830`) and `GC::MALL_SET` (`0x0842`)

Payload: the same fixed owned slot-refresh payload as `GC::ITEM_SET`:

| Field | Type | Notes |
| --- | --- | --- |
| `item_pos` | packed `TItemPos` | storage/mall slot namespace supplied by the caller |
| `vnum` | `uint32 LE` | item template/id shown in the slot |
| `count` | `uint8` | stack count |
| `flags` | `uint32 LE` | owned item flag projection |
| `anti_flags` | `uint32 LE` | owned anti-flag projection |
| `highlight` | `uint8` | current highlight byte |
| `sockets` | `3 * int32 LE` | display sockets |
| `attributes` | `7 * {type uint8, value int16 LE}` | display attributes |

Total frame length is 54 bytes including the common frame envelope.

### `GC::SAFEBOX_DEL` (`0x0831`) and `GC::MALL_DEL` (`0x0843`)

Payload: the same fixed slot-clear payload as `GC::ITEM_DEL`:

| Field | Type |
| --- | --- |
| `item_pos` | packed `TItemPos` |

Total frame length is 7 bytes including the common frame envelope.

### `GC::SAFEBOX_WRONG_PASSWORD` (`0x0832`)

Header-only status frame with no payload. Total frame length is 4 bytes.

### `GC::SAFEBOX_SIZE` (`0x0833`)

Payload size is 1 byte:

| Field | Type | Notes |
| --- | --- | --- |
| `size` | `uint8` | safebox size/page count value supplied by a future storage runtime |

Total frame length is 5 bytes including the common frame envelope.

### `GC::SAFEBOX_MONEY_CHANGE` (`0x0834`)

Payload size is 4 bytes:

| Field | Type | Notes |
| --- | --- | --- |
| `money` | `int32 LE` | signed storage money amount/update value |

Total frame length is 8 bytes including the common frame envelope.

### `GC::MALL_OPEN` (`0x0841`)

Payload size is 1 byte:

| Field | Type | Notes |
| --- | --- | --- |
| `size` | `uint8` | mall size/page count value supplied by a future storage runtime |

Total frame length is 5 bytes including the common frame envelope.

## Current runtime contract

`internal/game` decodes these four packet layouts only while the session is already in `GAME` and routes each one through an explicit storage-facing handler seam. The default handlers remain fail-closed with no output, so adding the seam does not imply accepted safebox or mall mutation semantics beyond the currently owned check-in/out/item-move, open-mall checkout, and same-window mall `ITEM_MOVE` paths below.

The shipped minimal runtime intentionally rejects ordinary storage requests without output except for the owned `SAFEBOX_CHECKIN` / `SAFEBOX_CHECKOUT` / `SAFEBOX_ITEM_MOVE` / open-mall `MALL_CHECKOUT` / same-window mall `ITEM_MOVE` mutations and `anti_safebox` feedback seams:

- no `GC::SAFEBOX_*` or `GC::MALL_*` storage response frames are emitted for unsupported storage-transfer packets (closed-mall / death-floor `MALL_CHECKOUT` / closed-mall / death-floor mall `ITEM_MOVE`), even though their first codecs are now owned;
- no carried inventory, equipment, quickslot, point, gold, ground-handle, exchange, merchant, or peer state is mutated by those unsupported transfer packets;
- no account snapshot is persisted by those unsupported transfer packets;
- the session remains in `GAME` and the socket stays usable.

## First bootstrap safebox-open presentation seam

This contract freezes the presentation seam needed so exchange busy-window policy can observe an open safebox, plus durable same-account rematerialize, the first warehouse password challenge, durable `/safebox_change_password`, and durable warehouse money via open-burst `SAFEBOX_MONEY_CHANGE` plus `/safebox_money_save` / `/safebox_money_withdraw` (successful money mutations also close an active merchant/exchange presentation with `GC::SHOP END` / `GC::EXCHANGE END` before gold/`SAFEBOX_MONEY_CHANGE`, matching check-in/out/move). Lab `/open_mall` now owns mall open presentation plus the first accepted `MALL_CHECKOUT`, the first same-window mall `ITEM_MOVE` relocate, and durable same-account mall FileStore rematerialize; mall password change, cash-shop purchase, mall money, NPC mall open, and mall check-in remain deferred:

- the local slash harness `/open_safebox [size]` remains the no-password lab/debug opener: while the session is already in `GAME` and above the bootstrap zero-HP floor it may mark the selected character's same-socket bootstrap safebox presentation as open without challenging a password and emits `GC::SAFEBOX_SIZE` (+ in-range `SAFEBOX_SET`) plus self-only `GC::SAFEBOX_MONEY_CHANGE`; when the same socket already has an open lab cube presentation, `/open_safebox` and a successful matching `/safebox_password` reject with one self-only `CHAT_TYPE_INFO` `You cannot trade while another trade window is open.` and leave cube open / safebox closed (password challenge stays pending on the password path); lab `/open_safebox` never consults reopen cooldown or open-anchor distance so existing mutation proofs remain usable;
- an authored static-actor interaction with `interaction_kind = "open_safebox"` does **not** auto-open the presentation. Ordinary `INTERACT (0x0501)` against a visible in-range warehouse NPC remembers a same-socket pending password challenge with the authored effective size, records the selected character's current live `X`/`Y` as the same-socket open anchor (overwriting any prior anchor), and emits optional authored info chat plus self-only `CHAT_TYPE_COMMAND` `ShowMeSafeboxPassword`; pending challenge does **not** set the exchange busy flag and does not emit `SAFEBOX_SIZE` / `SAFEBOX_SET`; warehouse `INTERACT` itself does **not** reject on reopen cooldown or open-anchor distance (those gates run on `/safebox_password` only);
- when that warehouse `INTERACT` applies while a bootstrap merchant window is still open on the same socket, the runtime prepends one self-only `GC::SHOP END` and clears the merchant context before the optional authored warehouse info chat and `ShowMeSafeboxPassword` frames;
- optional authored `size` is a page count in the owned bootstrap range `1..3`; omitted / `0` size defaults to `1`; slash values outside that range (for example `/open_safebox 4`), non-uint8 size tokens, and extra arguments fail closed with no frames, no ordinary talking-chat fallthrough, and no open-state mutation; store/content validation likewise rejects authored `open_safebox` definitions whose `size` is outside `0..3`; the checked-in negative fixture `docs/examples/bootstrap-invalid-open-safebox-oversize-size-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for that oversize reject without improvising JSON; the checked-in negative fixture `docs/examples/bootstrap-invalid-open-safebox-foreign-reward-gold-bundle.json` is the preferred dry-run for illegal turn-in `reward_gold` on warehouse definitions;
- optional authored `text` on an `open_safebox` definition emits one self-only `CHAT_TYPE_INFO` acknowledgement before `ShowMeSafeboxPassword` when the warehouse interaction applies;
- optional non-mutating quest gates on `open_safebox` reuse the ordinary service-gate mismatch text `Quest requirements are not met.` and leave both presentation and pending challenge closed;
- `/safebox_password <pwd>` while a pending challenge exists opens the presentation on match after the owned reopen-cooldown and open-anchor distance gates: clear pending, set the open/busy flag for the remembered size, hydrate durable cells from the same-account safebox FileStore, and emit `GC::SAFEBOX_SIZE` plus in-range `SAFEBOX_SET` rows plus one self-only `GC::SAFEBOX_MONEY_CHANGE` for the durable warehouse gold (default `0`). Durable optional `password` on the character row is matched when present; omitted / empty password resolves to bootstrap default `000000`. Password mismatch emits header-only `GC::SAFEBOX_WRONG_PASSWORD` and clears pending without opening. Empty / missing / over-6-char passwords emit self-only `CHAT_TYPE_INFO` `You have entered the wrong password.` and clear pending without emitting `SAFEBOX_WRONG_PASSWORD`. Already-open presentation emits self-only `CHAT_TYPE_INFO` `The warehouse is already open.`. While a same-socket reopen cooldown is armed (`now < closedAt + 10s` after any path that cleared an open presentation with `CloseSafebox`), `/safebox_password` emits self-only `CHAT_TYPE_INFO` `You cannot open the warehouse again so soon after closing it.`, leaves pending intact, and performs no open. When a remembered open anchor exists and `ApproxDistance(currentXY, openAnchorXY) > 1000` (reuse the owned exchange distance helper / bound), `/safebox_password` emits self-only `CHAT_TYPE_INFO` `You are too far from the warehouse to open it.`, leaves pending intact, and performs no open. Gate ordering is death-floor / no-selected → already-open chat → no-pending consume → cooldown reject chat → distance reject chat → malformed/wrong-password paths → success open. Password attempts with no pending challenge stay fail-closed-consume with no frames / no ordinary talking-chat fallthrough;
- `/safebox_change_password <old> <new>` while the selected character is in `GAME` and above the bootstrap zero-HP floor mutates only the durable password for that login + character id: missing / empty / over-6-char old or new passwords, and old-password mismatch against the durable effective password (blank/missing still means `000000`), emit self-only `CHAT_TYPE_INFO` `You have entered the wrong password.` with no durable mutation and no ordinary talking-chat fallthrough; matching old + valid new persist `password = <new>` (preserving durable cells), emit self-only `CHAT_TYPE_INFO` `The warehouse password has been changed.`, and leave open/pending presentation state unchanged. Change-password does **not** require an open safebox presentation and does **not** open one; a pending `ShowMeSafeboxPassword` challenge, if any, stays untouched. Persist failure stays fail-closed with the same wrong-password info chat and no partial password write. Once practice-mob retaliation has already driven the selected owner to the bootstrap `0`-HP floor, later `/safebox_change_password` attempts fail closed with no frames / no durable mutation (`TestGameSessionFlowPostFloorSafeboxChangePasswordFailsClosed`); after `/restart_here` / `/restart_town` recovery the same command succeeds normally again. This bootstrap slice does not invent a `SAFEBOX_CHANGE_PASSWORD` client/server packet;
- repeating `/open_safebox` while already open is idempotent presentation refresh: it re-emits `GC::SAFEBOX_SIZE` for the currently remembered size (or the newly requested in-range size), re-hydrates from the durable store, re-emits in-range `SAFEBOX_SET` rows plus one self-only `GC::SAFEBOX_MONEY_CHANGE`, clears any stale pending challenge, and leaves inventory/equipment/quickslot/gold/account persistence unchanged;
- the local slash harness `/close_safebox` (and the TMP4-compatible client companion `/safebox_close`) clears that same-socket open flag when present and emits exactly one self-only `GC::CHAT` / `CHAT_TYPE_COMMAND` with message `CloseSafebox` so the client hides the safebox window; that close (and every other path that clears an open presentation with `CloseSafebox`, including practice-mob floor, transfer/warp rebootstrap, `/phase_select` / `/quit` / `/logout`, the shared prepend/append close helpers, and already-open MOVE / SyncPosition walk-away auto-close beyond the remembered open anchor) arms a same-socket 10-second reopen cooldown from session `now`; durable safebox contents stay on disk and the same-session presentation map stays until logout / shared-world leave / process teardown clears the presentation map only; a later reopen may re-hydrate and re-emit them after `SAFEBOX_SIZE`; already-closed close attempts stay fail-closed-consume with no frames and no ordinary talking-chat fallthrough;
- while the same-socket safebox presentation is already open and a remembered open anchor exists, an accepted same-map `MOVE` or `SyncPosition` that updates the selected character's live `X`/`Y` so `ApproxDistance(currentXY, openAnchorXY) > 1000` clears the open presentation with the same self-only `CloseSafebox` companion (queued like merchant walk-away `SHOP END`), clears any pending password challenge that happens to exist, and arms the owned reopen cooldown; pending-only `ShowMeSafeboxPassword` challenges without an open presentation are **not** auto-cleared by movement and stay on the `/safebox_password` distance reject path; lab `/open_safebox` that never recorded an open anchor does not auto-close on movement;
- the same self-only `CloseSafebox` companion is also emitted when the open presentation is cleared by practice-mob retaliation reaching the bootstrap `0`-HP floor, by exact-position transfer / warp rebootstrap, or by same-socket `/phase_select` / `/quit` / `/logout` teardown: floor close appends it after any merchant `GC::SHOP END` and before exchange close frames; transfer / phase-lifecycle paths prepend it after merchant `SHOP END` and before exchange `END` when those shells are also closed by the same path; those teardown paths also clear any pending password challenge; accepted `/restart_here` / `/restart_town` recovery likewise clears any pending password challenge (and the open presentation flag when present) before rebuilding live HP so a stale pre-death `/safebox_password` cannot reopen the warehouse until a fresh warehouse `INTERACT` (`TestGameSessionFlowPostFloorSafeboxPasswordOpenFailsClosed`, `TestGameSessionFlowPostFloorSafeboxPasswordOpenFailsClosedBeforeRestartTown`); durable safebox contents are not mutated by the companion itself, and Leave/teardown clears only the presentation map;
- opening or closing this presentation seam never mutates carried inventory/equipment/quickslots/points/gold/ground handles by itself and never opens mall/player-shop/cube state; open hydrates durable cells into the presentation table and emits durable warehouse money via `SAFEBOX_MONEY_CHANGE` only while the presentation is open (closed / pending-only paths emit no money frame);
- `/safebox_money_save <amount>` / `/safebox_money_withdraw <amount>` while the selected character is in `GAME`, above the bootstrap zero-HP floor, and the same-socket safebox presentation is already open deposit/withdraw durable warehouse gold against carried gold: missing / non-positive / non-uint32-parseable / over-`MaxInt32` amounts, insufficient carried/warehouse gold, warehouse or carried gold overflow past `MaxInt32` / exchange gold carrier max (`1<<31-1`), closed presentation, pending-only password challenge, death-floor, and unrecognized extra args stay fail-closed-consume with no frames / no ordinary talking-chat fallthrough and leave any open merchant/exchange presentation untouched; success deducts/credits carried gold, upserts durable money (preserving password + cells), persists account gold together with the safebox write, and emits self-only gold `PLAYER_POINT_CHANGE` plus `GC::SAFEBOX_MONEY_CHANGE` for the new warehouse total; if an active bootstrap merchant window is open and the money mutation would otherwise succeed, the runtime closes that local presentation first with self-only `GC::SHOP END` (before any exchange close frames when both shells are active); if an active bootstrap exchange shell is open and the money mutation would otherwise succeed, the runtime closes that presentation shell first with self/peer `GC::EXCHANGE END`, then emits the gold / warehouse-money refresh frames; write failure rolls back live gold and durable money fail-closed with no frames and without inventing merchant/exchange close frames. This bootstrap slice does not invent a TMP4 CG `SAFEBOX_MONEY` request header (`docs/plans/2026-08-23-safebox-money-busy-shell-auto-close.md`);
- once the open flag is set, exchange `START` treats that same-socket character as busy under the exchange busy-window policy frozen in `item-exchange-bootstrap.md`, using the same requester/partner info-chat strings already owned for open merchant windows;
- after `/close_safebox`, later exchange `START` attempts are no longer rejected by this safebox busy guard.

## Accepted durable `SAFEBOX_CHECKIN`

`CG::SAFEBOX_CHECKIN` is now accepted for one carried inventory item while the bootstrap `/open_safebox` presentation is already open:

- the selected character must be above the bootstrap zero-HP floor;
- the request must name the inventory window and a carried cell inside the owned carried-inventory range that resolves to exactly one unlocked, unequipped, well-formed live item;
- the loaded template for that `vnum` must be valid, must match the live item `vnum`, must bound the live stack count with `max_count`, and must **not** author `anti_safebox` or `anti_save`;
- `safe_pos` must be empty and inside the currently opened bootstrap capacity (`size * 5` cells for remembered open size `1..3`);
- a carried cell currently displayed in an active exchange shell fails closed with no frames and leaves the shell open;
- on success the runtime removes the whole carried stack from inventory, syncs source item quickslots with the already-owned removal path (`GC::QUICKSLOT_DEL` when the cell is fully removed), stores an independent presence-aware sockets/attributes clone of that item (including explicit zero; omit→omit so later encode may keep template fallback; `docs/plans/2026-09-04-safebox-checkin-preserve-instance-sockets-attributes.md`) in the same-socket presentation table and the durable same-account safebox FileStore (login + character id), persists the inventory/quickslot account snapshot separately from the safebox write, and emits self-only `GC::ITEM_DEL` plus `GC::SAFEBOX_SET` for that safebox cell (sockets prefer instance `EffectiveSockets` including explicit zero over template sockets; attributes prefer instance `EffectiveAttributes` including explicit all-zero / type-zero over template attributes — `docs/plans/2026-08-30-attributes-on-instance-contract-freeze.md`); a write failure restores the live state and attempts to restore the prior safebox cells, without a cross-store atomicity guarantee;
- identity exception on check-in: a carried stack can hold an identity that another cell of the same character's opened safebox already stores (for example the emptied carried inventory reassigned identity `1` through `/mail_grant` while an earlier checked-in stack still sits in cell 0 under identity `1`). The durable safebox store rejects a repeated identity inside one character's cells, so the check-in is not rejected for that reason: when the checked-in identity already exists in another opened cell, the stack is stored under a fresh identity (highest identity across the remaining carried inventory, equipment and the opened safebox cells plus one, as for the partial-split allocation; if that maximum is unavailable, the lowest identity free in all three) and the usual self-only `GC::ITEM_DEL` plus `GC::SAFEBOX_SET` are emitted. The already stored cells keep their identity, count, sockets and attributes, and the new cell keeps the stack's own presence-aware instance sockets/attributes; after reloading the safebox file and reopening, both stacks are still distinct. Without a collision the identity is stored unchanged, and when no free identity exists the check-in fails closed with no frames and no mutation. The lower-level `player.SafeboxCheckinItem` is unchanged. An isolated failure of the safebox write or of the account write restores the live inventory, the opened cells and the stored cells as before and a later retry is accepted; that restore is a best-effort compensation between two separate saves, and no atomicity between the safebox file and the account is claimed. The `anti_safebox`, `anti_save`, occupied-cell, closed-presentation and displayed-exchange guards keep failing closed as above, and the durable safebox and mall stores still reject a repeated identity within one character (`TestGameRuntimeSafeboxCheckinAfterCheckinAndMailGrantReusesIdentity`, `TestGameRuntimeSafeboxCheckinReusedIdentityVariants`, `TestGameRuntimeSafeboxCheckinReusedIdentityRestoresOnSaveFailure`, `TestSafeboxCheckinIdentityAllocator`, `TestSafeboxStoresStillRejectRepeatedIdentityWithinCharacter`, and the existing guard tests in `item_storage_runtime_test.go`);
- if an active bootstrap exchange shell is open and the check-in would otherwise succeed, the runtime closes that presentation shell first with self/peer `GC::EXCHANGE END`, then emits the inventory/safebox refresh frames; if an active bootstrap merchant window is open and the check-in would otherwise succeed, the runtime closes that local presentation shell first with self-only `GC::SHOP END` (before any exchange close frames when both shells are active), then emits the inventory/safebox refresh frames;
- no gold/money/mall frames are introduced;
- reconnect / process restart / logout / shared-world leave clear the presentation map and open flag, but durable cells rematerialize on the next successful open for the same login + character id with the same presence-aware instance sockets (`has_sockets` + `socket0/1/2`, including explicit zero) and presence-aware instance attributes (`has_attributes` + `attributes`, including explicit all-zero / type-zero) that check-in persisted (`docs/plans/2026-08-30-safebox-cell-instance-sockets-durable.md`, `docs/plans/2026-08-30-safebox-cell-instance-attributes-durable.md`). Live open-presentation `SAFEBOX_SET` prefers instance `EffectiveAttributes` when the rematerialized cell carries them (`docs/plans/2026-08-30-attributes-on-instance-contract-freeze.md`). Tip-`0015` SQL attribute companions stay deferred.

## Accepted durable `SAFEBOX_CHECKOUT`

`CG::SAFEBOX_CHECKOUT` is now accepted for one remembered open-presentation safebox item while the bootstrap `/open_safebox` presentation is already open:

- the selected character must be above the bootstrap zero-HP floor;
- `safe_pos` must resolve to exactly one remembered open-presentation safebox item inside the currently opened bootstrap capacity (`size * 5` cells for remembered open size `1..3`);
- the loaded template for that safebox item `vnum` must be valid, must match the stored item `vnum`, and must bound the stored stack count with `max_count`;
- the destination must be a carried inventory cell (`window = INVENTORY`) inside the owned carried range that can accept the whole safebox stack: either an empty cell, or a compatible unlocked unequipped same-`vnum` stack that still fits `max_count`;
- occupied incompatible / over-max / locked / exchange-displayed destinations, missing / out-of-range / empty `safe_pos`, and closed presentation all fail closed with no frames;
- on success the runtime removes the item from the presentation table and durable safebox FileStore, places/merges it into the destination carried cell while preserving the stored item identity and presence-aware instance sockets/attributes on fresh-cell placement (including explicit zero; omit→omit with template encode fallback; independent clone via `WithInventorySlot` so later writes cannot alias the safebox source; `docs/plans/2026-09-04-safebox-checkout-free-cell-preserve-instance-sockets-attributes.md`), and keeps compatible unlocked same-`vnum` merges count-only with destination presence authoritative (including explicit zero; source presence discarded; omitted destination stays omitted; `docs/plans/2026-09-03-compatible-stack-merge-destination-wins-instance-sockets-attributes.md`), persists the inventory/quickslot account snapshot together with that safebox write, and emits self-only `GC::SAFEBOX_DEL` plus inventory `GC::ITEM_SET` (empty destination) or `GC::ITEM_UPDATE` (compatible merge); write failure rolls back live inventory and the presentation/durable safebox cells fail-closed;
- identity exception on check-out: a stored safebox identity can collide with an item the character has since received (for example after the empty carried inventory reassigned that identity). When the stored identity already exists in the carried inventory or equipment and the destination is an empty cell, the checkout is not rejected: it completes with a fresh free identity (highest identity across carried inventory, equipment and the opened safebox cells plus one, as for the partial-split allocation; if that maximum is unavailable, the lowest free identity), emits `GC::SAFEBOX_DEL` plus inventory `GC::ITEM_SET`, removes the safebox cell so reopen does not rematerialize it, and reloaded account data carries two distinct stacks with no repeated identities. The existing item keeps its identity. Without a collision the stored identity is kept, and a compatible merge stays count-only and keeps the destination identity. The lower-level `player.SafeboxCheckoutItem` still rejects a duplicate identity with no mutation, so incompatible, locked or exchange-displayed destinations and a failed safebox write stay fail-closed with the previous inventory and cells restored (`TestGameRuntimeSafeboxCheckoutReusedIdentityVariants`, `TestGameRuntimeSafeboxCheckoutReusedIdentityRestoresOnSaveFailure`, `TestSafeboxCheckoutPrimitiveStillRejectsDuplicateIdentity`).
- if an active bootstrap exchange shell is open and the check-out would otherwise succeed, the runtime closes that presentation shell first with self/peer `GC::EXCHANGE END`, then emits the safebox/inventory refresh frames; if an active bootstrap merchant window is open and the check-out would otherwise succeed, the runtime closes that local presentation shell first with self-only `GC::SHOP END` (before any exchange close frames when both shells are active), then emits the safebox/inventory refresh frames;
- no gold/money/mall frames are introduced;
- reconnect / process restart / logout / shared-world leave clear the presentation map and open flag, but remaining durable cells rematerialize on the next successful open for the same login + character id.

## Accepted durable `SAFEBOX_ITEM_MOVE`

`CG::SAFEBOX_ITEM_MOVE` is now accepted for whole-stack relocate / compatible merge and for partial-count split / compatible partial merge inside open-presentation safebox contents while the bootstrap `/open_safebox` presentation is already open:

- the selected character must be above the bootstrap zero-HP floor;
- source and destination must both use an accepted window type (`WindowInventory` or `WindowSafebox`) with distinct cells inside the currently opened bootstrap capacity (`size * 5` cells for remembered open size `1..3`); those cells are always interpreted as same-session safebox slot indices, never as carried-inventory cells;
- source must resolve to exactly one remembered open-presentation safebox item;
- the loaded template for that safebox item `vnum` must be valid, must match the stored item `vnum`, and must bound the stored stack count with `max_count`;
- requested `count` of `0` or exactly the live source count keeps the whole-stack path: empty destination relocates the whole source stack while preserving item identity and an independent presence-aware sockets/attributes clone (including explicit zero; omit→omit so later encode may keep template fallback; `docs/plans/2026-09-04-safebox-item-move-whole-stack-empty-destination-preserve-instance-sockets-attributes.md`) and emits self-only `GC::SAFEBOX_DEL` (source) plus `GC::SAFEBOX_SET` (destination); occupied compatible unlocked unequipped same-`vnum` destination that still fits `max_count` after merging the whole source count clears the source cell and emits self-only `GC::SAFEBOX_DEL` (source) plus `GC::SAFEBOX_SET` (merged destination) as a count-only merge with destination presence authoritative (including explicit zero; source presence discarded; omitted destination stays omitted; `docs/plans/2026-09-03-compatible-stack-merge-destination-wins-instance-sockets-attributes.md`);
- requested `count` in `1..source_count-1` is the partial path: empty destination decrements the source count in place, allocates a new item identity for the destination stack (maximum ID across the selected character's live inventory + equipment + remembered open-presentation safebox cells, then `+ 1`), places the split count there while cloning the source's presence-aware instance sockets/attributes (including explicit zero) onto that new identity so the destination cannot alias the source remainder, and emits self-only `GC::SAFEBOX_SET` (source remainder) plus `GC::SAFEBOX_SET` (destination split); the source remainder keeps source identity/slot plus an independent clone of the source's presence-aware sockets/attributes (including explicit zero; omit→omit with template encode fallback) so later writes cannot alias the pre-split open-presentation pointer (`docs/plans/2026-09-06-safebox-item-move-partial-split-remainder-preserve-instance-sockets-attributes.md`); occupied compatible unlocked unequipped same-`vnum` destination that still fits `max_count` after adding the requested count decrements the source and emits self-only `GC::SAFEBOX_SET` (source remainder) plus `GC::SAFEBOX_SET` (merged destination) as a count-only merge; destination presence-aware instance sockets/attributes remain authoritative on the merged cell (including explicit zero; source presence discarded onto the destination; omitted destination stays omitted so later encode may keep template fallback; `docs/plans/2026-09-03-compatible-stack-merge-destination-wins-instance-sockets-attributes.md`) while the source remainder keeps source identity/slot plus an independent clone of the source's presence-aware sockets/attributes (including explicit zero; omit→omit with template encode fallback) so later writes cannot alias the pre-merge open-presentation pointer (`docs/plans/2026-09-06-safebox-item-move-partial-merge-remainder-preserve-instance-sockets-attributes.md`);
- occupied incompatible / over-max / locked destinations, zero/oversize counts other than whole-stack `0`, identity-allocation overflow (`max ID == ^uint64(0)`), missing / out-of-range / same-cell / unsupported windows (`WindowMall`, `WindowEquipment`, reserved, and any window other than `WindowInventory` / `WindowSafebox`), and closed presentation all fail closed with no frames;
- if an active bootstrap exchange shell is open and the move would otherwise succeed, the runtime closes that presentation shell first with self/peer `GC::EXCHANGE END`, then emits the safebox refresh frames; if an active bootstrap merchant window is open and the move would otherwise succeed, the runtime closes that local presentation shell first with self-only `GC::SHOP END` (before any exchange close frames when both shells are active), then emits the safebox refresh frames;
- carried inventory, equipment, quickslots, gold, mall, and account inventory persistence stay unchanged; the durable safebox FileStore is updated for the mutated cells, and persist failure restores the previous presentation map fail-closed with no frames;
- reconnect / process restart / logout / shared-world leave clear the presentation map and open flag, but remaining durable cells rematerialize on the next successful open for the same login + character id.

Open-presentation `SAFEBOX_CHECKIN` of a carried item whose loaded template authors `anti_save` (without the `anti_safebox` + `safebox_reject_message` chat path) is a silent mutation reject: no frames, no inventory/safebox/quickslot/gold mutation, and no persistence write, besides the already-owned `ITEM_SET.anti_flags` `ANTI_SAVE` projection. Closed presentation and the death-floor stay the same silent fail-closed consume. Mall check-in, mall-only items, cash-shop metadata, and `anti_pk_drop` mutation policy stay deferred.

The only current output for unsupported or rejected storage-transfer packets remains template-authored rejection feedback for safebox check-in:

- `CG::SAFEBOX_CHECKIN` must reference the inventory window and a carried cell inside the owned carried-inventory range;
- the selected character must own exactly one valid, unlocked, unequipped live item in that cell;
- the loaded template for that `vnum` must be valid, must match the live item `vnum`, must bound the live stack count with `max_count`, and must author both `anti_safebox` and non-empty `safebox_reject_message`;
- if those guards pass with no active merchant window or exchange shell, the runtime returns exactly one self-only `GC::CHAT` / `CHAT_TYPE_INFO` with `vid = 0` and the authored message;
- if the same socket has an active bootstrap merchant window, the runtime closes that local presentation shell first with self-only `GC::SHOP END`, then returns the self-only authored info-chat rejection;
- if the same socket has an active bootstrap exchange shell, the runtime closes that presentation shell first with self/peer `GC::EXCHANGE END`, then returns the self-only authored info-chat rejection;
- if both bootstrap presentation shells are active on the same socket, the runtime emits the local `GC::SHOP END` first, then the exchange close frame(s), then the storage rejection chat;
- inventory, equipment, quickslots, points, gold, ground handles, storage state, exchange item/gold displays, and persisted snapshots remain unchanged.

If the template omits `safebox_reject_message`, if `anti_safebox` is absent, if metadata is missing/invalid/mismatched, if the live item is malformed, locked, duplicated, absent, or already over template `max_count`, if the safebox presentation is closed, if the destination `safe_pos` is occupied/out of range, or if the template authors `anti_save`, the request preserves the older no-frame/no-mutation fail-closed behavior (except the accepted open-presentation mutation path above, which also refuses `anti_save`).

That same no-frame/no-mutation rule now also covers the retaliation-owned player-death floor. Once a content practice mob has driven the selected owner's live bootstrap HP to `0`, later `SAFEBOX_CHECKIN`, `SAFEBOX_CHECKOUT`, `SAFEBOX_ITEM_MOVE`, `MALL_CHECKOUT`, and same-window mall `ITEM_MOVE` requests fail closed before any storage response frame, before any template-authored `anti_safebox` info-chat feedback, and before carried inventory/equipment, quickslot, point, gold, ground-handle, or account-persistence side effects can run. After `/restart_here` / `/restart_town` recovery the same anti-safebox `SAFEBOX_CHECKIN` emits the ordinary self-only reject chat again (`TestGameSessionFlowPostFloorSafeboxCheckinFailsClosedBeforeAntiSafeboxFeedback`, `TestGameSessionFlowPostFloorSafeboxCheckinFailsClosedBeforeRestartTown`), and a remembered-cell `SAFEBOX_CHECKOUT` / whole-stack empty-destination `SAFEBOX_ITEM_MOVE` / whole-stack compatible-merge `SAFEBOX_ITEM_MOVE` / partial-count empty-destination `SAFEBOX_ITEM_MOVE` / compatible partial-merge `SAFEBOX_ITEM_MOVE` after fresh `/open_safebox` succeed normally again (`TestGameSessionFlowPostFloorSafeboxCheckoutFailsClosed`, `TestGameSessionFlowPostFloorSafeboxCheckoutFailsClosedBeforeRestartTown`, `TestGameSessionFlowPostFloorSafeboxItemMoveFailsClosed`, `TestGameSessionFlowPostFloorSafeboxItemMoveFailsClosedBeforeRestartTown`, `TestGameSessionFlowPostFloorSafeboxItemMoveWholeMergeFailsClosed`, `TestGameSessionFlowPostFloorSafeboxItemMoveWholeMergeFailsClosedBeforeRestartTown`, `TestGameSessionFlowPostFloorSafeboxItemMovePartialSplitFailsClosed`, `TestGameSessionFlowPostFloorSafeboxItemMovePartialSplitFailsClosedBeforeRestartTown`, `TestGameSessionFlowPostFloorSafeboxItemMovePartialMergeFailsClosed`, `TestGameSessionFlowPostFloorSafeboxItemMovePartialMergeFailsClosedBeforeRestartTown`); an ordinary carried-stack `SAFEBOX_CHECKIN` after fresh `/open_safebox` also succeeds (`TestGameSessionFlowPostFloorSafeboxCheckinSucceedsAfterRestartHere`, `TestGameSessionFlowPostFloorSafeboxCheckinSucceedsAfterRestartTown`). This does not broaden storage itself; it only keeps the existing unsupported storage guard from becoming a post-death escape hatch.

Malformed payload sizes fail at the codec/dispatcher boundary rather than reaching runtime mutation code.

## First bootstrap mall-open presentation seam

This contract freezes the same-socket mall open presentation plus one accepted `MALL_CHECKOUT`, one same-window mall `ITEM_MOVE`, and durable same-account mall FileStore rematerialize without inventing mall password change, cash-shop purchase, mall money, or mall check-in. Authored NPC `open_mall` reuses this presentation through `INTERACT`, as specified in `npc-service-interactions-bootstrap.md`:

- the local slash harness `/open_mall [size]` is the no-password lab opener: while the session is already in `GAME` and above the bootstrap zero-HP floor it marks the selected character's same-socket mall presentation as open and emits self-only `GC::MALL_OPEN` with an in-range size, then rematerializes in-range durable same-account mall cells as self-only `MALL_SET` (`size * 5` capacity; omitted size defaults to `1` on first open and reuses the remembered size on later idempotent refresh);
- out-of-range / invalid `/open_mall` attempts stay fail-closed with no `MALL_OPEN`, no ordinary talking-chat fallthrough, and no open-flag mutation;
- when the same socket already has an open lab cube presentation, `/open_mall` rejects with one self-only `CHAT_TYPE_INFO` `You cannot trade while another trade window is open.` and leaves cube open / mall closed;
- `/close_mall` / `/mall_close` clear the same-socket open flag with no frames and do not delete durable mall cells; Leave/teardown also clear only the presentation flag;
- `CG::MALL_CHECKOUT` is now accepted for one remembered open-presentation mall item while lab `/open_mall` is already open: the selected character must be above the bootstrap zero-HP floor; `mall_pos` must resolve to exactly one in-range mall cell (`size * 5` capacity); the loaded template must be valid and bound the stored stack; the destination must be a carried inventory cell that can accept the whole mall stack via already-owned `SafeboxCheckoutItem` (empty cell or compatible unlocked same-`vnum` under `max_count`); success emits self-only `GC::MALL_DEL` plus inventory `GC::ITEM_SET` (empty destination) or `GC::ITEM_UPDATE` (compatible merge), persists the inventory/quickslot account snapshot together with the durable same-account mall FileStore write, and drops that mall cell so a later `/open_mall` (including after reconnect / process restart for the same login + character id) does not rematerialize it; persist failure restores the previous mall cells fail-closed with no frames; closed presentation, empty/out-of-range source, occupied incompatible / over-max / locked / exchange-displayed destinations, and the death-floor all stay fail-closed with no frames.
- identity exception on check-out (mall): the same rule applies to `MALL_CHECKOUT`. When the stored mall item identity already exists in the carried inventory or equipment and the destination is an empty cell, the checkout completes with a fresh free identity (highest identity across carried inventory, equipment and the opened mall cells plus one; if that maximum is unavailable, the lowest free identity), emits `GC::MALL_DEL` plus inventory `GC::ITEM_SET`, drops the mall cell so reopen does not rematerialize it, and reloaded account data carries no repeated identities. Without a collision the stored identity is kept, and a compatible merge stays count-only and keeps the destination identity. The lower-level `player.SafeboxCheckoutItem` still rejects a duplicate identity with no mutation; incompatible, locked or exchange-displayed destinations and persist failure stay fail-closed with the previous cells and inventory restored.
- storage item identities are unique per character, not across characters: an item identity only has to be unique inside one character's own cells, because item identities themselves are only unique inside one character's carried inventory, equipment and storage (the empty carried inventory of a second character legitimately assigns the same identity, for example `1`). The durable safebox `FileStore` and the mall `FileStore` therefore accept a snapshot in which two different characters (even of the same account) each store a cell with the same item identity, and `Save` followed by `Load` returns that snapshot unchanged. A single character still cannot repeat an identity across two of its own cells: that snapshot stays rejected with `ErrInvalidSnapshot` in both stores, as do the other existing malformed-snapshot checks (zero identity, duplicate cell, duplicate character row). The SQL schema, the export and the identity assigned on check-out do not change. Through the normal session harness two characters of one account that each carry a `27001` stack with identity `1` can, in successive sessions, `/open_safebox` and `SAFEBOX_CHECKIN` that stack: the second character's check-in is accepted, empties its carried cell, and after reloading the safebox file both cells with identity `1` are kept under their own character (`TestFileStoreAcceptsSameItemIdentityAcrossCharacters`, `TestMallFileStoreAcceptsSameItemIdentityAcrossCharacters`, `TestFileStoreRejectsSameItemIdentityWithinCharacter`, `TestMallFileStoreRejectsSameItemIdentityWithinCharacter`, `TestGameRuntimeSafeboxCheckinSameIdentityAcrossCharacters`).
- `CG::ITEM_MOVE` is now accepted for one remembered open-presentation mall item while lab `/open_mall` is already open when both packed `TItemPos` windows are `WindowMall`: the selected character must be above the bootstrap zero-HP floor; source and destination cells must be different in-range mall slots (`size * 5` capacity); the source must resolve to exactly one unlocked valid template-bounded stack; `count = 0` (or an exact whole-stack count) relocates that identity into an empty destination through the already-owned safebox whole-stack relocate helper; success emits self-only `GC::MALL_DEL` plus destination `GC::MALL_SET`, updates the durable same-account mall FileStore so a later `/open_mall` (including after reconnect / process restart) rematerializes the destination cell, and leaves carried inventory/equipment/quickslot/gold/account inventory persistence unchanged; persist failure restores the previous mall cells fail-closed with no frames; closed presentation, mixed/unsupported windows, same-cell, out-of-range, occupied destination, oversize/partial count, and the death-floor all stay fail-closed with no frames. `CG::ITEM_USE` against a mall cell stays fail-closed even while `/open_mall` is open. This slice does not invent a mall-checkin header.

## Deferred behavior

Later slices must write a new contract before broadening storage behavior. In particular, this slice does not freeze:

- TMP4 CG `SAFEBOX_MONEY` request packet / header ownership;
- warehouse reopen cooldown / distance-from-warehouse gates beyond the currently owned `/safebox_password` 10-second post-`CloseSafebox` cooldown, `ApproxDistance > 1000` open-anchor distance gate, and already-open MOVE / SyncPosition walk-away `CloseSafebox` auto-close (pending-only challenges still stay on the password distance reject path);
- runtime emission policy for mall check-in / mall money / mall merge-or-split frames beyond the currently owned lab `/open_mall` `MALL_OPEN` + in-range `MALL_SET` rematerialize, accepted `MALL_CHECKOUT` `MALL_DEL` + inventory `ITEM_SET` / `ITEM_UPDATE`, and same-window whole-stack mall `ITEM_MOVE` `MALL_DEL` + destination `MALL_SET`;
- client packet `SAFEBOX_CHANGE_PASSWORD` / DB answer frames / mall password change;
- accepted item-move mutation ordering beyond the currently owned whole-stack relocate / compatible-merge and partial-count split / partial-merge open-presentation paths;
- cash-shop purchase, mall money, or mall password change;
- SQL import/backfill from quarantined safebox exports beyond the currently owned tip-`0015` password/money/cell projection (additive safebox cell instance-socket SQL stays deferred);
- accepted template-authority policy for mall-only items, cash-shop metadata, or `anti_pk_drop` mutation beyond the currently owned `ITEM_SET.anti_flags` projection, self-only `safebox_reject_message` feedback, and silent open-presentation `anti_save` `SAFEBOX_CHECKIN` reject.

## Current coverage

- `internal/proto/item` freezes encode/decode behavior, exact wire bytes, unexpected-header rejection, and invalid-payload rejection for the four client storage request packets and the first eight server safebox/mall response packets.
- `internal/game` freezes `GAME`-phase decode dispatch and optional handler-frame paths for all four storage-facing packets while preserving no-frame fail-closed defaults.
- `internal/player` freezes template-backed `SafeboxCheckinRejectText`, whole-stack `SafeboxCheckinItem` live inventory removal for accepted check-in (including fail-closed equipped carried slots and silent `anti_save` reject), and whole-stack `SafeboxCheckoutItem` empty-cell placement / compatible merge for accepted check-out.
- `internal/safeboxstore` freezes dedicated durable same-account safebox FileStore round-trip (including optional durable `password`, defaulting blank/missing to `000000`, optional durable `money` omitted when zero, and presence-aware cell instance sockets via `has_sockets` + `socket0/1/2` including explicit zero), malformed fail-closed validation (non-zero sockets without `has_sockets` reject), deterministic JSON, and backup/restore/crash-temp operator hooks keyed by account login + character id. It also freezes a sibling durable same-account mall FileStore (`mall.json` beside the safebox store directory, distinct `.mall-*.json` crash-temp prefix) with the same presence-aware cell sockets/attributes, deterministic JSON, and login + character id keying; mall snapshots omit warehouse password/money so safebox backup/restore empty-dir checks stay unchanged.
- `internal/minimal` freezes both ordinary no-frame/no-mutation/no-persistence storage guards and the authored `anti_safebox` / `safebox_reject_message` info-chat feedback path through the normal session harness, including active merchant-window and active-exchange-shell teardown before that feedback is delivered. Open-presentation `anti_save` `SAFEBOX_CHECKIN` is a silent mutation reject besides the owned `ITEM_SET.anti_flags` projection; closed presentation and death-floor attempts stay fail-closed with no frames. It also freezes the player-death-floor variant where those same storage-facing requests stay silent and non-mutating after practice-mob retaliation has already driven the selected owner to `0` HP, including the `SAFEBOX_CHECKIN` case that would otherwise be allowed to emit authored `anti_safebox` feedback while alive. The bootstrap `/open_safebox` / `/close_safebox` presentation seam is owned here as well: `/open_safebox [1..3]` remains the no-password lab opener and emits self-only `GC::SAFEBOX_SIZE` (plus rematerialized in-range `SAFEBOX_SET` rows from the durable same-account safebox FileStore), remembers the same-socket open flag (with omitted size defaulting to `1` on first open and reusing the remembered size on later idempotent refresh), warehouse `open_safebox` `INTERACT` emits `ShowMeSafeboxPassword` and `/safebox_password` opens on match or emits `SAFEBOX_WRONG_PASSWORD` / malformed info-chat, `/safebox_change_password` persists a durable password change with success/wrong-password info chat without opening presentation, `/close_safebox` / `/safebox_close` clear that flag with self-only `CHAT_TYPE_COMMAND` `CloseSafebox` while keeping durable cells on disk and clearing only the presentation map on Leave/teardown, and exchange `START` requester/partner busy rejects observe that open flag with the already-owned merchant busy-window chat strings. Accepted open-presentation `SAFEBOX_CHECKIN` freezes inventory removal + quickslot sync + durable `SAFEBOX_SET`, including reconnect/restart reopen rematerialize, exchange-shell close-on-success for non-displayed sources, and fail-closed no-frame rejection when the source carried cell is currently exchange-displayed. Accepted open-presentation `SAFEBOX_CHECKOUT` freezes durable safebox removal + carried empty-cell `ITEM_SET` / compatible `ITEM_UPDATE`, inventory+safebox persistence, reopen without the checked-out row, exchange-shell close-on-success for non-displayed destinations, and fail-closed no-frame rejection when the destination carried cell is currently exchange-displayed. Accepted open-presentation `SAFEBOX_ITEM_MOVE` freezes whole-stack same-session relocate into an empty safebox cell and compatible same-`vnum` merge under template `max_count`, plus partial-count empty-destination split with new item-identity allocation and compatible partial merge, emitting self-only `SAFEBOX_DEL` + `SAFEBOX_SET` for whole-stack success or dual `SAFEBOX_SET` for partial success without inventory/quickslot/gold/account mutation, including the TMP4 inventory-window wire and explicit `WindowSafebox` tooling path for packed positions, closed/out-of-range/unsupported-window/incompatible fail-closed coverage, and exchange-shell close-on-success. Compatible partial-merge remainder presence clone is owned (`TestSafeboxPartialMergeRemainderItemClonesPresenceIndependently`, `TestGameRuntimeSafeboxItemMovePartialMergePreservesInstanceSocketsAndAttributes`); empty-destination split remainder independence is owned (`TestSafeboxPartialSplitRemainderItemClonesPresenceIndependently`, `TestGameRuntimeSafeboxItemMovePartialSplitPreservesInstanceSocketsAndAttributes`). Accepted check-in/out/item-move success also freezes merchant-window auto-close with self-only `GC::SHOP END` before refresh frames (SHOP before exchange when both shells are active). `TestPveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn` now also deposits authored drop-table `reward_gold = 60` with `/safebox_money_save` on the first unlocked warehouse open, hits the same-session `/safebox_password` reopen-cooldown reject after that close, then reopens through authored `Warehouse` `INTERACT` + `/safebox_password` (`SAFEBOX_SIZE` size `2` / rematerialized `SAFEBOX_MONEY_CHANGE` `60`) after reconnect / `QuestGuide` re-unlock instead of lab `/open_safebox`, then `/safebox_money_withdraw 60` restores carried gold before check-in, size-2 `SAFEBOX_ITEM_MOVE` occupancy of cell `5` (`0 -> 10` fail-closed), checkout from cell `5`, and sell. Lab `/open_mall [1..3]` now owns the first same-socket mall open presentation: self-only `GC::MALL_OPEN` plus rematerialized in-range `MALL_SET` from durable same-account mall FileStore cells (`size * 5` capacity; omitted size defaults to `1`; out-of-range `/open_mall 4` stays fail-closed with no talking-chat fallthrough), `/close_mall` / `/mall_close` clear only the presentation flag without deleting durable cells, and accepted open-presentation `CG::MALL_CHECKOUT` freezes mall-cell removal plus carried empty-cell `ITEM_SET` / compatible `ITEM_UPDATE` via already-owned `SafeboxCheckoutItem`, dropping that mall cell so reopen (including after reconnect / process restart) does not rematerialize it (`TestGameRuntimeMallCheckoutWhileOpenMovesItemToCarriedInventory`, `TestGameRuntimeMallCheckoutMergesCompatibleDestination`). Accepted open-presentation same-window `CG::ITEM_MOVE` / `WindowMall` freezes whole-stack empty-destination relocate through the already-owned safebox relocate helper, emitting self-only `MALL_DEL` + destination `MALL_SET` and rematerializing the destination cell on later `/open_mall` (`TestGameRuntimeMallItemMoveWhileOpenRelocatesWholeStack`); closed-mall, mixed-window, occupied-destination, oversize-count, and death-floor mall `ITEM_MOVE` stay fail-closed with no frames (`TestGameRuntimeMallItemMoveWithoutOpenOrBadCellsFailsClosedWithoutMutation`, `TestGameRuntimeMallItemMoveFailsClosedAtDeathFloorWithoutMutation`). Closed-mall and death-floor `MALL_CHECKOUT` stay fail-closed with no frames. Durable same-account mall FileStore rematerialize after process restart is owned beside already-owned lab `/open_mall` `MALL_OPEN` + `MALL_SET` and accepted `MALL_CHECKOUT` (`TestGameRuntimeMallCellsSurviveProcessRestartRematerializeOnOpen`, `TestGameRuntimeMallCheckoutSurvivesProcessRestartWithoutRematerialize`, `TestGameRuntimeMallDoesNotLeakForeignCharacterRowsOnSameAccount`). Mall password change, cash-shop purchase, mall money, NPC mall open, and mall check-in remain deferred.
