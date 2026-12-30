# Character Position and Change Speed Bootstrap

This note freezes the first owned stance/position presentation path and the server movement-speed refresh codec for `go-metin2-server`.

It sits next to:
- `combat-normal-attack-bootstrap.md`
- `player-stun-bootstrap.md`
- `visible-world-bootstrap.md`

## Scope

This slice owns the fixed server-to-client packet shapes plus the first deliberately narrow runtime emission policy for client-originated sit/stand requests.

The first packet is:
- name: `CHARACTER_POSITION`
- direction: server -> client
- phase: `GAME`
- header: `0x020B`
- payload length: `5`
- status: documented and codec-owned in `internal/proto/world`

Payload layout:
1. `uint32 vid` (little-endian)
2. `uint8 position`

The second packet is:
- name: `CHANGE_SPEED`
- direction: server -> client
- phase: `GAME`
- header: `0x0218`
- payload length: `6`
- status: documented and codec-owned in `internal/proto/world`

Payload layout:
1. `uint32 vid` (little-endian)
2. `uint16 moving_speed` (little-endian)

## Relationship to existing packet families

The server `CHARACTER_POSITION` packet in this note is deliberately separate from the client-originated `CHARACTER_POSITION` guard documented in `combat-normal-attack-bootstrap.md`:
- client -> server `CHARACTER_POSITION` uses header `0x0A60` and a one-byte position payload,
- server -> client `CHARACTER_POSITION` uses header `0x020B` and names the visible actor `vid` plus the position byte.

`CHANGE_SPEED` is likewise a compact presentation refresh for one visible actor's moving speed. The current movement path remains owned by `MOVE`, `SYNC_POSITION`, `CHARACTER_ADD`, `CHAR_ADDITIONAL_INFO`, and `CHARACTER_UPDATE`. Sit/stand still reuses that already-owned bootstrap `moving_speed` on the stance presentation seam. Successful same-map chase, homeward, return-step, and live spawn-backed operator/runtime position-only `MOVE` also reuse that same default on retained-viewer companions; this is still not a second movement simulation, sit/walk table, or speed formula.

Player `MOVE` emission freeze: on accepted owner-originated same-map `MOVE`, the immediate owner reply carries the existing `MOVE_ACK` first and exactly one `GC CHANGE_SPEED(selected_vid, moving_speed=150)` second. Each retained live visible peer that receives the existing player `MOVE` also receives exactly one `CHANGE_SPEED` for that player immediately afterward. Old-only and new-only AOI viewers retain their existing delete and add choreography, without a speed companion; zero-HP and out-of-visibility peers receive none. This refreshes the already advertised bootstrap value without changing position, duration or visibility formulas. Transfer-triggering `MOVE` returns its existing rebootstrap/WARP burst instead, with no movement speed companion; rejected requests (including zero-HP owners and open private-shop hosts) emit neither acknowledgement nor companion. This is a presentation refresh, not a walk/sit table or a claim about speed changing numerically.

Accepted same-map `SYNC_POSITION` returns its existing selected-character acknowledgement followed by exactly one self-only `CHANGE_SPEED(selected_vid, moving_speed=150)`. Peer sync and visibility frames remain unchanged, without a peer speed companion. Rejected, zero-HP, stale-session and transfer-trigger attempts add no speed frame; transfers keep their existing burst. Persistence and visibility rebuilding remain unchanged.

## Current runtime rule

The current Go runtime accepts only the smallest legacy-compatible stance presentation subset on client `CHARACTER_POSITION` (`0x0A60`) ingress:
- `position = 0` (`POSITION_GENERAL`) is treated as a stand/general presentation request,
- `position = 3` (`POSITION_SITTING_CHAIR`) is accepted as a conservative sit request and normalized onto the currently owned ground-sit presentation,
- `position = 4` (`POSITION_SITTING_GROUND`) is treated as a ground-sit presentation request,
- any other position byte, including the battle-position byte, still fails closed with no response.

When accepted in `GAME`, the socket must still own its live shared-world session, and the selected live character must exist and be above the bootstrap `0`-HP floor. The runtime emits exactly one self `GC CHARACTER_POSITION(selected_vid, position)` frame and queues the same frame to currently visible live peers through the existing shared-world visibility seam. Chair and ground-sit requests both publish `position = 4` because the first clean-room server-owned rendering policy deliberately avoids chair placement/chair-object semantics and reuses the already-visible ground-sit carrier.

