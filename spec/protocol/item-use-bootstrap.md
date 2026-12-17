# Item-use bootstrap

This document freezes the first owned item-use contract for `go-metin2-server`.

The goal is intentionally narrow:
- define exactly one consumable-only vertical before broader gameplay scripting exists
- freeze one tiny client-originated item-use ingress without pretending the full legacy item-use family is already frozen
- make the first point-changing item path explicit enough that RED tests can pin it down and the minimal runtime can implement it without widening scope

It does **not** yet define the full legacy item-use surface.

The authored item-template snapshot boundary that feeds this runtime path is documented separately in `item-template-store-bootstrap.md`. In particular, malformed snapshots and snapshots with unknown JSON fields fail closed rather than booting while silently ignoring unowned item metadata. Durable account snapshots are likewise guarded on save: carried inventory and equipment item instances must validate, so zero-count or otherwise malformed persisted item state cannot be written back as an authoritative account snapshot.

## Shield direct-use contract freeze

Direct `ITEM_USE` and `/use_item` additionally accept the existing shield wear address, INVENTORY cell 100 (90 + wear index 10), only for an otherwise valid non-equippable `use_effect` template already occupying shield. Apply the existing worn-cell guards, point and persistence rules, partial `ITEM_UPDATE` and final `ITEM_DEL`; worn-cell quickslots remain untouched. Empty, locked, duplicate and malformed occupancy, death floor, stale ownership, failed persistence and reconnect follow the existing worn-cell contract. No other wear cell, equippable template, effect, header or peer appearance behavior is introduced. This freeze extends the earlier enumerations below.

## Approved worn direct-use batch (contract freeze)

In addition to weapon and unique1/unique2, direct `ITEM_USE` and `/use_item` accept exactly these existing INVENTORY wear cells: body 90, head 91, shoes 92, wrist 93, neck 95, ear 96, arrow 99, and costume-hair 110. Each uses the existing non-equippable `use_effect` rules, point mutation and item refresh, with worn quickslots unchanged even on last-stack removal. Empty, duplicate, malformed and locked occupancy, floor, invalid/equippable templates and all existing guards remain fail-closed. Persistence failure rolls back; stale sessions remain self-local and cannot change the authoritative owner; reconnect restores the persisted result. No additional peer appearance update, packet, effect, or other wear cell is authorized. The batch extends the older enumerations below, which describe the prior three-cell baseline.

## Scope

This first contract applies only to:
- the currently selected character already in `GAME`
- one carried-inventory consumable path
- worn-cell companions weapon (`94`), unique1 (`97`), unique2 (`98`) and the approved eight-cell batch above
- self-only point/state change and item refresh
- existing direct-use peer effect and the narrow weapon-removal appearance update below

It does **not** extend to world drops, merchants, quest-scripted items, or remaining worn cells such as head.

## First owned ingress seam

The first owned item-use ingress remains bootstrap-scoped and deliberately narrow:
- the older bootstrap slash seam `/use_item <slot>` through the existing `CHAT(TALKING)` command path still remains valid
- the first owned client-originated item-use request packet is now `ITEM_USE` with framed header `0x0501`
- `ITEM_USE` currently carries only one packed `TItemPos` payload: `window_type:uint8`, `cell:uint16` (little-endian)
- accepted client-originated `ITEM_USE` now has a self-only server echo packet, also named `ITEM_USE`, with framed header `0x0512`; its payload is `TItemPos cell`, `character_vid:uint32`, `victim_vid:uint32`, and `vnum:uint32` in little-endian order
- the packet-ingress echo is emitted before the existing point/item/placeholder refresh burst; the older slash `/use_item <slot>` harness remains a test/debug seam and does not synthesize that packet-only echo
- carried inventory slots remain valid live runtime inputs (`cell < 90`)
- the first worn-cell companion still accepts the unique1 equipment cell in the legacy combined inventory namespace: `window_type = INVENTORY`, `cell = 90 + 7` (`97`); `/use_item 97` and packet `ITEM_USE` share that same unique1 address
- the second worn-cell companion now also accepts unique2: `window_type = INVENTORY`, `cell = 90 + 8` (`98`); `/use_item 98` and packet `ITEM_USE` share that same unique2 address
- weapon is the third companion: `window_type = INVENTORY`, `cell = 90 + 4` (`94`); `/use_item 94` and packet `ITEM_USE` share that address
- the player mutation boundary rejects every other slot outside carried inventory, unique1, unique2 and weapon before template effects are applied; head and extended cells remain fail-closed

The client source also exposes a separate drag-to-item packet family, `ITEM_USE_TO_ITEM`:
- framed header `0x0506`
- payload is exactly two packed `TItemPos` values: `source_pos` then `target_pos`
- each packed `TItemPos` remains `window_type:uint8`, `cell:uint16` little-endian

