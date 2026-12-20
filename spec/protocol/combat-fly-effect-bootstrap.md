# Combat Fly-Effect Bootstrap

This note freezes the first owned server fly-effect packet shapes for `go-metin2-server` and a narrow runtime emission policy: `CREATE_FLY` accompanies accepted client `FLY_TARGETING`, bootstrap presentation `USE_SKILL` and `SHOOT`, and a selected-target normal `ATTACK` against a visible combat actor (lethal or not) **after an accepted fly-targeting intent**. Accepted client `FLY_TARGETING`, same-target `ADD_FLY_TARGETING`, `USE_SKILL(skill_vnum = 1)` and `SHOOT(shoot_type = 1)` also queue that same `CREATE_FLY` to currently visible live peers that can see the selected target; accepted primary `FLY_TARGETING` also echoes to the owner and live peers that can see both shooter and target.

It sits next to:
- `combat-normal-attack-bootstrap.md`
- `combat-damage-info-bootstrap.md`
- `non-player-death-respawn-bootstrap.md`

## Scope

This note owns three fixed server-to-client packet codecs plus selected-target `FLY_TARGETING`/`ADD_FLY_TARGETING`, bootstrap presentation `USE_SKILL`/`SHOOT`, and the selected-target armed-hit emission rule (killing and non-lethal).

The packets are:

### `FLY_TARGETING`

- direction: server -> client
- phase: `GAME`
- header: `0x0411`
- payload length: `16`
- status: documented, codec-owned in `internal/proto/combat`, and emitted to the owner and eligible visible live peers

Payload layout:
1. `uint32 shooter_vid` (little-endian)
2. `uint32 target_vid` (little-endian)
3. `int32 x` (little-endian)
4. `int32 y` (little-endian)

An accepted client `FLY_TARGETING` echoes this packet once to the owner socket before the already-owned `CREATE_FLY`. `shooter_vid` is the selected owner's visible VID, `target_vid` is the currently selected combat target, and `x` / `y` are the client request coordinates copied through unchanged. Each currently visible living peer that can see both shooter and target receives the same echo before its existing `CREATE_FLY`; peers that see the target but not the shooter retain their existing `CREATE_FLY` only. Zero-HP or out-of-view peers receive no new echo. Bootstrap presentation `USE_SKILL`, `SHOOT`, ordinary `ATTACK`, and unsupported `FLY_TARGETING` do not emit it.

### `ADD_FLY_TARGETING`

- direction: server -> client
- phase: `GAME`
- header: `0x0412`
- payload length: `16`
- status: documented and codec-owned in `internal/proto/combat`; emitted to the owner and eligible visible live peers for accepted same-selected-target client `ADD_FLY_TARGETING`

Payload layout matches `FLY_TARGETING`:
1. `uint32 shooter_vid` (little-endian)
2. `uint32 target_vid` (little-endian)
3. `int32 x` (little-endian)
4. `int32 y` (little-endian)

An accepted client `ADD_FLY_TARGETING` naming the same currently selected, visible, in-range living combat target returns one `GC ADD_FLY_TARGETING(shooter_vid = owner_vid, target_vid = target_vid, x = request_x, y = request_y)` followed by one `GC CREATE_FLY(type = 0, start_vid = owner_vid, end_vid = target_vid)`. Coordinates are copied unchanged as fallback position, not interpreted as a second target or hit position. A live peer able to see both shooter and target receives the same echo followed by the same `CREATE_FLY`; a live peer seeing the target but not the shooter receives only `CREATE_FLY`. Peer eligibility for both companions is decided from one locked visibility snapshot, and the pair is enqueued together in order. Zero-HP or target-invisible peers receive neither frame. It does not arm a killing-hit fly intent or alter selection, HP, cadence, or damage. Missing selection, zero or mismatched VID, dead/invisible/out-of-range/stale targets, and owners at the zero-HP floor receive no response or peer companions. Repeats independently emit the same pair, not a chained list. Multi-target and chained projectile presentation remain later policy.

### `CREATE_FLY`

- direction: server -> client
- phase: `GAME`
- header: `0x0413`
- payload length: `9`
- status: documented and codec-owned in `internal/proto/combat`

