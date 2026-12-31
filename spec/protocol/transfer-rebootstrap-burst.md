# Transfer Rebootstrap Burst

This document freezes the first owned self-session rebootstrap burst used after a successful bootstrap map transfer.

It sits on top of:
- `bootstrap-map-transfer-contract.md`
- `loading-to-game-bootstrap-burst.md`
- `exact-position-bootstrap-transfer-trigger.md`

Those documents already freeze the structured transfer commit path, the normal enter-game bootstrap burst, and the gameplay-side trigger.
What this document adds is the first explicit answer to a narrower question:

**What does the moved player itself receive on the same game socket after a successful bootstrap transfer commit?**

## Scope

This contract applies only to:
- an already-connected selected bootstrap player in `GAME`
- a transfer that is committed through the current bootstrap runtime
- transfers that move the player from one effective `MapIndex` visibility scope to another
- the current single-process bootstrap runtime on the same encrypted game socket

Today that includes both:
- gameplay-triggered map-transfer slices driven from `MOVE` / `SYNC_POSITION`
- the first service-style NPC `warp` interaction resolved from a visible static actor through `INTERACT`

It does not yet freeze inter-channel migration or a full client loading choreography.

## Current owned self-session contract

When a bootstrap transfer is committed from gameplay today:

1. the normal same-map self reply is suppressed
   - no immediate self `MOVE_ACK`
   - no immediate self `SYNC_POSITION_ACK`
2. the relocated selected-character **transfer rebootstrap burst** follows on that same socket
3. one self-only `GC::WARP` (`0x0306`) closes that reply, after the trailing visibility deltas
4. the burst reuses the owned selected-character bootstrap packet family with the relocated snapshot
5. trailing visibility deltas are appended after that self burst
6. if the moved player had already changed a supported `body`, `weapon`, or `head` item through the owned equip/unequip seam before the transfer, the destination peer-entry burst reuses that latest projected appearance

`GC::WARP` carries the committed destination `x` / `y` plus the advertised login `addr` / `port` of this same process.
It closes the self transfer reply: the relocated character burst and the visibility deltas keep their existing order, and this one self-only frame follows them.
It does not change channel, replay `PHASE(LOADING)` / `PHASE(GAME)`, or replace the rebootstrap burst.
Busy-window close frames that already precede the burst (`GC::SHOP END`, exchange `END`, safebox / cube / private-shop close) still precede both the burst and `GC::WARP`.

When a successful transfer clears a selection with a successfully queued matching combat marker, one self-only `TARGET_DELETE` is queued on the owner's pending frame path. A pending create stays ahead of it. The origin `TARGET(0, 0)` and burst, visibility and warp ordering remain unchanged. Failed transfers, markerless selections, repeated clears and fresh socket resets produce no transfer delete; peer sockets receive none. Same-socket `/phase_select` retains its separate marker-reset contract.

## Self rebootstrap frames

The moved player first receives the relocated selected-character burst in this exact order:

1. `CHARACTER_ADD`
2. `CHAR_ADDITIONAL_INFO`
3. `CHARACTER_UPDATE`
4. `PLAYER_POINT_CHANGE`

`GC::WARP` is not part of that four-frame family. It closes the whole self transfer reply, after the trailing visibility deltas below.

## Trailing visibility frames

Before those destination visibility deltas are computed, the runtime preflights any already-due server-owned non-player lifecycle timers that affect visible static actors: ready respawns are flushed first, then due spawn-group return steps, then due spawn-group homeward steps, then due spawn-group chase steps. This keeps transfer/rebootstrap snapshots aligned with server-owned mob lifecycle state instead of replaying a stale dead, displaced, within-radius, or pre-chase actor and then queueing a duplicate rebuild immediately afterward. Focused coverage owns the already-due homeward MOVE-transfer preflight (`TestNewGameSessionFactoryDueSpawnGroupHomewardStepFlushesBeforeMoveTransferRebootstrap`) beside the return/chase twins.

After the relocated self burst, the moved player currently receives the transfer visibility deltas in this order:

1. one `CHARACTER_DEL` for each peer player that stops being visible from the source map scope
2. then the normal destination-map visibility burst for each peer player that becomes visible:
   - `CHARACTER_ADD`
   - `CHAR_ADDITIONAL_INFO`
   - `CHARACTER_UPDATE`
