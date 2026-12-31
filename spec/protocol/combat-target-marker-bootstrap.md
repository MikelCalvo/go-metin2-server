# Combat Target-Marker Bootstrap

This note freezes the owned server target-marker packet shapes for `go-metin2-server` and the narrow runtime emission policy: self-only `TARGET_CREATE_NEW` after accepted non-zero client `TARGET`, self-only `TARGET_UPDATE` on an already-selected actor's same-map chase step and after an accepted same-map owner `MOVE` or `SYNC_POSITION` that retains the selection, and self-only `TARGET_DELETE` on explicit clear, movement/sync loss, operator invalidation, first-hit engagement invalidation or same-map return-home/return-step invalidation as specified below.

It sits next to:
- `combat-training-dummy-bootstrap.md`
- `combat-normal-attack-bootstrap.md`
- `combat-fly-effect-bootstrap.md`
- `combat-pvp-duel-bootstrap.md`

## Scope

This slice owns the fixed server-to-client target-marker packet codecs plus combat-selection create, selected-target chase location update, and explicit owner clear emission rules.

The packets are map/UI presentation helpers consumed by the game client while already in `GAME`. They stay separate from the current selected-combat-target acknowledgement `TARGET(0x0A10)`, which remains the HP/selection carrier used by accepted target selection and normal attacks.

## Packet shapes

### Server `TARGET_CREATE_NEW` (`0x0A13`)

- direction: server -> client
- phase: `GAME`
- header: `0x0A13`
- payload length: `42`
- total frame length: `46`
- status: documented and codec-owned in `internal/proto/combat`

Payload layout:
1. `int32 id` (little-endian)
2. `target_name[33]` fixed-width NUL-padded string
3. `uint32 vid` (little-endian)
4. `uint8 type`

The currently owned type labels are:
- `0` = none / unspecified
- `1` = location target
- `2` = character target

Encoding requires the name to fit the fixed 33-byte field with a terminating NUL; a 32-byte name is accepted and a 33-byte name is rejected.

### Server `TARGET_UPDATE` (`0x0A11`)

- direction: server -> client
- phase: `GAME`
- header: `0x0A11`
- payload length: `12`
- total frame length: `16`
- status: documented, codec-owned in `internal/proto/combat`, and emitted once as a self-only companion on one successful same-map selected-target chase step and once after an accepted same-map owner `MOVE` or `SYNC_POSITION` that retains a valid selected marker

Payload layout:
1. `int32 id` (little-endian)
2. `int32 x` (little-endian)
3. `int32 y` (little-endian)

### Server `TARGET_DELETE` (`0x0A12`)

- direction: server -> client
- phase: `GAME`
- header: `0x0A12`
- payload length: `4`
- total frame length: `8`
- status: documented and codec-owned in `internal/proto/combat`; emitted for successfully queued selected markers on explicit owner clear, movement/sync range or visibility loss, operator invalidation, first-hit engagement invalidation, and successful same-map return-home/return-step invalidation

Payload layout:
1. `int32 id` (little-endian)

## Clean-room evidence summary

Client-source inspection of the TMP4-compatible client shows game-phase handlers for the target-marker family:
- `TARGET_CREATE_NEW` creates a minimap/target marker by id, name, optional actor `VID`, and type.
- `TARGET_UPDATE` updates a marker location by id and coordinates.
- `TARGET_DELETE` removes the marker by id.

The same client dispatch table keeps these packets separate from the selected-target HP packet `TARGET(0x0A10)`. Combat target selection continues to return `TARGET(0x0A10)` as the HP acknowledgement; create/update/delete companions use the pending self-only presentation path and do not replace the combat HP carrier.

## Operator/runtime invalidation contract