The first owned live `ITEM_USE_TO_ITEM` use case is intentionally only stack-on-stack consolidation:
- source and target must both be carried inventory positions (`cell < 90`)
- source and target must be different occupied slots with the same `vnum` and different item instance IDs
- empty source, empty target, and same-cell source/target requests fail closed before any ordinary use-effect fallback
- the minimal session/runtime packet path freezes same-cell `ITEM_USE_TO_ITEM` as a no-frame/no-mutation rejection, including unchanged persisted inventory and quickslots
- the source template must resolve to a valid stackable carried-item template with non-zero `max_count`
- the minimal session/runtime packet path now freezes missing source-template metadata as a no-frame/no-mutation rejection for drag-to-item stack consolidation, leaving persisted inventory and quickslots unchanged even when the live source/target stacks otherwise match
- the minimal session/runtime packet path now freezes equippable templates with an authored `equip_slot` as no-frame/no-mutation rejections for drag-to-item stack consolidation, matching the existing player mutation boundary guard
- the resolved source template `vnum` must match the live source stack `vnum`; a mismatched template is treated like unresolved/malformed metadata and fails closed
- the template-authored `max_count` must fit the currently owned one-byte item refresh count range (`<= 255`) because `ITEM_SET` / `ITEM_UPDATE` expose count as `uint8` in this bootstrap packet family; the minimal session/runtime packet path now freezes an over-`uint8` runtime template max as a no-frame/no-mutation rejection even if such a malformed template is injected after store validation
- templates with authored `anti_stack = true`, `anti_get = true`, `anti_drop = true`, `anti_give = true`, or `anti_sell = true` are rejected for drag-to-item stack consolidation even when the live stacks otherwise match; the minimal session/runtime packet path now freezes authored `anti_stack` and `anti_get` as no-frame/no-mutation rejections with carried stacks and item quickslots unchanged
- templates with authored job/sex/empire restrictions for the selected character (`anti_warrior`, `anti_assassin`, `anti_sura`, `anti_shaman`, `anti_male`, `anti_female`, `anti_empire_a`, `anti_empire_b`, or `anti_empire_c`) are rejected for drag-to-item stack consolidation even when the live stacks otherwise match
- templates with authored `min_level` above the selected character's current persisted `level` are rejected for drag-to-item stack consolidation even when the live stacks otherwise match
- the live source stack must have non-zero count, must not already exceed the template-authored `max_count`, and must validate as a well-formed carried inventory item even when the merge will remove it entirely
- the target stack must have non-zero count and free capacity under that `max_count`; already-full targets fail closed without source, target, quickslot, or persisted-state mutation
- the runtime moves as many source items as fit into the target stack
- if the source stack fits completely, the response burst is `ITEM_DEL(source)`, `ITEM_UPDATE(target)`, then zero or more `QUICKSLOT_DEL` frames for item quickslots referencing the removed source carried cell
- the minimal session/runtime packet path now freezes that full-merge burst and the persisted account snapshot: source stack removed, target stack refreshed with the merged count through the count-only update family, the target `ITEM_UPDATE` projects presence-aware destination sockets/attributes via ordinary `EffectiveSockets` / `EffectiveAttributes` (instance presence including explicit zero wins over template; omitted instance keeps template fallback; source presence is discarded by the merge), all item quickslots for the removed source cell deleted in deterministic quickslot-position order, non-item quickslots with the same byte slot preserved, and target item quickslots left stable even when source and target cells both had item quickslot bindings before the merge (`docs/plans/2026-09-05-item-use-to-item-merge-preserve-instance-sockets-attributes.md`)
- selected-character job/sex/empire anti-flag and min-level templates are frozen through the normal minimal session/runtime packet path as no-frame/no-mutation rejections, so these template-authored restrictions are enforced before any stack consolidation or normal `use_effect` fallback
- the min-level runtime coverage explicitly preserves both carried stacks and item quickslots unchanged when the source/target stack metadata would otherwise be merge-compatible
- only item quickslots are removed and persisted; skill/command quickslots that happen to carry the same byte slot value stay unchanged
- if the target has only partial room, the source slot is refreshed with its remainder and the target slot is refreshed at its template `max_count`; both count-only refreshes project presence-aware instance sockets/attributes via ordinary `EffectiveSockets` / `EffectiveAttributes` (source remainder keeps an independent clone of source presence including explicit zero; destination presence including explicit zero wins over template and discarded source presence; omitted instance keeps template fallback)
- the minimal session/runtime packet path now freezes that partial-merge burst and persisted account snapshot too: source and target counts are updated, both cells emit `ITEM_UPDATE` with presence-aware instance sockets/attributes rather than copying template display arrays onto the instances, the source item quickslot is preserved because the source stack remains occupied, and target item quickslots are also preserved because the target cell remains occupied by the same item instance with only its count changed
- count-only partial refreshes use the existing `ITEM_UPDATE` packet shape for both changed carried cells, project presence-aware instance sockets/attributes via ordinary `EffectiveSockets` / `EffectiveAttributes`, and do not rewrite source, target, or unrelated non-item quickslots
- the normal `use_effect` path is not executed for this drag-to-item request, even when the source item also has a consumable template
- if an active bootstrap exchange-window shell is open on the same socket, an accepted stack consolidation closes that display shell first: the requester receives one self-only `GC::EXCHANGE END` before the item/quickslot merge refresh frames, the paired peer receives one queued `GC::EXCHANGE END`, and no exchange item/gold transfer or finalization result is produced
- drag-to-item stack consolidation does not mutate live or persisted gold; it remains a non-point, non-currency item-stack operation
- if the account-store write fails after an otherwise-valid full or partial stack consolidation, live inventory and quickslots roll back, no success frames are emitted, and the persisted account snapshot remains unchanged