Payload layout:
1. `uint8 type`
2. `uint32 start_vid` (little-endian)
3. `uint32 end_vid` (little-endian)

This first GREEN always uses `type = 0` as the bootstrap projectile presentation. Richer visual type meanings stay deferred. `start_vid` is the selected owner's visible VID; `end_vid` is the currently selected combat target VID.

## Clean-room evidence summary

Client-source inspection of the TMP4-compatible client shows separate game-phase receive handlers for server-originated fly effects:
- `FLY_TARGETING` and `ADD_FLY_TARGETING` both identify a shooter, an optional target, and fallback world coordinates.
- `CREATE_FLY` identifies a fly/effect type plus start and end actor VIDs.

The same source also shows client-originated `FLY_TARGETING` / `ADD_FLY_TARGETING` and `SHOOT` requests from bow-style event handlers. Those client packets are already owned as `GAME` ingress. This note reuses the already-owned `CREATE_FLY` codec on selected-target `FLY_TARGETING`, same-target `ADD_FLY_TARGETING`, bootstrap `USE_SKILL(skill_vnum = 1)`, and bootstrap `SHOOT(shoot_type = 1)`. The `SHOOT` packet carries only `shoot_type`, so the target stays the session's current selection. The accepted targeting seams echo their corresponding server targeting packet with the request coordinates copied as fallback world position.

It does not invent skill resource or cooldown tables, projectile travel duration, hit-timing formulas, a type catalog beyond bootstrap `type = 0`, or a second damage path.

## Current runtime rule

The shipped runtime now emits `CREATE_FLY` on four presentation-only seams that share the same selected-target policy:

- the session is already in `GAME` with a live selected character above the bootstrap `0`-HP floor
- that character currently holds a selected combat target accepted through the existing `TARGET` path
- the request `target_vid` matches that selected target exactly and is still a currently visible in-range combat target
- `CREATE_FLY` names actor VIDs only

The seams are:

1. client `FLY_TARGETING(0x0404)`; the request coordinates are copied into the owner and eligible peer echoes and are not used as hit timing, travel, or a second target
2. client `ADD_FLY_TARGETING(0x0405)` naming that same currently selected target; the request coordinates are copied into its matching owner and eligible peer echoes, with no chain/list state or armed-hit intent
3. client `USE_SKILL(0x0402)` whose `skill_vnum` is the bootstrap presentation value `1`
4. client `SHOOT(0x0403)` whose `shoot_type` is the bootstrap presentation value `1`; the packet has no target field, so the end VID is the already selected combat target

On any accepted request the owner socket receives:

1. `GC CREATE_FLY(type = 0, start_vid = owner_vid, end_vid = target_vid)`

An accepted client `FLY_TARGETING` also returns, on that same owner socket and before the projectile:

1. `GC FLY_TARGETING(shooter_vid = owner_vid, target_vid = target_vid, x = request_x, y = request_y)`

An accepted client `ADD_FLY_TARGETING` instead returns its matching `GC ADD_FLY_TARGETING` echo before its own `CREATE_FLY`; live peers seeing both actors receive the same ordered pair, and target-only live peers receive only the `CREATE_FLY`. Accepted primary `FLY_TARGETING` queues the matching echo to living peers that see shooter and target, and retains the existing `CREATE_FLY` fanout to living peers that see the target. Bootstrap `USE_SKILL(skill_vnum = 1)` and `SHOOT(shoot_type = 1)` each queue only `CREATE_FLY` to currently visible live peers that can already see the selected combat target. Peers already at the bootstrap `0`-HP floor stay skipped. Neither skill nor shoot emits server targeting echoes. The companions are presentation only, not a second combat simulation:

- it does not mutate selected-target HP
- it does not rewrite the selected target
- it does not change normal-attack cadence, retaliation, death, respawn, restart, inventory, points, or persistence
- it does not spend skill points, start a cooldown, or apply hit timing
- it does not emit knockdown or PvP/duel packets
- neither targeting echo replaces `CREATE_FLY`, `DAMAGE_INFO`, `TARGET`, or `DEAD`

