# World Topology Bootstrap

This document freezes the first explicit world-topology model used by the bootstrap runtime.

The goal of this slice is narrow:
- stop scattering map and chat-scope rules through `internal/minimal`
- make the current single-process ownership boundary explicit
- route the current visibility and chat scope decisions through one project-owned topology object

## Frozen model

### Local ownership boundary

- one running `gamed` process currently owns one bootstrap channel
- the first explicit local channel id is `1`
- account FileStore snapshots persist each non-empty character's `channel_id` alongside its existing `map_index`; MemoryStore retains the same identity in-process; an omitted `channel_id` in an older snapshot means channel `1`
- an explicitly zero `channel_id`, or channel state on an empty slot, is invalid; non-zero other-channel ids are retained, not silently rewritten to `1`
- login against a process whose local channel differs from any persisted character channel is rejected rather than pretending to route that character to another process; no cross-process lookup is attempted
- accepted bootstrap sessions remain on the already-owned local channel for visibility and chat
- there is no cross-channel routing in this slice

### Effective map identity

- bootstrap character snapshots persist `MapIndex`
- `MapIndex = 0` is normalized to bootstrap map `1` for backward compatibility with older snapshots
- non-zero `MapIndex` values are preserved as-is

### Scope decisions owned by topology

The bootstrap topology now owns these decisions explicitly:

- visible-world sharing requires the same local channel, the same effective `MapIndex`, and the active visibility policy to allow the pair
- local talking chat requires the same visible world and the same non-zero `Empire`
- shout chat requires the same local channel and the same non-zero `Empire`; map does not matter in this slice
- guild chat requires the same local channel and the same non-zero `GuildID`

Party chat, whisper routing, and notice fanout remain process-local in practice because the current bootstrap runtime only owns local sessions inside one `gamed` process.

### Visibility policy

The default visibility policy remains `whole_map`:

- actors on the same local channel and effective `MapIndex` are visible to each other
- this preserves the original bootstrap behavior unless runtime config opts into a narrower policy

`gamed` can also boot with a radius AOI policy:

- `visibility_mode = radius`
- `visibility_radius` must be positive
- `visibility_sector_size` must be positive
- visibility still requires the same local channel and effective `MapIndex`
- the subject and peer must be within `visibility_radius` using an inclusive squared-distance comparison on their current `x/y` positions; sector equality is not required, including across negative-coordinate boundaries
- coordinate differences across the full signed 32-bit range must not overflow the distance comparison; an axis difference greater than the radius is already outside
- the same range decision gates retained-viewer movement fanout as well as visibility entry and exit; it does not change packet shapes or the whole-map default

The first sector helper is a deterministic coordinate utility. Negative coordinates use floor-style division so `-1` with a sector size of `200` remains in sector `-1` instead of collapsing into sector `0`.

### First sector-bucket visibility fanout (opt-in)

- `visibility_mode = sector_bucket` uses the existing positive `visibility_sector_size` setting; zero/negative sizes are rejected at startup. No radius is implied or required. The default remains `whole_map`, and `radius` keeps its existing distance check (its sector size is not a visibility cutoff). The unconfigured `sector` spelling is not an alias.
- Within this local process, a viewer sees a subject only if their effective map indexes and floor-divided `(x, y)` sector coordinates match. Map `0` still aliases map `1`. Two people on opposite sides of a sector edge are not visible even if adjacent; two people anywhere in the same bucket are visible. Negative coordinates follow the existing floor division.
- This is a visibility-policy gate on the existing map-index AOI paths, not a new packet format or a persistent sector index. Existing peer enter/leave/movement and static actor/ground-item visibility fanout uses the same topology gate and keeps its current frames and ordering for admitted viewers. Out-of-sector viewers get no ongoing subject frames; on an edge crossing, the former viewer gets the existing delete and the new viewer the existing add, not a raw movement frame across sectors. Local talking chat follows visible-world scope; shout, guild, party and whisper keep their separate existing scopes.
- `GET /local/runtime-config` reports `visibility_mode = sector_bucket` and the selected sector size; it does not expose or allocate remote channel ownership.