Incompatible targets, empty source/target slots, out-of-carried-range source or target cells, same-cell source/target requests, same source/target item instance IDs, duplicate live occupancy of the source or target carried cell, equipped cells, locked source or target items, malformed source or target item snapshots (including zero-ID source or target snapshots), zero-count source or target stacks, non-stackable templates, equippable templates with an authored `equip_slot`, anti-stack/anti-get/anti-drop/anti-give/anti-sell templates, selected-character job/sex/empire/min-level restricted templates, missing templates, template/source-`vnum` mismatches, over-template-max source stacks, over-template-max target stacks, already-full targets, selected characters at the bootstrap zero-HP floor, and templates whose `max_count` exceeds the current one-byte item refresh count range fail closed with no frames and no mutation.
The runtime also rejects empty source/target slots, source/target cells outside the carried inventory range, same-cell source/target requests, same or zero source/target item instance IDs, duplicate live occupancy of the source or target carried cell, malformed source or target item snapshots, zero-count source or target stacks, template/source-`vnum` mismatches, source/target `vnum` mismatches, non-stackable templates, equippable templates with an authored `equip_slot`, authored `anti_stack = true`, `anti_get = true`, `anti_drop = true`, `anti_give = true`, or `anti_sell = true` templates, authored job/sex/empire/min-level restrictions for the selected character, selected characters at the bootstrap zero-HP floor, over-template-max source or target stacks, and template `max_count` values above `255` at the player mutation boundary itself, so these guards do not depend only on the minimal session handler pre-check. The player mutation boundary applies drag-to-item consolidation against a cloned carried-inventory snapshot and only swaps it into live state after both the source-side and target-side updates validate, so late source-side or target-side validation failures cannot leave a partially removed source or partially incremented target stack behind.
The minimal session/runtime harness also freezes the bootable packet-path guards through the normal `ITEM_USE_TO_ITEM` packet path: duplicate live occupancy of the source or target carried cell, locked source or target stacks, missing, invalid, source-`vnum`-mismatched templates, and different target-`vnum` stacks, non-stackable templates, equippable templates with an authored `equip_slot`, anti-stack/anti-get/anti-drop/anti-give/anti-sell templates, and selected-character job/sex/empire/min-level restricted templates leave inventory and quickslot snapshots unchanged even when source and target live stacks otherwise share the same `vnum`. Same item instance IDs remain frozen at the player mutation boundary, and file-backed account/login-ticket snapshots now reject duplicate per-character item instance IDs before such malformed state can become authoritative in the minimal session harness. Already-full targets, over-template-max source stacks, over-template-max target stacks, and over-`uint8` template `max_count` values are likewise frozen through both the player mutation boundary and minimal session packet path as no-frame/no-mutation rejections.
When no runtime handler is installed, the default game-flow handler still rejects the packet silently/fail-closed.

For the first owned packet ingress, the runtime only accepts:
- `window_type = INVENTORY`
- carried inventory `cell < 90`, weapon worn cell `94`, unique1 worn cell `97`, or unique2 worn cell `98`

Any other `TItemPos` currently fails closed. Weapon, unique1 and unique2 are the only owned worn-cell exceptions; head and every other wear index stay fail-closed.

## First consumable prototype