Unsupported `FLY_TARGETING` and `ADD_FLY_TARGETING` stay fail-closed: missing selection, `target_vid = 0`, VID mismatch, stale/dead/invisible/out-of-range targets, and zero-HP owners return no frames and leave combat state unchanged. `USE_SKILL` uses the same fail-closed rule, and any `skill_vnum` other than bootstrap presentation `1` also stays fail-closed. `SHOOT` uses the same selected-target rule, and any `shoot_type` other than bootstrap presentation `1` also stays fail-closed. Unarmed or rejected `ATTACK` still do not emit `CREATE_FLY` or a targeting echo; an armed accepted normal hit (killing or non-lethal) emits one `CREATE_FLY` as frozen in the relationship section below and never a targeting echo. Repeating either accepted targeting request emits another corresponding owner and eligible peer echo and owner `CREATE_FLY`; both targeting requests queue peer `CREATE_FLY`. Repeating accepted `USE_SKILL` or `SHOOT` emits another presentation `CREATE_FLY` and still omits targeting echoes; this slice does not own a skill cooldown or a shot cooldown.

## Relationship to current combat slices

Current accepted normal attacks still use the already-owned combat presentation surfaces:
- non-lethal hits use `TARGET(target_vid, hp_percent)` plus `DAMAGE_INFO` according to `combat-damage-info-bootstrap.md`,
- killing hits use `DEAD(vid)` plus `TARGET(0, 0)` before any owned reward feedback,
- content practice-mob retaliation continues to use `PLAYER_POINT_CHANGE` and the current delayed server-frame cadence,
- sitting standalone dummy hits may still queue the owned self-only `STUN` companion.

The armed-hit companion reuses the selected-target visibility/version check before damage: an accepted client `FLY_TARGETING` for the current selection arms **one** subsequent accepted normal hit on that same actor/version. `ADD_FLY_TARGETING` alone does not arm or consume this intent. Explicit target clear, changed selection/version, or session reset discards the intent; stale or dead targets still fail closed. Every accepted normal hit consumes the intent whether it kills or not, so the next hit is unarmed unless the client sends another `FLY_TARGETING`; a rejected or cadence-denied attack consumes nothing and emits nothing.

**Killing hit.** If the armed hit crosses the zero-HP edge it emits one `CREATE_FLY(type=0, start_vid=owner_vid, end_vid=target_vid)` to the owner and queues that same frame once to currently visible live peers that can see the killed actor. On the owner socket the killing fly follows `DEAD(target_vid)`, `TARGET(0, 0)` and the existing killing-hit `DAMAGE_INFO`, and precedes any owned reward. Peer death fanout keeps its existing `DEAD` / optional selected-peer `TARGET` clear / `DAMAGE_INFO` prefix, then the fly is queued after that prefix.

**Non-lethal hit.** If the armed hit leaves the actor alive it emits exactly one identical `CREATE_FLY(type=0, start_vid=owner_vid, end_vid=target_vid)` to the owner after the target `DAMAGE_INFO` and before the owner's retaliation `DAMAGE_INFO` echo, if any. The same frame is queued once to each currently visible live peer that can see the target, after the peer's existing `DAMAGE_INFO` for that hit. `TARGET`, `DAMAGE_INFO`, HP, the `250ms` cadence window and retaliation are unchanged. Spawn-backed owned profiles keep their existing owner order `TARGET`, retaliation `PLAYER_POINT_CHANGE`, target `DAMAGE_INFO`, owner retaliation `DAMAGE_INFO`; the companion is placed directly after the target `DAMAGE_INFO` for the owner and for visible live peers (peers see target `DAMAGE_INFO`, fly, then the owner retaliation echo). A hit whose profile emits no target `DAMAGE_INFO` (for example a spawn-backed profile without retaliation) places the companion directly after `TARGET`, and peers receive only the companion. If that same hit's retaliation drops the owner to the zero-HP floor, the existing death-floor stream is kept: on the owner socket the companion sits directly after the target `DAMAGE_INFO` and before the owner floor `DAMAGE_INFO`, and each currently visible live peer that can see the target receives it once, queued after that peer's existing floor fanout (`DEAD(owner)`, target `DAMAGE_INFO`, owner `DAMAGE_INFO`, then the fly); the floor neither suppresses nor duplicates it, and the intent stays consumed.