### In-process sector occupancy bookkeeping

The map index also maintains a process-local index of live player and static-actor entity IDs by effective map and floor-divided coordinates. Its fixed bookkeeping sector size is 200 coordinate units, independent of visibility configuration; it is not a protocol or disk format. Map 0 uses the existing effective-map alias. Registration, movement, transfer, static relocation and removal update membership under the map-index lock, with one membership per entity and empty buckets removed. A lookup returns a sorted copy of IDs. Map occupancy and all visibility decisions and fanout remain unchanged; this index does not route channels or emit packets.

Ground-item VIDs are tracked as a separate kind in the same process-local sector bookkeeping, using each live handle's effective map and coordinates. Registration and durable rematerialization add membership only after validation; pickup, despawn, owner removal and clearing remove it. Parking or rebinding an owner does not move a handle. Failed operations must not index nonexistent handles. The index is reconstructed from live handles, never persisted, and does not change visibility, fanout, packet order, ownership, timing or durability.

### Player neighbor candidates

`MapIndex.PlayerNeighborCandidates` is an in-process snapshot returning sorted, unique player entity IDs and a success flag. A nil index, nonpositive radius, or nonpositive sector-size argument fails closed (nil IDs, false); a valid empty result succeeds. Map 0 aliases map 1. The positive sector-size argument validates the caller's radius-policy configuration, but does not resize the fixed 200-unit occupancy index. The lookup includes every occupied bookkeeping sector intersecting the inclusive axis-aligned radius square, including corner sectors and empty-space boundaries; it may return players outside the circle. Bounds use widened integer arithmetic, clamp to the signed 32-bit coordinate domain, and floor-divide by 200, including negatives. Instead of enumerating a potentially enormous sector rectangle, it scans existing occupied buckets under the index lock, so work and result allocation depend on existing index entries, not radius or coordinate magnitude. It filters player membership and deduplicates IDs even if a duplicate membership exists. The snapshot can become stale after the lock is released.

Candidates are not visibility decisions: callers must still apply the existing channel, effective-map and exact-distance policy. This API does not change fanout, defaults, packet formats or routing.

The active runtime topology can be inspected through the loopback-only `GET /local/runtime-config` endpoint on `gamed`, which reports the local channel id and the selected visibility policy parameters.

### Local shard-discovery snapshot

`GET /local/shard-discovery` is a loopback-only, read-only ops endpoint registered alongside `GET /local/runtime-config` on `gamed`. It returns `200` with JSON `{"local_channel_id":1}` (using the actual already-owned nonzero channel id, not a registry or a hard-coded channel). It reads the same runtime snapshot as runtime-config. If that snapshot cannot supply a nonzero id, it returns `503` without a snapshot; it must not manufacture ownership. Non-loopback GET returns `403`, and other methods return `405`. No player, account, channel ownership, routing, or persistent state is changed. The response is neither a list of remote shards nor evidence that another channel exists.

## Why this slice exists

Earlier slices had already frozen map-index world scope and the first chat-scope hardening, but the actual decisions still lived as ad-hoc helper logic in `internal/minimal`.

This slice makes the current bootstrap topology explicit without pretending that the project already has real shard routing or channel ownership transfer. Radius and sector AOI are process-local policy options, deliberately smaller than a final sector/shard visibility system.

That gives the shared-world runtime a stable boundary to build on next:
- topology first
- then relocation/warp contracts on top of topology
- then richer world/runtime ownership after that

## Explicit non-goals

This slice does not yet add:
- inter-channel routing or remote ownership handoff
- a persistent sector occupancy index or a final range-culling world service
- a final client-facing warp packet contract
- global world registries or shard discovery