Exactly one consumable shape is frozen here:
- supported source surface: carried inventory, plus weapon, unique1 and unique2 worn-cell companions
- the runtime resolves the consumed slot through file-backed item-template metadata keyed by that item's `vnum`
- only non-equippable templates with a valid `use_effect` payload are currently eligible for the ordinary consumable `/use_item <slot>` / `ITEM_USE` path, including weapon, unique1 and unique2
- worn occupancy does not rewrite the item-template catalog: authored `equip_slot` plus `use_effect` remains invalid at the store boundary, so these worn-cell paths use a catalog-valid non-equippable `use_effect` template already occupying that cell; normal weapon templates remain ineligible
- weapon, unique1 and unique2 last-stack consume do not retarget or delete item quickslots; carried last-stack quickslot cleanup stays carried-only
- one dedicated non-consumable companion is now also owned for carried ordinary shop bag `50200` and silk bag `71049`: those vnums open the private-shop setup UI through self-only `CHAT_TYPE_COMMAND` frames without requiring `use_effect` and without debiting inventory (`docs/plans/2026-08-28-myshop-bag-use-openprivateshop-pricelist.md`, companion notes in `npc-shop-transaction-bootstrap.md`)
- templates with an authored `equip_slot` are rejected for direct consumable use even if they also carry a valid `use_effect`, so equipment metadata cannot accidentally execute the consumable point-effect path
- templates with authored `confirm_when_use = true` plus a valid non-equippable `use_effect` follow the ordinary direct consumable success path after the client-local confirm dialog; `confirm_when_use` is not a server ack/second-packet protocol in this bootstrap (`docs/plans/2026-08-22-item-use-confirm-when-use-ordinary-path.md`). Existing transfer / selected-character / `use_reject_message` guards still apply before mutation; `quest_use` / `quest_use_multiple` / `applicable` remain fail-closed
- templates with authored `quest_use`, `quest_use_multiple`, or `applicable` metadata are rejected for direct consumable use even if they also carry a valid `use_effect`, so quest/applicable item families stay fail-closed until their dedicated flows are owned; the same template-authored `use_reject_message` feedback contract applies when those guarded templates provide text
- when template-authored `use_reject_message` feedback is returned while a same-socket merchant window is open, the runtime first closes that local merchant presentation shell with self-only `GC::SHOP END`; when the requester is paired in the bootstrap exchange shell, it also closes that exchange presentation shell with self `GC::EXCHANGE END` and one queued peer `GC::EXCHANGE END` before the rejection chat. These teardown frames clear presentation state only and still do not consume the item or mutate points, inventory, quickslots, gold, exchange displays, merchant state, ground handles, or persistence.
- templates with authored job/sex/empire restrictions for the selected character (`anti_warrior`, `anti_assassin`, `anti_sura`, `anti_shaman`, `anti_male`, `anti_female`, `anti_empire_a`, `anti_empire_b`, or `anti_empire_c`) are rejected before point effects or stack mutations are applied; when the same template authors non-empty `use_reject_message`, the runtime returns that text as one self-only `CHAT_TYPE_INFO` rejection instead of the older silent no-frame path
- templates with authored `min_level` above the selected character's current persisted `level` are rejected before point effects or stack mutations are applied; when the same template authors non-empty `use_reject_message`, the runtime returns that text as one self-only `CHAT_TYPE_INFO` rejection instead of the older silent no-frame path
- templates with authored transfer/trade guards (`anti_stack`, `anti_get`, `anti_drop`, `anti_give`, or `anti_sell`) are rejected for this direct consumable path too, so bound/untransferable bootstrap templates cannot be consumed through `ITEM_USE` while other item mutation paths treat them as restricted; when the same template authors non-empty `use_reject_message`, the runtime returns that text as one self-only `CHAT_TYPE_INFO` rejection instead of the older silent no-frame path
- selected characters at the bootstrap zero-HP floor are rejected before point effects or stack mutations are applied; the minimal session/runtime packet path now freezes zero-HP `ITEM_USE` as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged
- locked carried stacks are rejected before point effects or stack mutations are applied; the minimal session/runtime packet path now freezes locked `ITEM_USE` as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged
- duplicate live occupancy of the requested carried cell is rejected before point effects or stack mutations are applied; the player mutation boundary and minimal session/runtime packet path now freeze duplicate-slot `ITEM_USE` as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged
- that `use_effect` payload currently owns:
  - the point target index (`point_index`)
  - the point-change packet `type` (`point_type`)
  - the per-consume signed delta (`point_delta`)
  - the stack units consumed per accepted use (`consume_count`, default `1` when omitted)
  - the optional self-only visual effect (`special_effect_type`) emitted through the `SPECIAL_EFFECT` packet when authored
  - the temporary self-only placeholder text (`info_message` when authored, otherwise the older `message` fallback)
- the current seeded bootstrap consumable template still uses `vnum = 27001`, `point_index = 1`, `point_type = 1`, default `consume_count = 1`, `point_delta = 50`, and `message = consume:27001:+50`; it omits `info_message`, so the runtime preserves the older fallback placeholder text for the built-in snapshot

`use_effect.point_delta` is now signed for the runtime contract: positive values increase the selected point, and negative values decrease it. The first negative-delta slice remains self-only and template-backed; it does not introduce buffs, poison, cooldowns, or peer-visible effects.