When an already-owned operator/runtime removal or in-place actor update clears the selected dummy and queues `TARGET(0, 0)`, queue exactly one self-only `TARGET_DELETE` for its successfully queued marker immediately after that clear. Preserve the existing actor teardown/refresh, target-clear and engagement-release order. A markerless or unselected actor cannot produce a delete; an explicit clear or target death must not duplicate it. An undrained create precedes its delete. This does not add a position marker update, peer/minimap fanout, or a new invalidation rule; other implicit clears remain outside this contract.

## First-hit engagement invalidation contract

When an accepted spawn-backed first-hit engagement clears another session's preselected target, retain its existing `TARGET(0, 0)` clear and queue exactly one self-only `TARGET_DELETE` immediately afterwards only for a successfully created marker on that same target and a live, connected session. A pending create stays ahead of the clear and delete. Failed encoding, dead or disconnected sessions, unaffected selectors and repeated invalidation cannot produce a delete. The attacker and other peers receive no marker frame; damage, aggro and rewards remain unchanged. Other implicit clears remain outside this contract.

## Same-map exact return-home invalidation contract

A successful exact return-home on the same map, including the existing at-home lifecycle reset, queues one self-only `TARGET_DELETE` immediately after its existing selected-target clear for each selection whose marker create was successfully queued. An undrained create remains earlier in that session's queue; retained-viewer `MOVE` and speed frames keep their existing order before the clear. Markerless selections, nonselectors, repeated returns without reselection and failed returns produce no marker delete.

## Same-map return-step invalidation contract

A successful moving same-map return-step, whether manual or due, queues one self-only `TARGET_DELETE` immediately after the existing selection clear only for a live connected selector whose matching marker create was successfully queued. A pending create stays earlier in its queue; retained-viewer `MOVE`, `CHANGE_SPEED`, engagement release and target clear keep their existing order. Unmarked, dead, disconnected or nonselected owners, failed or no-op steps, and repeated steps without reselection produce no delete. No marker update, scheduling change, cross-map choreography, exact return-home change or operator position update is introduced.

## Accepted target-switch contract

An accepted non-zero TARGET switching to a different visible actor queues one self-only TARGET_DELETE for the previous selected marker only if its create was successfully queued. The old delete follows any already pending frames and precedes the new create, even if the new name cannot be encoded. The existing TARGET HP acknowledgement remains unchanged. A markerless previous selection, same-target reselection, or rejected switch produces no switch delete; peers receive no marker frames. Selection, damage and other lifecycle rules remain unchanged.

## Same-socket fresh bootstrap reset contract

On an accepted `/phase_select` departure toward fresh bootstrap, before the existing silent combat reset discards the old selection, queue exactly one self-only `TARGET_DELETE` for the matching successfully queued marker owned by that live socket. A pending create stays before the delete. Markerless selections, failed creates, stale or mismatched ownership, rejected commands and repeated reset do not generate deletes. The existing silent combat reset, phase reply and fresh-world burst retain their ordering; peers receive no marker frames. A new socket cannot inherit or delete the old socket's marker. Death, disconnect, quest and minimap behavior are unchanged.

## Successful transfer invalidation contract

When a successful owned transfer clears a selected combat target, a matching successfully queued marker is deleted exactly once on the owner's pending self-frame path. An undrained create remains before the delete; the existing origin `TARGET(0, 0)`, rebootstrap, visibility and warp order are unchanged. Failed transfers, markerless selections, repeat clears and a fresh socket's reset do not produce this delete; peers receive none. This does not introduce cross-channel migration, new headers, or marker fanout. The distinct same-socket `/phase_select` rule above remains unchanged.

## Current runtime rule

The shipped runtime now emits `TARGET_CREATE_NEW` only on this accepted non-zero `TARGET` seam:

- the session is already in `GAME` with a live selected character above the bootstrap `0`-HP floor
- the request is client `TARGET(0x0A01)` whose `target_vid` is non-zero and is accepted through the existing shared-world combat-target path
- the companion uses already-owned actor fields only: `id = int32(target_vid)`, `target_name` is the actor's current name, `vid = target_vid`, and `type = character`