Zero-HP or out-of-visibility peers receive no new frame. A plain (unarmed) hit, an ADD-only intent, a hit after a changed selection, or a hit that follows an already-consumed intent never creates a companion, and a killing hit never receives a second one. This does not add hit delay, a second damage path or another targeting echo; chained ADD_FLY_TARGETING, travel duration and visual types beyond type=0 remain deferred.

## Non-goals

This slice does not freeze:
- ranged `SHOOT` gameplay beyond the one presentation-only bootstrap `shoot_type = 1` → `CREATE_FLY` companion,
- skill gameplay beyond the one presentation-only `USE_SKILL(skill_vnum = 1)` → `CREATE_FLY` owner and visible-peer companion; SHOOT peer presentation remains its separate owned path,
- projectile hit timing or travel duration,
- visual effect type meanings beyond bootstrap `CREATE_FLY` `type = 0`,
- multi-target or chained projectile behavior beyond the same-selected-target `ADD_FLY_TARGETING` echo,
- skill damage, resources and cooldowns beyond presentation-only peer fly fanout,
- projectile effects on unarmed hits or unarmed kills, on rejected hits, or a second companion for one armed hit,
- any replacement for `DAMAGE_INFO`, `TARGET`, or `DEAD` as the current combat result surfaces.

## Success definition

After this slice:
- `FLY_TARGETING`, `ADD_FLY_TARGETING`, and `CREATE_FLY` remain listed in the packet matrix as documented server combat/fly-effect packet shapes,
- `internal/proto/combat` can encode and decode their exact fixed-width payloads,
- malformed or wrong-header frames fail closed at the codec layer,
- an accepted client `FLY_TARGETING` against the currently selected visible combat target emits one owner `GC FLY_TARGETING(shooter_vid = owner_vid, target_vid = target_vid, x = request_x, y = request_y)` followed by one `GC CREATE_FLY(type = 0, start_vid = owner_vid, end_vid = target_vid)`; eligible live peers seeing shooter and target receive the same echo before their existing `CREATE_FLY`,
- peers already at the bootstrap `0`-HP floor receive no fly-effect frame; peers outside shooter visibility receive no new echo and retain existing `CREATE_FLY` behavior,
- an accepted client `USE_SKILL` with bootstrap presentation `skill_vnum = 1` against that same selected target emits the same `CREATE_FLY` to the owner and currently visible live peers that can see the target, skipping peers already at the `0`-HP floor,
- an accepted client `SHOOT` with bootstrap presentation `shoot_type = 1` while that same target is selected emits the same `CREATE_FLY` to the owner and currently visible live peers that can see the target, skipping peers at the bootstrap `0`-HP floor,
- that `CREATE_FLY` does not mutate HP, cadence, retaliation, selection, points, inventory, or persistence, and it does not spend skill points or start a cooldown,
- `USE_SKILL` and `SHOOT` queue only `CREATE_FLY` to peers (never a targeting echo), without replacing `DAMAGE_INFO`, `TARGET`, or `DEAD`,
- an accepted same-selected-target client `ADD_FLY_TARGETING` emits exactly one owner `GC ADD_FLY_TARGETING` before one `GC CREATE_FLY` and queues the same ordered pair to live peers seeing both actors, or only the fly to target-only live peers; unmatched or unsupported `ADD_FLY_TARGETING`, other `USE_SKILL` vnums, other `SHOOT` types, and unarmed or rejected `ATTACK` stay fail-closed for fly emission,
- one accepted selected-target normal killing hit after an accepted `FLY_TARGETING` intent emits one owner `CREATE_FLY` after its death/clear/damage prefix and before owned reward and queues one matching fly after the existing death/damage prefix to each currently visible live peer; one accepted selected-target non-lethal normal hit that consumes an armed intent emits exactly one owner `CREATE_FLY` after its `TARGET`/`DAMAGE_INFO` result frames and queues one matching fly after the existing `DAMAGE_INFO` to each currently visible live peer, with zero-HP, out-of-visibility, unarmed, ADD-only, changed-selection, already-consumed, rejected and cadence-denied cases emitting none and a killing hit never gaining a second fly,
- later ranged/projectile/skill slices can start from this tested packet shape and the selected-target rule instead of re-discovering them.