This is intentionally the first template-backed consumable prototype, not the final quest-scripted or compatibility-grade item-use system.

The general carried-stack contract that this consumable now depends on lives in `item-stack-bootstrap.md`.
That companion document owns merge/new-slot/fail-closed placement semantics for template-driven carried items.

## Success path

When `/use_item <slot>` or `ITEM_USE(TItemPos{window = INVENTORY, cell = slot})` targets a carried inventory slot, weapon cell `94`, unique1 cell `97`, or unique2 cell `98`, whose item resolves to a valid template-backed `use_effect` with enough live stack count for the authored `consume_count`:

1. the runtime decrements the stack by exactly `template.use_effect.consume_count` when it is authored, or by `1` when it is omitted, while preserving the carried-stack bounds frozen in `item-stack-bootstrap.md`
2. the selected character's live `Points[point_index]` changes by exactly the signed `point_delta`
3. the updated selected-character snapshot must be persisted before the new live state is committed
4. if an active bootstrap exchange-window shell is currently open on the same socket, the server first closes that display shell with `GC::EXCHANGE END` to the requester and queues the paired peer's `GC::EXCHANGE END` before delivering the item-use frames. This clears exchange presentation state only; it does not add exchange transfer or finalization semantics.
5. the server emits a deterministic self-only item-use response burst. For the packet ingress, the burst starts with `ITEM_USE` echo (`0x0512`) whose `cell` is the consumed inventory cell, whose `character_vid` and `victim_vid` are both the selected character `VID`, and whose `vnum` is the consumed item template `vnum`; the older slash harness omits this packet-only echo.
6. after the optional exchange close and packet-ingress echo, both ingress seams emit the remaining frames in this order:
   1. `PLAYER_POINT_CHANGE`
   2. item refresh for that same consumed slot (carried cell, weapon `94`, unique1 `97`, or unique2 `98`)
   3. zero or more `QUICKSLOT_DEL` frames for item quickslots that referenced the removed carried slot, only when a carried stack reaches zero; worn last-stack consume does not emit this cleanup
   4. one self-only `SPECIAL_EFFECT` delivery when `use_effect.special_effect_type` is non-zero
   5. one self-only `CHAT_TYPE_INFO` delivery acting as the temporary text placeholder

## Frozen self-only refresh semantics

`PLAYER_POINT_CHANGE` for the first consumable path must use:
- `vid = selected character vid`
- `type = template.use_effect.point_type`
- `amount = template.use_effect.point_delta`
- `value = updated Points[template.use_effect.point_index]`

For the current seeded bootstrap consumable template this still means:
- `type = 1`
- `amount = 50`
- `value = updated Points[1]`

The item refresh for the consumed slot must use the existing owned item family:
- if the stack remains non-zero after consume, emit `ITEM_UPDATE(slot)` with the decremented `count`
- if the consumed stack reaches zero, emit `ITEM_DEL(slot)`
- unique1 uses the same refresh family against the legacy combined equipment cell `97`; a unique1 remainder stays equipped on unique1, and a unique1 last stack emits `ITEM_DEL` for that worn cell without carried-slot quickslot cleanup
- unique2 uses the same refresh family against the legacy combined equipment cell `98`; a unique2 remainder stays equipped on unique2, unique1 occupancy is left unchanged, and a unique2 last stack emits `ITEM_DEL` for that worn cell without carried-slot quickslot cleanup
- weapon uses the same refresh family at cell `94`; a remainder stays on weapon and a last stack emits `ITEM_DEL` without carried-slot quickslot cleanup. For direct packet ingress only, after successful persistence a last-stack removal queues exactly one existing projected `CHARACTER_UPDATE` to currently visible live eligible peers; partial stacks, rejected uses, stale sessions and failed saves do not fan out. Registry appearance and recipient selection are one visibility transition: a peer entering before it receives the update, while a peer entering after it receives the new bootstrap without a redundant update. Late entry and reconnect use the resulting persisted appearance. No additional packet or new use eligibility is introduced.

The minimal session/runtime packet path now freezes partial-stack `ITEM_USE` with template-authored output: `ITEM_USE` echo, `PLAYER_POINT_CHANGE`, `ITEM_UPDATE` for the already-known carried cell's decremented count, then the template-authored `CHAT_TYPE_INFO` placeholder. The slash harness keeps the same sequence without the packet-only echo. That count-only `ITEM_UPDATE` projects presence-aware instance sockets/attributes via ordinary `EffectiveSockets` / `EffectiveAttributes` (instance presence including explicit zero wins over template; omitted instance keeps template fallback) while only the stack count changes, and the remainder keeps an independent presence clone so later writes cannot alias the pre-use live inventory pointer (`docs/plans/2026-09-05-item-use-partial-remainder-preserve-instance-sockets-attributes.md`). The persisted account snapshot keeps the item instance in the same carried slot with the decremented count and independent presence-aware fields (including explicit zero; omit→omit), persists the updated point value, and leaves both item and non-item quickslots for that still-occupied cell unchanged. The same burst applies when the template-authored `point_delta` is negative: `PLAYER_POINT_CHANGE.amount` carries the negative delta and `value` carries the decreased signed point value. When `use_effect.consume_count` is greater than one, the same count-refresh rule applies after subtracting that authored count exactly.

