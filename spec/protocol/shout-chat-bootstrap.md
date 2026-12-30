# Shout Chat Bootstrap

This document freezes the first minimal shout-chat behavior for the bootstrap runtime.

The goal of this slice is narrow:
- reuse the existing `CHAT` / `GC_CHAT` packet family
- accept `CHAT_TYPE_SHOUT` in `GAME`
- echo one deterministic `GC_CHAT` shout delivery back to the sender
- queue the same `GC_CHAT` shout delivery to other connected bootstrap sessions on the same effective map, local channel and non-zero empire
- keep still-connected zero-HP post-floor player-death owners out of that queued shout recipient set
- add no distance, cooldown or anti-spam rule in this slice

## Covered packets

- `CHAT` client -> server (`0x0601`) with `type = CHAT_TYPE_SHOUT`
- `CHAT` server -> client (`0x0603`) with `type = CHAT_TYPE_SHOUT`

## Working flow

The current bootstrap runtime behavior is:

1. player A and player B are connected in `GAME` and belong to the same empire
2. player B sends `CHAT` with `type = CHAT_TYPE_SHOUT`
3. the server builds one deterministic delivery payload with:
   - `type = CHAT_TYPE_SHOUT`
   - `vid = player B vid`
   - `empire = 0`
   - `message = "PlayerName : original message"`
4. player B receives that `GC_CHAT` delivery directly as the sender echo
5. if player A is still connected, belongs to the same effective map, local channel and non-zero empire, and is still shout-deliverable, player A receives the same `GC_CHAT` delivery through the queued server-frame path, regardless of distance
6. if player A is still connected and still belongs to the same empire but has already reached the currently owned retaliation-driven `0`-HP floor, queued shout delivery is skipped instead while player B still keeps the normal self echo
7. peers on other maps, in other empires or channels do not receive that delivery; missing channel state defaults to the already-owned local channel 1, and map zero aliases bootstrap map 1

## Optional per-session cooldown

The runtime implements the frozen behavior below. See [runtime configuration](../../docs/development.md#bootstrap-shout-cooldown) for the project-owned opt-in setting.

- The cooldown must apply only when an explicit, project-owned duration is
  configured. Without a configured duration it must remain disabled, with no
  default cadence. The configuration interface, value format, and handling of
  invalid configuration are not frozen here.
- With a duration configured, the first valid shout of a live session must be
  allowed. A subsequent valid shout before the duration elapses from the last
  allowed shout must produce neither sender echo nor peer frames. A shout at
  the exact boundary must be allowed. Suppressed or invalid messages must not
  extend the window.
- The window must belong to the live session and must not survive reconnect.
  The implementation must leave other chat kinds and the existing empire scope
  unchanged. Global rate limits, moderation, bans and persistence are out of scope.

## Bootstrap simplification

This process owns channel 1 and rejects persisted characters assigned elsewhere; there is no cross-process routing. Effective map, channel and non-zero empire constrain this bootstrap fanout, not distance or the configured visibility radius.

## Current scope

This slice freezes:
- `CHAT_TYPE_SHOUT` acceptance in `GAME`
- sender echo plus queued fanout to other connected bootstrap sessions on the same effective map, local channel and non-zero empire
- still-connected zero-HP post-floor player-death owners are temporarily excluded from that queued recipient set
- no queued fanout to peers on other maps or in other empires or channels
- reuse of the same `GC_CHAT` payload shape already used for local chat
- `Name : message` formatting in the payload text

It does not yet freeze:
- real shout range rules beyond the current map, channel and empire boundary
- broader anti-spam rules beyond the optional cooldown contract
- operator/notice distinctions