On that accepted request the owner socket already receives:

1. `GC TARGET(target_vid, current_hp_percent)`

The same accepted selection queues one self-only `GC TARGET_CREATE_NEW` through the pending server-frame path when the actor name fits the fixed marker field. A valid combat actor with a name of 33 or more bytes still receives the selected-target HP ack, but its marker encoder rejects the name and no create is queued. Visible peers receive no marker fanout. An accepted explicit `TARGET(0)` clears the selection without an HP echo and queues exactly one self-only `GC TARGET_DELETE(id = int32(previous_target_vid))` **only if that selection successfully queued a create**. A failed create, including a long-name selection that replaces a previously marked target, cannot invent a delete for the current selection; the prior marked selection is deleted on that switch as specified above. Clearing again without a selected marker queues nothing. A rejected clear (including a dead or non-live owner) must neither clear nor enqueue a delete. No peer receives the delete. A pending create, if not yet drained, precedes its delete. Other invalidation, death, restart, quest and map paths do not create this explicit-clear delete.

When accepted owner `MOVE` or `SYNC_POSITION` takes a previously valid, snapshot-matched selected actor outside visibility or the combat band, the existing owner `TARGET(0, 0)` and engagement release remain unchanged; immediately after that clear, queue one self-only `TARGET_DELETE` if and only if the selected marker was successfully created. A stale selection, an unencodable marker, other invalidation causes, or a repeated clear cannot generate this movement delete. Existing visibility frames precede the clear; an undrained create remains before the delete. Peer movement/visibility frames never include the owner's marker delete.

One successful same-map pending-frame chase step that already queues retained-viewer `MOVE` for an actor the living owner still has selected now also queues exactly one self-only `GC TARGET_UPDATE` to that owner. The update uses the already-created marker id (`id = int32(target_vid)`) and the stepped coordinates (`x`, `y`). It is delivered on that same pending-frame flush after the chase `MOVE` and after any same-flush delayed-retaliation frames, using the owned codec. It does not replace `TARGET(0x0A10)` as the HP carrier, does not emit `TARGET_DELETE`, and does not fan the marker out to peers who can see the chase `MOVE` but do not hold that selection. A chase step with no living selected owner, a stationary complete plan, homeward, return-step, and operator/runtime position `MOVE` still omit `TARGET_UPDATE`. Owners already at the bootstrap `0`-HP floor stay skipped.

The companion is presentation only, not a second combat simulation:

- it does not replace `TARGET(0x0A10)` as the selected-target HP carrier
- it does not mutate selected-target HP, cadence, retaliation, death, respawn, restart, inventory, points, or persistence
- it does not invent PvP/duel, stun, quest/minimap lifecycle, or implicit-clear marker deletes beyond the contracts frozen here
- the chase companion only relocates the marker already created for that selected actor; it does not invent a second chase scheduler, pathfinding, pack AI, or cross-map `MOVE` / `GC WARP`

Unsupported or rejected non-zero `TARGET` requests stay fail-closed with no HP ack and no marker companion.

## Owner MOVE / SYNC_POSITION retained-selection update contract

After an accepted same-map owner client `MOVE` or `SYNC_POSITION` for a living owner, queue exactly one self-only `TARGET_UPDATE(id = int32(target_vid), x, y)` when, after the existing visibility and combat-band check, the owner still holds the same selected actor, that selection's `TARGET_CREATE_NEW` was successfully queued, and the selection still matches the actor's current combat snapshot. `x` and `y` are the selected actor's current coordinates, not the owner's, and are sent even when the actor has not moved. The update is appended to the owner's pending-frame queue after every frame that the same `MOVE` or `SYNC_POSITION` already queued there, so an undrained `TARGET_CREATE_NEW` and any visibility frames precede it. The direct reply (`MOVE` ack and `CHANGE_SPEED`, or the `SYNC_POSITION` ack) is unchanged and never contains the update. Each accepted retaining `MOVE` or `SYNC_POSITION` queues its own update, so repeated movement or repeated sync repeats it.