The minimal session/runtime packet path now freezes last-stack `ITEM_USE` with template-authored output: `ITEM_USE` echo, `PLAYER_POINT_CHANGE`, `ITEM_DEL`, every item-only `QUICKSLOT_DEL` in deterministic quickslot-position order, then the template-authored `CHAT_TYPE_INFO` placeholder. The slash harness keeps the same sequence without the packet-only echo. The persisted account snapshot removes the consumed stack, persists the updated point value, deletes all item quickslots that referenced the removed carried cell, and preserves non-item quickslots that carry the same byte slot value.

If the consumed stack reaches zero, any selected-character item quickslots referencing that carried inventory cell are removed and refreshed with self-only `QUICKSLOT_DEL` frames immediately after `ITEM_DEL` and before the placeholder info chat. Skill and command quickslots that carry the same byte value are not affected. This ordering is frozen for both the older `/use_item <slot>` chat seam and the owned `ITEM_USE` packet ingress; the packet ingress simply prepends its `ITEM_USE` echo before `PLAYER_POINT_CHANGE`.

When authored, `use_effect.special_effect_type` emits one self-only `SPECIAL_EFFECT` packet after the item refresh / quickslot cleanup portion of the successful-use burst and before the text placeholder. The packet is documented in `item-use-special-effect-bootstrap.md`; it targets the selected character `VID` and does not add timed buff state, peer-visible area effects, or general effect scripting.

The temporary self-facing text placeholder remains intentionally chat-backed in this slice:
- one self-only `CHAT_TYPE_INFO`
- `vid = 0`
- deterministic message text from `template.use_effect.info_message` when it is non-empty
- if `info_message` is omitted, deterministic fallback text from `template.use_effect.message`

For the current seeded bootstrap consumable template this still means `consume:27001:+50` because the built-in fallback snapshot does not author `info_message`. Authored template snapshots can now keep the internal effect/debug token in `message` while exposing a different player-facing placeholder through `info_message`. Both `message` and `info_message` are rejected at the item-template store/runtime-load boundary when they contain embedded NUL bytes so the self-only chat placeholder cannot be silently truncated.

This text placeholder remains even when a template-authored `SPECIAL_EFFECT` is emitted so the bootstrap path still gives deterministic QA/debug feedback for the exact authored consumable metadata that executed.

## Failure rules