The same accepted stance transition also emits one `GC CHANGE_SPEED(selected_vid, moving_speed)` using the already-owned bootstrap `CHARACTER_ADD` / `CHARACTER_UPDATE` default `moving_speed = 150`. The owner receives that companion on the pending self-frame path. Currently visible live peers receive the same companion immediately after the queued `GC CHARACTER_POSITION` on the existing visibility seam. That companion is a presentation refresh of the speed the client already received on enter-game, not a sit/walk table, buff, stun, knockdown, skill, equipment, or chase/homeward speed formula.

One successful same-map pending-frame chase step that already queues retained-viewer `MOVE` now also queues one `GC CHANGE_SPEED(actor_vid, moving_speed=150)` to those same retained live viewers, using the already-owned static-actor `CHARACTER_ADD` / `CHARACTER_UPDATE` default. The companion is delivered on that same pending-frame flush after the chase `MOVE` (and after any same-flush delayed-retaliation frames), does not invent a second scheduler, pathfinding, pack AI, or cross-map `MOVE` / `GC WARP`, and does not change engagement / selected-target ownership. Viewers already at the bootstrap `0`-HP floor stay skipped.

One successful same-map pending-frame homeward step that already queues retained-viewer `MOVE` now also queues one `GC CHANGE_SPEED(actor_vid, moving_speed=150)` to those same retained live viewers, using that same already-owned static-actor default. The companion is delivered on that same pending-frame flush after the homeward `MOVE`, does not invent a sit/walk table, buff, authored chase-speed formula, second scheduler, pathfinding, pack AI, or cross-map `MOVE` / `GC WARP`, and does not preserve engagement or selected-target ownership. Viewers already at the bootstrap `0`-HP floor stay skipped.

A successful operator `POST .../homeward-step` likewise queues the existing homeward companion for each live retained viewer as part of the operation, after its `MOVE`, using the same bootstrap speed. Removed and newly visible viewers retain delete and add/info/update respectively; zero-HP viewers remain skipped. Rejected steps queue no companion. Automatic homeward, return-step and operator-position updates retain their own existing paths; no cross-map MOVE/WARP or new speed formula is implied.

One successful same-map pending-frame return-step that already queues retained-viewer `MOVE` now also queues one `GC CHANGE_SPEED(actor_vid, moving_speed=150)` to those same retained live viewers, using that same already-owned static-actor default. The companion is delivered on that same pending-frame flush as the next server frame after that return-step `MOVE`, does not invent a sit/walk table, buff, authored chase-speed formula, second scheduler, pathfinding, pack AI, or cross-map `MOVE` / `GC WARP`, and still releases engagement / selected-target ownership. Cross-map return-step stays without `CHANGE_SPEED`. Viewers already at the bootstrap `0`-HP floor stay skipped.

One successful same-map exact return-home that changes coordinates queues one `GC CHANGE_SPEED(actor_vid, moving_speed=150)` immediately after its retained-viewer `MOVE`, using the existing static-actor default. Persistence, engagement and target release, and AOI add/delete remain unchanged. Already-at-home, failed persistence, cross-map return, newly visible or removed viewers, and viewers at zero HP receive no companion. Automatic and one-step return behavior remains unchanged. No new speed formula, pathfinding, warp, or client packet header is introduced.

One successful live spawn-backed same-map operator/runtime position-only update that already queues retained-viewer `MOVE` also queues exactly one `GC CHANGE_SPEED(actor_vid, moving_speed=150)` immediately after that `MOVE` to those same live retained viewers. It reuses the static-actor `CHARACTER_ADD` / `CHARACTER_UPDATE` default and the existing update persistence, engagement release, selected-target clear, and AOI membership transition. Old-position-only viewers still receive `CHARACTER_DEL`, newly visible viewers still receive add/info/update, and zero-HP viewers remain skipped. No companion is queued on rejected/failed updates, no-position-change updates, presentation refreshes, dead/non-spawn actors, or cross-map updates. This is not the separate homeward/return-step executor, a sit/walk table, buff, authored chase-speed formula, or cross-map `MOVE` / `WARP`.