No update is queued for a markerless selection (including an actor name the marker encoder rejects), an unselected owner, a stale selection, a rejected `MOVE` or `SYNC_POSITION` (owner at the bootstrap `0`-HP floor, open private shop, failed position persistence, a `SYNC_POSITION` that carries no element for the owner's own `vid`) or a transfer `MOVE` / `SYNC_POSITION`. When the `MOVE` or `SYNC_POSITION` takes the selected actor outside visibility or the combat band, the existing `TARGET(0, 0)`, engagement release and conditional `TARGET_DELETE` stay exactly as specified above and the cleared marker is not also updated. Peers receive no update. Target selection, hit results, peer fanout, persistence and other movement or sync behaviour are unchanged.

## Relationship to current combat slices

Current accepted combat behavior stays on the already-owned surfaces:
- target selection and non-lethal hit refreshes continue to use `TARGET(target_vid, hp_percent)`,
- non-lethal hit effects continue to use `DAMAGE_INFO` where already owned,
- zero-HP edges continue to use `DEAD(vid)` plus `TARGET(0, 0)`,
- projectile, PvP, duel, stun, quest, and minimap marker lifecycle remain on their own slices.

This slice adds accepted non-zero `TARGET` → self-only `TARGET_CREATE_NEW`, already-selected same-map chase step → self-only `TARGET_UPDATE`, and the clear, switch, re-entry and transfer invalidation contracts above → self-only `TARGET_DELETE` for the successfully created selected marker. Other clear causes, quest/minimap lifecycle and peer fanout remain deferred.

## Non-goals

This slice does not freeze:
- quest target-marker authoring or lifecycle,
- map/minimap marker gameplay,
- marker fanout policy,
- client-originated target marker requests,
- replacing selected-combat-target `TARGET(0x0A10)` with marker packets,
- using marker packets as combat hit, death, or reward feedback,
- `TARGET_DELETE` on other implicit target clears, death or other lifecycle events,
- emitting `TARGET_UPDATE` on hits, homeward, return-step, or operator position changes.

## Success definition

After this slice:
- `TARGET_CREATE_NEW`, `TARGET_UPDATE`, and `TARGET_DELETE` remain listed in the packet matrix as documented server target-marker packet shapes,
- `internal/proto/combat` can encode and decode their exact fixed-width payloads,
- malformed or wrong-header frames fail closed at the codec layer,
- an accepted non-zero client `TARGET` still returns one self-only `GC TARGET(target_vid, hp_percent)` and queues one self-only `GC TARGET_CREATE_NEW` using the already-owned actor name/VID and `type = character` when the name is encodable (up to 32 bytes),
- one successful same-map chase step for that still-selected living owner queues exactly one self-only `GC TARGET_UPDATE(id = int32(target_vid), x, y)` at the stepped coordinates without replacing the HP carrier,
- one accepted same-map owner `MOVE` or `SYNC_POSITION` that retains a valid selected actor and successfully created marker queues exactly one self-only `GC TARGET_UPDATE(id = int32(target_vid), x, y)` at the actor's current coordinates after the pending frames that `MOVE` or `SYNC_POSITION` already queued; markerless, stale, rejected, zero-HP and range/visibility-loss cases queue none,
- accepted explicit owner `TARGET(0)` after a successfully queued selected non-zero marker queues exactly one self-only `TARGET_DELETE` for that marker id, without an HP echo; unencodable actor names still get HP acks but do not produce a marker or a delete, and repeated or rejected clears do not queue a delete,
- owner movement/sync loss of a previously valid selected marker queues one self-only delete after `TARGET(0, 0)`; stale selections and failed marker creates do not,
- rejected selection, ordinary hits without an affected selector, homeward movement, other implicit clears apart from the contracts above, and unaffected peer sockets still omit marker deletes.