The first consumable path must fail closed when any of these are true:
- the slot is empty
- the slot's `vnum` does not resolve to a valid non-equippable item template with a valid `use_effect` for direct `ITEM_USE`; `ITEM_USE_TO_ITEM` reuses the template's stack metadata only and does not require or execute `use_effect`
- the resolved template `vnum` does not match the live carried item `vnum`; the player mutation boundary treats mismatched template metadata as fail-closed for both direct `ITEM_USE` and `ITEM_USE_TO_ITEM`
- the resolved template carries an authored `equip_slot`; for `ITEM_USE_TO_ITEM`, this is frozen by player-boundary and packet-path tests as a transfer guard even when source and target stacks otherwise match
- the carried live item snapshot is malformed under the bootstrap item-instance validation rules, including zero-count stacks
- the carried live item is locked
- the requested carried cell has duplicate live item occupancy
- the carried live item stack count already exceeds the resolved template-authored `max_count`; the minimal session/runtime packet path freezes this as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged
- the carried live item stack count is lower than the authored `use_effect.consume_count`; the minimal session/runtime packet path freezes this as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged
- the resolved template `max_count` exceeds the current one-byte item refresh count range (`> 255`); the player mutation boundary and minimal session/runtime packet path both freeze this as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged even if such malformed metadata is injected after store validation
- applying the template-authored `use_effect.point_delta` would overflow or underflow the current signed 32-bit point-value range exposed by the bootstrap `PLAYER_POINT_CHANGE` path; the minimal session/runtime packet path freezes both positive overflow and negative underflow as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged for otherwise-eligible direct use, while guarded templates with authored `use_reject_message` emit that rejection text before any point delta is considered because no effect is applied
- the selected character is at the bootstrap zero-HP floor; the minimal session/runtime packet path freezes this as no-frame/no-mutation behavior with inventory, quickslots, and point values unchanged
- the resolved template carries an authored job/sex/empire anti flag for the selected character; for direct `ITEM_USE` / `/use_item`, when the template authors non-empty `use_reject_message`, the rejection emits exactly one self-only `CHAT_TYPE_INFO` with that text, otherwise it preserves the older no-frame rejection
- the resolved template carries an authored `min_level` above the selected character's current persisted `level`; for direct `ITEM_USE` / `/use_item`, when the template authors non-empty `use_reject_message`, the rejection emits exactly one self-only `CHAT_TYPE_INFO` with that text, otherwise it preserves the older no-frame rejection
- the resolved template carries authored `confirm_when_use = true` without a valid ordinary consumable `use_effect` path (for example missing/invalid effect, equippable template, or other owned fail-closed gates such as `quest_use` / `applicable`); when `confirm_when_use` is present with a valid `use_effect`, the ordinary success path above applies instead of rejecting for confirmation
- the resolved template carries authored `quest_use`, `quest_use_multiple`, or `applicable` metadata; the minimal session/runtime packet path freezes these as no-mutation behavior with inventory, quickslots, point values, and successful-use placeholder chat unchanged until later quest/applicable item flows are owned; when the template authors non-empty `use_reject_message`, the rejection emits exactly one self-only `CHAT_TYPE_INFO` with that text, otherwise it preserves the older no-frame rejection
- the resolved template carries an authored `anti_stack`, `anti_get`, `anti_drop`, `anti_give`, or `anti_sell` guard; for direct `ITEM_USE` / `/use_item`, when the template authors non-empty `use_reject_message`, the rejection emits exactly one self-only `CHAT_TYPE_INFO` with that text, otherwise it preserves the older no-frame rejection; for `ITEM_USE_TO_ITEM`, the packet path freezes these as no-frame/no-mutation transfer guards rather than chat-emitting drop/pickup policy
- the item is not in carried inventory and is not occupying weapon, unique1 or unique2
- the request uses any `TItemPos` outside the current carried-inventory subset plus weapon `94`, unique1 `97` and unique2 `98`
- unique1 is empty, duplicate-occupied, locked, or occupied by a vnum that does not resolve to a valid non-equippable `use_effect` template
- unique2 is empty, duplicate-occupied, locked, or occupied by a vnum that does not resolve to a valid non-equippable `use_effect` template
- weapon is empty, duplicate-occupied, locked, or occupied by a vnum that does not resolve to a valid non-equippable `use_effect` template
- head and every other worn cell besides weapon, unique1 and unique2 remain fail-closed
- frame construction fails
- snapshot persistence fails

Failure behavior in this bootstrap slice:
- no partial live mutation may remain committed
- the selected runtime must roll back to the pre-use snapshot
- no peer-facing gameplay packets are emitted; the one owned exception is presentation-only exchange teardown when an active bootstrap exchange shell is closed before template-authored `use_reject_message` feedback

## Persistence boundary

The first consumable path extends the existing M3 selected-character save-back boundary:
- `inventory` must reflect the decremented or removed stack
- `quickslots` must reflect any item quickslot deletion caused by a last-stack removal
- `points` must reflect the updated `Points[template.use_effect.point_index]` (currently `Points[1]` for the seeded bootstrap consumable)
- the save/commit path remains atomic from the perspective of the selected runtime
- if that account-store write fails, live inventory/quickslot/point state rolls back, no success frames are emitted, and the persisted account snapshot remains unchanged

The first `ITEM_USE_TO_ITEM` stack-consolidation path uses the same non-point selected-character save-back boundary:
- `inventory` must reflect the full-merge or partial-merge result
- `quickslots` must reflect any item quickslot deletion caused by a full-merge source-cell removal
- if that account-store write fails for either a full merge or a partial merge, live inventory/quickslot state rolls back, no success frames are emitted, and the persisted account snapshot remains unchanged

This slice still does **not** introduce separate buff-state stores, quest-state stores, or cooldown persistence.

## Stale post-reclaim isolation

If a socket already lost live shared-world ownership because another session reclaimed the same selected character:
- `/use_item <slot>` or `ITEM_USE` may still return the same self-local point/item/info burst to that stale socket
- `ITEM_USE_TO_ITEM` may still return self-local item/quickslot refresh frames to that stale socket for a compatible stack consolidation request
- stale item-use mutations must not persist updated `points`, `inventory`, or `quickslots`
- stale drag-to-item consolidation must not replace the replacement live owner's exact-name loopback inventory snapshot
- the minimal session/runtime harness now freezes stale partial-stack `ITEM_USE` after ownership reclaim as self-local only: the stale socket can still receive its own `PLAYER_POINT_CHANGE`, `ITEM_SET`, and info-chat frames, while persisted points/inventory/quickslots remain unchanged and the replacement live owner can still consume from the original authoritative stack
- the minimal session/runtime harness now freezes stale full-stack `ITEM_USE_TO_ITEM` after ownership reclaim as self-local only: the stale socket can still receive its own `ITEM_DEL`, target `ITEM_UPDATE`, and source item `QUICKSLOT_DEL` frames, while persisted inventory/quickslots and the replacement live owner's loopback inventory snapshot remain unchanged
- the minimal session/runtime harness also freezes stale partial-stack `ITEM_USE_TO_ITEM` after ownership reclaim as self-local only: the stale socket can still receive its own source and target `ITEM_UPDATE` frames, while persisted inventory/quickslots and the replacement live owner's loopback inventory snapshot remain unchanged
- if that stale socket later closes, a fresh reconnect/bootstrap must still reload the authoritative persisted `points`/`inventory`/`quickslots` state rather than the stale socket's local divergence
- no peer-facing packets are emitted from that stale socket for these bootstrap item-use paths