The session starts in the general/standing presentation state. A request that repeats the already active presentation state is accepted as a no-op and emits no self or peer frames, including no `CHANGE_SPEED`. This mirrors the observed standup/sitdown guard shape from the behavior oracle and avoids stale duplicate stance spam while still letting a later opposite transition publish the expected update.

This is presentation-only for now:
- it does not persist stance to account or content snapshots,
- it does not mutate selected combat target, runtime HP, normal-attack cadence, retaliation timers, inventory, points, or static/non-player actor state,
- accepted normal attacks continue to use `TARGET`, optional `DAMAGE_INFO`, `PLAYER_POINT_CHANGE`, `DEAD`, and target clear according to the combat docs,
- movement and sync continue to use the existing move/sync acknowledgement and peer fanout families,
- player death/restart and non-player death/respawn do not add extra stance packets unless a later slice freezes that companion.

Unsupported battle-mode, speed-buff, slow, haste, stun, knockdown, skill, equipment, sit/walk tables, or authored chase-speed formulas stay out of scope. Combat hits, death, restart, respawn, skill, and item/equipment still do not emit `CHANGE_SPEED`; movement exceptions include the self-only sync refresh, the owner and retained-peer same-map player `MOVE` refresh and retained-viewer companions on successful same-map chase, homeward, return-step, exact return-home, and live spawn-backed operator/runtime position-only updates above.

## Non-goals

This slice does not freeze:
- the semantic meaning of every `position` byte beyond `0`, `3`, and `4`,
- persisted stance state,
- battle-mode transitions,
- speed formulas, buffs, debuffs, equipment speed effects, sit/walk tables, or authored mob chase/leash speed values beyond the bootstrap default,
- compatibility-grade choreography around stun, knockdown, skills, or projectile combat.

## Success definition

After this slice:
- `internal/proto/world` can encode and decode `GC CHARACTER_POSITION(vid, position)` exactly,
- `internal/proto/world` can encode and decode `GC CHANGE_SPEED(vid, moving_speed)` exactly,
- wrong-header and invalid-payload frames fail closed at the codec layer,
- accepted client `CHARACTER_POSITION(position=0|4)` emits self + visible-peer `GC CHARACTER_POSITION(selected_vid, position)` without mutating combat state,
- that same accepted stance transition also emits one `GC CHANGE_SPEED(selected_vid, moving_speed=150)` to the owner and one matching companion to currently visible live peers, using the already-owned bootstrap `CHARACTER_ADD` / `CHARACTER_UPDATE` default,
- accepted client `CHARACTER_POSITION(position=3)` emits the same ground-sit presentation as `position=4`, including the same self and peer `CHANGE_SPEED` companion,
- duplicate stand/sit requests are accepted no-ops with no repeated presentation frame and no `CHANGE_SPEED`,
- selected owners already at the bootstrap `0`-HP floor fail closed before any self or peer stance presentation frame and before any `CHANGE_SPEED`,
- unsupported position bytes still fail closed through the existing combat/targeting ingress guard,
- accepted same-map owner `MOVE` emits `MOVE_ACK` then exactly one self `CHANGE_SPEED(selected_vid, moving_speed=150)`; retained live visible peers receive their `MOVE` then exactly one matching speed companion, while transfer/rejected `MOVE` and old/new-only, zero-HP or out-of-visibility peers receive no speed companion,
- combat hits, death, restart, respawn, skill, and item/equipment still do not emit `CHANGE_SPEED`,
- one successful same-map chase `MOVE` also emits one retained-viewer `GC CHANGE_SPEED(actor_vid, moving_speed=150)` using the already-owned static-actor default,
- one successful same-map homeward `MOVE` also emits one retained-viewer `GC CHANGE_SPEED(actor_vid, moving_speed=150)` using that same default,
- one successful same-map return-step `MOVE` also emits one retained-viewer `GC CHANGE_SPEED(actor_vid, moving_speed=150)` using that same default,
- one live spawn-backed same-map operator/runtime position-only `MOVE` also emits one retained-viewer `GC CHANGE_SPEED(actor_vid, moving_speed=150)` immediately after `MOVE` using that same default,
- later movement/combat presentation slices can start from tested packet shapes rather than guessing these layouts.