3. then the static-actor visibility deltas for the moved player itself:
   - one `CHARACTER_DEL` for each source-scope static actor that stops being visible
   - then the normal destination visibility burst for each static actor that becomes visible:
     - `CHARACTER_ADD`
     - `CHAR_ADDITIONAL_INFO`
     - `CHARACTER_UPDATE`
4. then the temporary ground-item visibility deltas for the moved player itself:
   - one `ITEM_GROUND_DEL` for each source-scope pending ground handle that stops being visible
   - then one `ITEM_GROUND_ADD` plus `ITEM_OWNERSHIP` pair for each destination-scope pending ground handle that becomes visible

Same-socket `/restart_here` reuses that add/ownership carrier as a self-only in-place catch-up after static/mob refresh, without source-map `ITEM_GROUND_DEL`, because recovery stays on the same map (`player-restart-here-bootstrap.md`). Same-socket `/restart_town` after a combined last-hit keeps the ordinary transfer teardown (`ITEM_GROUND_DEL`) for the source-map kill-reward handle and rematerializes `ITEM_GROUND_ADD` + `ITEM_OWNERSHIP` only after later source-map relocate-back (`player-restart-town-bootstrap.md`).

This keeps the moved player's own actor bootstrap deterministic while still reusing the existing player, static-actor, and temporary ground-item visibility packet families.

## Example: move from map 1 to map 42

If:
- player A stays visible on source map `1`
- player B is the moved selected character
- player C is already visible on destination map `42`
- static actor D is already visible on destination map `42`
- source-map ground item E is visible before transfer
- destination-map ground item F is visible after transfer

then a successful committed transfer currently produces this self-session result for player B:

1. relocated self burst for B:
   - `CHARACTER_ADD`
   - `CHAR_ADDITIONAL_INFO`
   - `CHARACTER_UPDATE`
   - `PLAYER_POINT_CHANGE`
2. `CHARACTER_DEL` for player A
3. destination visibility burst for player C:
   - `CHARACTER_ADD`
   - `CHAR_ADDITIONAL_INFO`
   - `CHARACTER_UPDATE`
4. destination static-actor visibility burst for D:
   - `CHARACTER_ADD`
   - `CHAR_ADDITIONAL_INFO`
   - `CHARACTER_UPDATE`
5. temporary ground-item transfer deltas:
   - `ITEM_GROUND_DEL` for source-map ground item E
   - `ITEM_GROUND_ADD` for destination-map ground item F
   - `ITEM_OWNERSHIP` for destination-map ground item F
6. self-only `GC::WARP` for the committed destination (`1700,2800` on the advertised login address/port; the example destination map is `42`)

At the same time:
- player A receives `CHARACTER_DEL` for player B
- player C receives the destination visibility burst for player B using B's relocated snapshot
- static actor D does not receive any peer fanout; it is static runtime content projected to the moved player's socket
- if player B had already changed a supported `body`, `weapon`, or `head` item before the transfer, player C sees that latest projected appearance in the `CHAR_ADDITIONAL_INFO` and `CHARACTER_UPDATE` frames of that destination burst

## Same-map transfers

Ordinary same-map `MOVE` / `SYNC_POSITION` that keep the player on the same effective map scope do **not** emit this self-session rebootstrap burst.
That remains a normal same-map movement/sync concern rather than a visible-world transfer concern.

NPC `warp` INTERACT is different: `HandleInteraction` always commits through the transfer helper with rebootstrap enabled, including same-map destinations such as the composed PvE fixture `npc:qa_teleporter` (`470200,964200` on map `1`). Those warps still emit authored informational text (when present), then the self rebootstrap burst, then one self-only `GC::WARP` that closes that reply, even though visibility scope does not change. After that destination the player may still be outside the 300-unit static-actor interaction radius of the source square.

## Why this slice exists

The project now owns:
- the structured transfer commit/preview result
- the shared-world visibility rebuild underneath transfer
- the session-directory routing for live transport hooks
- a reusable selected-character bootstrap builder in `internal/worldentry`

Without this document, the moved player's transfer-visible result would still be split across test expectations and implementation details.

This slice makes the current behavior explicit without overstating progress toward a final warp system.

## Explicit non-goals

This slice still does not freeze:
- a client-chosen warp destination (`CG::WARP` stays fail-closed unless a later policy quotes it)
- `PHASE(LOADING)` / `PHASE(GAME)` replay during transfer
- inter-channel migration
- reconnect/resume semantics across transfer
- portal/script-driven public content loading
- AOI/range/sector visibility beyond the current bootstrap topology
- non-player entity transfer