This keeps the first item-use seams consistent with the current reconnect/reclaim ownership contract without widening them into final duplicate-session gameplay semantics.

## Explicit non-goals

This first item-use bootstrap contract does **not** yet freeze:
- quest item scripting
- timed buffs
- equipment enchanting
- drag-to-world use semantics
- runtime `ITEM_USE_TO_ITEM` effects beyond the first carried stack-on-stack consolidation case
- area effects or peer-visible FX
- general-purpose multi-effect template execution beyond the first point-change shape
- heal-over-time, poison, or buff stacking rules
- broader legacy item-use packet subfamilies beyond this first carried-slot request

## Success definition

With the first implementation slice landed, the repository can now say:
- the first owned item-use vertical is no longer undefined
- exactly one template-backed consumable shape is frozen and implemented before broader gameplay scripting begins
- `/use_item <slot>` and the first owned client-originated `ITEM_USE` packet now both mutate the first carried template-backed consumable in the bootstrap minimal runtime
- the same two ingress seams also mutate weapon (`94`), unique1 (`97`) and unique2 (`98`) when that cell holds a catalog-valid non-equippable `use_effect` template; remaining worn cells such as head stay fail-closed, and catalog `equip_slot` plus `use_effect` stays invalid
- the self-only consumable outputs are explicit and exercised: `PLAYER_POINT_CHANGE`, `ITEM_SET`/`ITEM_DEL`, last-stack `QUICKSLOT_DEL`, and one `CHAT_TYPE_INFO` placeholder effect
- the first live `ITEM_USE_TO_ITEM` runtime case now reuses the carried-stack merge path for compatible same-`vnum` inventory stacks, persists the merged inventory, refreshes already-known cells with count-only `ITEM_UPDATE` that projects presence-aware instance sockets/attributes (destination-wins on the target; independent source-remainder clone on partial merge), and deliberately avoids falling back to the normal consumable `use_effect`
- the selected-character writeback still preserves the existing atomic persistence and rollback boundary for both direct `ITEM_USE` and `ITEM_USE_TO_ITEM`, including focused save-failure coverage for full and partial drag-to-item merges
- `internal/minimal` freezes account-store save failure for full-merge and partial-merge `ITEM_USE_TO_ITEM` as no-frame/no-mutation rollbacks with live and persisted inventory/quickslots unchanged
- the composed PvE vertical authoring fixture now authors `27001.use_effect` (`point_type=1`, `point_index=1`, `point_delta=50`, `message=consume:27001:+50`, `special_effect_type=1`) instead of relying on the missing-file bootstrap fallback; `TestPveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn` packet-binds an item quickslot to that bought last stack plus an unrelated skill quickslot that shares the same byte payload, packet-uses the stack after `QuestResetGuide`, emits last-stack `QUICKSLOT_DEL` only for the potion binding, the template-authored self-only HP-up-red `SPECIAL_EFFECT` after the item refresh, and persists the `+50` HP change. After authored sword `SHOP SELL` and CubeMaster `/cube make`, the same composed proof `/close_cube`s then packet-uses the cube-granted last stack with that same ordered visual effect and no `QUICKSLOT_DEL` (`docs/plans/2026-09-07-pve-vertical-authored-cube-grant-use.md`). The dedicated NPC-service CubeMaster proof now also authors that same `special_effect_type=1` on imported `27001`, then `/close_cube`s and packet-uses the cube-granted last stack with the same ordered visual effect and no `QUICKSLOT_DEL` (`docs/plans/2026-09-08-npc-service-authored-cube-grant-use.md`). Combat retaliation in that composed loop remains live-only, so ITEM_USE persist applies the authored delta onto the previous persisted HP rather than copying live HP. Shop-only templates without `use_effect` stay fail-closed (`TestPveVerticalTemplateBackedUseAndEquipFailClosedWithoutAuthoredMetadata`, `TestRuntimeUseItemRejectsMissingUseEffectWithoutMutation`)
