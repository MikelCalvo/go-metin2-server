# Shout Chat Bootstrap

This document freezes the first minimal shout-chat behavior for the bootstrap runtime.

The goal of this slice is narrow:
- reuse the existing `CHAT` / `GC_CHAT` packet family
- accept `CHAT_TYPE_SHOUT` in `GAME`
- echo one deterministic `GC_CHAT` shout delivery back to the sender
- queue the same `GC_CHAT` shout delivery to the other connected bootstrap sessions in the same empire
- keep still-connected zero-HP post-floor player-death owners out of that queued shout recipient set
- avoid broadening the slice into real map/channel/range shout semantics yet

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
5. if player A is still connected, belongs to the same empire, and is still shout-deliverable, player A receives the same `GC_CHAT` delivery through the queued server-frame path
6. if player A is still connected and still belongs to the same empire but has already reached the currently owned retaliation-driven `0`-HP floor, queued shout delivery is skipped instead while player B still keeps the normal self echo
7. peers in other empires do not receive that delivery

## Optional per-session cooldown

`METIN2_GAMED_SHOUT_COOLDOWN` is an optional project-owned Go duration
(e.g. `2s`, illustrative only). Unset or empty disables the cooldown; a
nonempty value must parse as a strictly positive duration or gamed startup
fails. There is no default cadence. A session's first valid shout is allowed;
thereafter, until the configured duration has elapsed from the last allowed
shout, a shout produces neither sender echo nor peer frames. At the exact
boundary it is allowed. Suppressed or invalid messages do not extend the
window. Each live session has its own in-memory window; disconnect/reconnect
starts fresh. Other chat kinds and the empire delivery scope are unchanged.
This is not a global rate limit, moderation, ban, or persistence policy.

## Bootstrap simplification

This slice now uses empire as its first real shout scope boundary.

That is still a temporary bootstrap policy only.
It is not yet a claim that real channel, map, or range-based shout semantics already exist.

## Current scope

This slice freezes:
- `CHAT_TYPE_SHOUT` acceptance in `GAME`
- sender echo plus queued fanout to other connected bootstrap sessions in the same empire
- still-connected zero-HP post-floor player-death owners are temporarily excluded from that queued recipient set
- no queued fanout to peers in other empires
- reuse of the same `GC_CHAT` payload shape already used for local chat
- `Name : message` formatting in the payload text

It does not yet freeze:
- real shout range rules beyond the current empire boundary
- channel or map scoping
- broader anti-spam rules beyond the optional cooldown above
- operator/notice distinctions
