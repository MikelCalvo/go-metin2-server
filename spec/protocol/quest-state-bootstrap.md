# Quest State Bootstrap

This document freezes the first clean-room quest-state seam for `go-metin2-server`.

It is intentionally **not** a client-visible quest protocol yet. The current slice only owns a small deterministic state primitive that later NPC/service/quest slices can use without inventing a full script runtime first.

## Scope

The current owned surface is limited to `internal/queststate`:

- a file-backed quest-flag snapshot,
- deterministic snapshot canonicalization,
- strict validation of quest identities and flag names,
- one compare-and-set transition primitive for a single character flag,
- one read-only transition preview plus store validation summary and crash-temp cleanup for the same snapshot format,
- one read-only exact-character quest-state snapshot for local operator QA,
- content-bundle import/export/summary inclusion for the same standalone quest-state snapshot,
- the first static-actor `quest_flag` interaction kind that applies one authored compare-and-set transition for the selected character,
- the first spawn-group kill-quest credit descriptor that applies one authored compare-and-set transition for the selected killer after an accepted non-player death edge, optionally gated by a selected-character quest-flag prerequisite,
- the first content-bundle `quest_flag_graphs` overlay that extra-gates a later `quest_flag` writer on the previous writer's authored `quest_to` without a second compare-and-set primitive, new opcode, Lua, GM hook, or persistence store.

This seam supports the first content/NPC path of “interact with an actor once and advance or clear a flag”, plus the first combat-adjacent content path of “kill an authored spawn-backed combatant and advance one selected-killer quest flag”, plus the first authored two-step `quest_flag` graph overlay that keeps a later writer illegal until the earlier writer has applied. The current local operator endpoints can validate, dry-run or mutate through one compare-and-set transition, read back one character's quest flags, and inspect/import/export quest-state rows through authored content bundles. A visible static actor can now call the same primitive through `INTERACT` when its authored definition uses `interaction_kind = "quest_flag"`, and an authored spawn group may also call the same primitive after the accepted killing hit when it carries kill-quest credit fields (including an optional require gate that keeps unmet prerequisites silent). An authored `quest_flag_graphs` row may extra-gate a later `quest_flag` INTERACT on that same mismatch chat without inventing a second CAS API. No client quest packet, reward UI, branching dialog runtime, or quest script exists yet.

## Snapshot shape

The file-backed snapshot shape is:

```json
{
  "flags": [
    {
      "character": "QuestHero",
      "quest_ref": "quest:first_steps",
      "name": "step",
      "value": 1
    }
  ]
}
```

Owned rules:

- missing snapshot file = store-level `not found`, not an implicit live quest runtime,
- missing `flags` collection in an existing JSON object = empty snapshot,
- JSON `null` root or `null` `flags` collection is invalid,
- unknown JSON fields are invalid,
- trailing JSON values are invalid,
- invalid UTF-8 or embedded NUL bytes in authored identifiers are invalid,
- snapshots are saved deterministically sorted by `character`, then `quest_ref`, then `name`,
- duplicate `(character, quest_ref, name)` rows are invalid after trimming.

## Identity rules

This first seam deliberately uses narrow bootstrap identities:

- `character`: non-empty ASCII bootstrap character name (`[A-Za-z0-9_]`), matching the conservative early character-name posture already used elsewhere in the repo,
- `quest_ref`: `quest:<name>` where `<name>` is lower-snake-ish (`[a-z][a-z0-9_]*`),
- `name`: lower-snake-ish quest flag name (`[a-z][a-z0-9_]*`).

The project does not yet own broader quest namespaces, localized quest labels, or legacy quest file names. Those can be added later only with their own tests/docs.

## Flag value rule

A persisted flag row must have `value != 0`.

For transitions, value `0` means “absent / not set”. A transition whose `to` value is `0` deletes the flag row when it is currently present.

This keeps the first snapshot compact and avoids two different representations for the same false/initial state.

## Transition contract

A transition request is:

```json
{
  "character": "QuestHero",
  "quest_ref": "quest:first_steps",
  "flag": "step",
  "from": 0,
  "to": 1
}
```

The owned operation is compare-and-set:

1. normalize and validate the transition identity,
2. normalize and validate the current snapshot,
3. read the current flag value, treating a missing row as `0`,
4. apply the update only when `current == from`,
5. return the canonical next snapshot plus a transition result.

A successful transition returns `applied = true` and preserves `current_value` as the value that matched `from`.

Known failure reasons:

| Reason | Meaning | Mutation |
| --- | --- | --- |
| `invalid_transition` | transition identity or current snapshot is invalid | none |
| `current_value_mismatch` | current flag value did not match `from` | none |

Failed transitions return no mutated snapshot.

The file-backed store now exposes that operation as `ApplyTransition(...)`. It treats a missing committed snapshot as an empty current quest-state snapshot only for the purpose of evaluating the transition, then persists a canonical snapshot only when `applied = true`. Invalid transitions and `current_value_mismatch` results return the current summary without rewriting the snapshot.

`PreviewTransition(...)` uses the same compare-and-set evaluator and response shape without writing the committed snapshot. If the transition would apply, its response summary describes the hypothetical post-transition snapshot. If the transition would fail, its response summary describes the current committed snapshot. A missing committed snapshot is previewed as an empty snapshot, but no store file is created.

## Static-actor quest flag interaction

The first authored NPC/content trigger is `interaction_kind = "quest_flag"` on the existing `INTERACT (0x0501)` static-actor path. Its interaction definition shape extends the ordinary `kind + ref` catalog entry with the transition fields:

```json
{
  "kind": "quest_flag",
  "ref": "quest:first_steps",
  "text": "Quest updated: first_steps.met_guide = 1.",
  "quest_ref": "quest:first_steps",
  "quest_flag": "met_guide",
  "quest_from": 0,
  "quest_to": 1,
  "reward_experience": 0,
  "reward_gold": 0,
  "reward_items": [],
  "consume_items": [],
  "consume_gold": 0,
  "consume_experience": 0
}
```

Owned rules:

- `kind` must be exactly `quest_flag`.
- `ref` is still the interaction-definition identity and must use the existing namespaced lower-snake ref rule.
- `text` is required, UTF-8, NUL-free, and is returned as one self-only `CHAT_TYPE_INFO` acknowledgement after a successful transition.
- `quest_ref` must satisfy the quest-state `quest:<name>` identity rule.
- `quest_flag` must satisfy the lower-snake flag-name rule.
- `quest_from` defaults to `0` when omitted and is the compare-and-set expected value.
- `quest_to` must differ from `quest_from`; `quest_to = 0` clears the flag through the same compare-and-set primitive when the current value matches `quest_from`.
- optional `reward_experience` may be omitted or `0`; when present and non-zero it must fit the bootstrap experience `PLAYER_POINT_CHANGE` carrier (`<= 1<<31-1`) and is granted only after the transition applies.
- optional `reward_gold` may be omitted or `0`; when present and non-zero it must fit the bootstrap gold `PLAYER_POINT_CHANGE` carrier (`<= 1<<31-1`) and is granted only after the transition applies.
- optional `reward_items` is the structured carried-item grant table for successful turn-ins (`0..8` entries). Each entry requires non-zero `item_vnum` and `count` in `1..255`. Content bundles must include a matching item template for every entry, and each count must fit that template (`<= max_count`; non-stackable templates require `count == 1`). The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-reward-item-missing-from-item-templates-bundle.json` is a `quest_flag` turn-in whose `reward_items` references both `27001` and `11200` while `item_templates` only covers `27001`, so `/local/content-bundle/validate` can prove that incomplete present-templates reject without improvising JSON. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-reward-item-without-item-templates-bundle.json` is a `quest_flag` turn-in whose `reward_items` references `27001` with no top-level `item_templates` collection, so `/local/content-bundle/validate` can prove the missing item-template backing reject without improvising JSON. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-reward-item-count-above-stack-limit-bundle.json` is a `quest_flag` turn-in whose `reward_items` references `27001` with `count = 11` while the matching bundled template has `max_count = 10`, so `/local/content-bundle/validate` can prove the over-stack reward count reject without improvising JSON. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-reward-item-count-above-non-stackable-limit-bundle.json` is a `quest_flag` turn-in whose `reward_items` references `11200` with `count = 2` while the matching bundled template is non-stackable with `max_count = 1`, so `/local/content-bundle/validate` can prove the non-stackable reward count reject without improvising JSON.
- scalar `reward_item_vnum` / `reward_item_count` remain a one-entry authoring shorthand that canonicalize expands into `reward_items` and clears; authoring both a non-empty table and non-zero scalars together is invalid.
- optional `consume_items` is the structured carried-item debit table for successful turn-ins (`0..8` entries). Each entry requires non-zero `item_vnum` and `count` in `1..255`. Duplicate vnums are allowed and are summed at runtime. Content bundles must include a matching item template for every entry, and each count must fit that template (`<= max_count`; non-stackable templates require `count == 1`). There is no scalar shorthand for consume items. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-consume-item-missing-from-item-templates-bundle.json` is a `quest_flag` turn-in whose `consume_items` references both `27001` and `11200` while `item_templates` only covers `27001`, so `/local/content-bundle/validate` can prove that incomplete present-templates consume reject without improvising JSON. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-consume-item-without-item-templates-bundle.json` is a `quest_flag` turn-in whose `consume_items` references `27001` with no top-level `item_templates` collection, so `/local/content-bundle/validate` can prove the missing item-template backing reject without improvising JSON. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-consume-item-count-above-stack-limit-bundle.json` is a `quest_flag` turn-in whose `consume_items` references `27001` with `count = 11` while the matching bundled template has `max_count = 10`, so `/local/content-bundle/validate` can prove the over-stack consume count reject without improvising JSON. The checked-in negative fixture `docs/examples/bootstrap-invalid-quest-flag-consume-item-count-above-non-stackable-limit-bundle.json` is a `quest_flag` turn-in whose `consume_items` references `11200` with `count = 2` while the matching bundled template is non-stackable with `max_count = 1`, so `/local/content-bundle/validate` can prove the non-stackable consume count reject without improvising JSON.
- optional `consume_gold` may be omitted or `0`; when present and non-zero it must fit the bootstrap gold `PLAYER_POINT_CHANGE` carrier (`<= 1<<31-1`) and is debited only after the transition applies.
- optional `consume_experience` may be omitted or `0`; when present and non-zero it must fit the bootstrap experience `PLAYER_POINT_CHANGE` carrier (`<= 1<<31-1`) and is debited only after the transition applies.
- `title`, merchant `catalog`, warp `map_index`, `x`, and `y` are not valid for `quest_flag` definitions.
- non-`quest_flag` interaction kinds must keep `reward_experience`, `reward_gold`, `consume_gold`, `consume_experience`, reward-item, and consume-item fields absent/`0`.
- loopback `POST` / `PUT` / `PATCH` `/local/interactions` now accept the same optional turn-in fields, normalize scalar `reward_item_vnum` / `reward_item_count` into `reward_items`, and reject invalid or non-`quest_flag` payloads before persistence so operator HTTP authoring matches content-bundle import.

Runtime behavior:

1. the player must already be in `GAME`, have a live selected character, and target a visible/in-range interactable static actor,
2. the actor's metadata must resolve to a valid `quest_flag` definition,
3. when `consume_gold` is authored, `gamed` first proves the selected character's live gold can supply the authored amount. Insufficient gold leaves quest state / gold / inventory / experience unchanged and returns the self-only info chat `You do not have enough gold.`,
4. when `consume_experience` is authored, `gamed` then proves the selected character's live experience point can supply the authored amount. Insufficient experience leaves quest state / gold / inventory / experience unchanged and returns the self-only info chat `You do not have enough experience.`,
5. when `consume_items` is authored, `gamed` then proves the selected character's carried inventory can supply every required count (ascending slot order; skip equipped/locked stacks), before checking reward gold or experience carrier overflow. Insufficient materials leave quest state / gold / experience / inventory unchanged and return the self-only info chat `You do not have the required items.`, even when a scalar reward would overflow; interaction visibility previews the same rejection without mutation,
6. `gamed` then applies the transition to the selected character name through the same quest-state store primitive used by `/local/quest-state/transition`,
7. if and only if the transition applies, the client receives one self-only `GC_CHAT` with `type = INFO`, `vid = 0`, `empire = 0`, and `message = definition.text`,
8. when that successful transition also authors `consume_gold > 0`, the same response appends one self-only `PLAYER_POINT_CHANGE` gold debit frame for the consumed amount (`Amount = -consume_gold`) and persists the updated selected-character gold into the account snapshot; insufficient balance is rejected before the transition, while post-apply debit / account-save failure fail closed (no frames; live gold/experience/inventory and quest transition are rolled back when needed),
9. when that successful transition also authors `consume_experience > 0`, the same response appends one self-only `PLAYER_POINT_CHANGE` experience debit frame for the consumed amount (`Amount = -consume_experience`, after any consume-gold debit and before reward frames) and persists the updated selected-character experience point into the account snapshot; insufficient balance is rejected before the transition, while post-apply debit / account-save failure fail closed with the same rollback posture,
10. when that successful transition also authors `reward_gold > 0`, the same response appends one self-only `PLAYER_POINT_CHANGE` gold frame for the granted amount (after any consume-gold debit) and persists the updated selected-character gold into the account snapshot. Carrier overflow that would push live gold above the bootstrap `PLAYER_POINT_CHANGE` max (`1<<31-1`) is rejected before the transition with one self-only info chat `You cannot carry any more gold.` and no mutation; unavailable selected character / account-save / post-apply rollback failures still fail closed with no frames (live gold/experience/inventory and quest transition are rolled back when needed),
11. when that successful transition also authors `reward_experience > 0`, the same response appends one self-only `PLAYER_POINT_CHANGE` experience frame for the granted amount (after any gold frames and any consume-experience debit) and persists the updated selected-character experience point into the account snapshot. Carrier overflow that would push live experience above `1<<31-1` is rejected before the transition with one self-only info chat `You cannot gain any more experience.` and no mutation; account-save / post-apply rollback failures still fail closed with no frames,
12. when that successful transition also authors one or more `consume_items` entries, the same response appends ordinary carried-inventory `ITEM_UPDATE` / `ITEM_DEL` frames for each consumed stack (after any gold/experience frames), plus item-quickslot deletes for fully cleared slots, and persists the updated selected-character inventory/quickslots into the account snapshot,
13. when that successful transition also authors one or more `reward_items` entries, the same response appends the ordinary carried-inventory SET/UPDATE frames for each granted placement in authored table order (after any consume frames) and persists the updated selected-character inventory into the account snapshot; sequential placement capacity for every entry is preflighted before the quest transition applies. Inventory-full and owned restriction rejects (`anti_get` / selected-character `CanUseTemplate` job/sex/empire/`min_level`) leave quest-state / gold / experience / inventory unchanged and now return one self-only `CHAT_TYPE_INFO` frame instead of disappearing silently: inventory-full uses `You have too many items.`; restricted grants use the template-authored `buy_reject_message` when present and otherwise `You cannot receive this quest reward.`. Missing templates, store errors, and account-save / post-apply rollback failures still fail closed with no frames,
14. when the compare-and-set result is `current_value_mismatch`, the quest-state snapshot remains unchanged, no gold/experience/item is granted or consumed, and the client now receives one self-only `GC_CHAT` with `type = INFO`, `vid = 0`, `empire = 0`, and `message = "Quest requirements are not met."`,
15. invalid transition definitions, store errors, unsupported content, and other non-CAS failures still fail closed with no frames and no peer fanout.

Loopback interaction visibility now mirrors that player-facing branch without mutation: `GET /local/interaction-visibility` and `GET /local/interaction-visibility/{character}` preview a `quest_flag` actor by dry-running the selected character's compare-and-set transition and, when authored, live gold sufficiency for `consume_gold`, live experience sufficiency for `consume_experience`, live inventory sufficiency for `consume_items`, reward gold/experience carrier overflow, plus reward-item placement / restriction checks. A transition that would apply with sufficient gold/experience/materials, non-overflowing scalar rewards, and placeable unrestricted rewards previews `definition.text`, optionally annotated with `[reward_gold N]`, `[reward_experience N]`, one `[reward_item <name|vnum> x<count>]` marker per authored reward entry, `[consume_gold N]` when authored, `[consume_experience N]` when authored, and one `[consume_item <name|vnum> x<count>]` marker per authored consume entry; a `current_value_mismatch` preview uses `Quest requirements are not met.`; an insufficient-gold preview uses `You do not have enough gold.`; an insufficient-experience preview uses `You do not have enough experience.`; an insufficient-materials preview uses `You do not have the required items.`; a reward-gold overflow preview uses `You cannot carry any more gold.`; a reward-experience overflow preview uses `You cannot gain any more experience.`; an inventory-full reward preview uses `You have too many items.`; a restricted reward preview uses the template-authored `buy_reject_message` when present and otherwise `You cannot receive this quest reward.`. Other dry-run failures surface as a fail-closed `resolution_failure` marker rather than mutating the quest-state store.

This is still a bootstrap quest-state trigger, not a client quest UI, branching dialog tree, or script runtime. The optional experience, gold, gold-fee, experience-fee, carried-item grants, and carried-item consumes reuse already-owned economy / inventory packet paths so the kill -> pickup -> turn-in loop can deliver client-visible payoffs without inventing quest mail, ground-drop turn-in rewards, or a second reward runtime. The mismatch acknowledgement and its loopback preview exist only so authored-state failures are not silent; they do not expose a quest window, objective tracker, or alternate branch.

## Authored pickup quest writers

A bundle may opt into `pickup_quest_writers`, a collection of `{ "item_vnum": 27001, "quest_ref": "quest:first_steps", "quest_flag": "collected", "quest_from": 0, "quest_to": 1 }` descriptors. Each VNUM identifies at most one descriptor, must have an in-bundle item template, and uses the existing quest identity and non-no-op transition rules. Omission preserves existing pickup behaviour; seed rows are not writers. These descriptors also count as in-bundle writers for service and kill-credit prerequisite validation. No item is consumed and no reward, UI or packet is introduced.

Only an accepted non-gold pickup applies the descriptor for the character who actually receives the item. Save the recipient account first, then remove and persist the ground handle, then attempt the recipient's quest CAS. Rejected pickups, account-save failures, failed ground persistence and repeated VIDs must not initiate the CAS. Account, ground and quest are separate stores: a later failure cannot undo an earlier confirmed save, and a store can report an error after its rename has already changed the visible snapshot. There is no cross-store atomicity, crash rollback or guarantee that a failed quest-store save left its old file intact. No progress may be inferred from a failed response without inspecting committed state. A reconnect to the same runtime reads the committed flag.

## Optional quest gates on non-mutating interactions

`info`, `talk`, `warp`, `shop_preview`, `open_safebox`, and `open_cube` definitions may optionally carry a selected-character quest-flag prerequisite without becoming `quest_flag` mutators:

```json
{
  "kind": "warp",
  "ref": "npc:qa_teleporter",
  "text": "Step through the gate.",
  "map_index": 1,
  "x": 470200,
  "y": 964200,
  "quest_ref": "quest:first_steps",
  "quest_flag": "met_guide",
  "quest_from": 1
}
```

Owned gate rules:

- the gate is present only when both `quest_ref` and `quest_flag` are authored
- `quest_from` defaults to `0` and is the exact required current flag value
- `quest_to` must remain absent/`0`; gated non-mutating interactions never mutate quest state
- partial gate fields (`quest_ref` without `quest_flag`, or the reverse) and orphan `quest_from` on ungated non-mutating definitions fail store validation
- content-bundle canonicalization additionally requires an in-bundle writer for every gated service definition: either a `quest_flag` interaction or a kill-quest credit that writes the same `(quest_ref, quest_flag)`; portable `quest_state` seed rows alone are not enough
- when the live selected character's current flag value matches `quest_from`, the ordinary `info` / `talk` / `warp` / `shop_preview` / `open_safebox` / `open_cube` outcome continues unchanged
- when the current value mismatches, the client receives the same self-only `CHAT_TYPE_INFO` text already owned by `quest_flag` mismatch (`Quest requirements are not met.`) and no authored info/talk text, transfer, merchant window, warehouse password prompt, safebox presentation, or cube open is delivered
- once a gated `shop_preview` merchant window is already open, later packet `SHOP BUY` / `SHOP SELL` / `SHOP SELL2` and the local `/shop_buy` harness must re-resolve that same merchant target through the ordinary interaction path before mutating gold or inventory; if the selected character's live quest flag no longer matches the authored gate, the session receives one self-only `GC::SHOP END`, the active merchant context clears immediately, and gold/inventory remain unchanged
- loopback interaction-visibility previews for gated non-mutating interactions reuse that same mismatch text without mutating quest state
- content-bundle warp destination/route summaries, shop-route summaries, open-safebox route summaries, and open-cube route summaries now surface the authored gate fields so operators can audit teleporter/merchant/warehouse/craftsman prerequisites without opening the live interaction path

The checked-in QA example `docs/examples/bootstrap-npc-service-bundle.json` now gates `npc:qa_guide`, `lore:qa_square`, `npc:qa_teleporter`, `npc:qa_merchant`, `npc:qa_warehouse`, and `npc:qa_cube` on `quest:first_steps.met_guide = 1`, so the owned service unlock loop is: interact with `QuestGuide` once, then use the guide/signpost/teleporter/merchant/warehouse/craftsman. The composed authoring fixture `docs/examples/bootstrap-pve-vertical-authoring-bundle.json` carries the same gated talk/info/warp actors, and `TestPveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn` now INTERACTs them on the authoring-form import path: mismatch before `QuestGuide`, then `VillageGuide` talk, `VillageSignpost` info, and same-map `Teleporter` warp to `470200,964200` (text then transfer/rebootstrap, then walk back into the 300-unit QA-square radius) without mutating quest-state. After the first unlocked warehouse close and same-session password cooldown reject, the same proof INTERACTs gated `CubeMaster` (`cube open 20022`) then `/cube r_info` / `/cube r_info 0` (`cube r_list 20022 1 27001,1` / `cube m_info 0 1 27002,2/100`) with no gold/inventory/quest mutation before `/close_cube` and reconnect. The same fixture also closes the first combat-adjacent quest loop: kill `QAPveVerticalMob` to advance `quest:first_steps.killed_qa_mob`, then pick up the authored practice-mob drop (`ITEM_GROUND_ADD` / `ITEM_OWNERSHIP` then `ITEM_PICKUP` for `Small Red Potion` `27001`) and interact with `QuestHunter` (`quest:first_steps_kill_turnin`) to clear that flag through an ordinary `quest_flag` compare-and-set turn-in that consumes authored `consume_items` (`Small Red Potion` `27001` x1), `consume_gold = 25`, and `consume_experience = 10`, and grants authored `reward_gold = 100`, `reward_experience = 50`, and `reward_items` (`Wooden Sword` `11200` x1). `TestPveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn` now proves that pickup on the authoring-form import path instead of seeding the potion in account inventory. After that turn-in the same proof reopens the QA merchant, proves catalog slot `1` (`Wooden Sword` `11200` @ `500g`) returns one self-only `GC::SHOP NOT_ENOUGH_MONEY` with no gold/inventory mutation, then packet-buys catalog slot `0` (`Small Red Potion` `27001` @ `50g`) into the first free carried slot (`ITEM_SET` at slot `1`, no extra `GC::SHOP OK`) so live/persisted gold debit by `50` while the turn-in sword stays in slot `0`. It then packet-sells that bought potion with whole-stack `SHOP SELL` of carried slot `1` (`ITEM_DEL` then `PLAYER_POINT_CHANGE(POINT_GOLD)` for authored `shop_sell_price = 2`, no extra `GC::SHOP OK`) so live/persisted gold credit by `2` and inventory keeps only the turn-in sword, then packet-buys catalog slot `0` again into slot `1` so the later last-stack `ITEM_USE` still has a potion. It then INTERACTs `QuestResetGuide` (`quest:first_steps_reset`) while that same window is still open: the reset INTERACT prepends one self-only `GC::SHOP END`, returns `Quest cleared: first_steps.met_guide = 0.`, drops the selected character's `met_guide` row, and leaves gold/inventory at the post-rebuy snapshot; a later packet `SHOP BUY` against that already-closed window is silent/no-frame, and gated merchant/talk INTERACT mismatch until `QuestGuide` writes `met_guide = 1` again. After that closed window the same proof packet-uses the bought last-stack `27001` (`ITEM_USE` echo, `PLAYER_POINT_CHANGE` `+50` from authored `use_effect`, `ITEM_DEL`, info chat `consume:27001:+50`) then packet-equips the turn-in `11200` onto the authored `equip_slot = weapon` wear cell (`ITEM_DEL` / equipment `ITEM_SET` / self `CHARACTER_UPDATE`). After `QuestGuide` re-unlock reopens the QA merchant, the same proof warehouse-INTERACTs (prepends `GC::SHOP END`, then `ShowMeSafeboxPassword`), opens with `/safebox_password 000000` (`SAFEBOX_SIZE` size `2` / rematerialized `SAFEBOX_MONEY_CHANGE` `60`), withdraws that deposited kill-reward gold with `/safebox_money_withdraw 60`, fail-closed `SAFEBOX_CHECKIN` while the sword is still worn, packet-unequips that sword onto carried slot `0`, stores it through `SAFEBOX_CHECKIN`, relocates it with whole-stack `SAFEBOX_ITEM_MOVE` `0 -> 5` (cell `10` fail-closed on size `2`), retrieves it from cell `5` through `SAFEBOX_CHECKOUT`, then packet-sells it for authored `shop_sell_price = 100`. A later operator `POST /local/quest-state/transition` that clears `met_guide` while a previously opened QA merchant window is still open must still auto-close that stale window on the next buy/sell attempt instead of letting the transaction continue under a revoked prerequisite.

## Runtime configuration and local ops

`gamed` now owns the quest-state store path as a normal bootstrap persistence selection:

- default path: `${TMPDIR}/go-metin2-server-quest-state.json` (using Go's `os.TempDir()`),
- global override: `METIN2_QUEST_STATE_STORE_PATH`,
- service-specific override: `METIN2_GAMED_QUEST_STATE_STORE_PATH`.

The quest-state file is included in the same persistence overlap preflight as the authored content stores. It must not share a path with account, login-ticket, static-actor, interaction, or item-template stores, must not resolve inside either directory-backed store, and must not be an existing directory.

The first local-only operator surfaces are also frozen on `gamed`:

- `POST /local/quest-state/validate`
- `POST /local/quest-state/crash-temps/cleanup`
- `POST /local/quest-state/transition-preview`
- `POST /local/quest-state/transition`
- `GET /local/quest-state`
- `GET /local/quest-state/characters/{character}`
- `GET /local/quest-state/quests/{quest_ref}`
- `GET /local/quest-state/flags/{character}/{quest_ref}/{flag}`

The validation and cleanup endpoints are loopback-only, reject non-`POST` methods with `405`, reject non-empty bodies with `400`, reject oversized bodies with `413` through the existing local mutation body guard, and return `409` on validation/cleanup errors. They are persistence preflights for the server-side quest-state primitive, not a client-visible quest protocol.

`/local/quest-state/transition-preview` is the read-only dry-run harness for the same primitive. It accepts the transition JSON shape above, rejects invalid JSON, unknown fields, trailing JSON, invalid UTF-8, JSON `null`, oversized bodies, wrong methods, and non-loopback callers before invoking the runtime. It returns the same result JSON shape as the mutating endpoint, but the summary is hypothetical on `applied = true` and committed-current on `applied = false`; it never persists the hypothetical snapshot.

`/local/quest-state/transition` is the local-only mutation harness for this primitive. It accepts the transition JSON shape above, rejects invalid JSON, unknown fields, trailing JSON, invalid UTF-8, JSON `null`, oversized bodies, wrong methods, and non-loopback callers before invoking the runtime. It returns the store result as JSON with:

- the canonical `transition`,
- the compare-and-set `result`,
- the post-attempt `summary`.

Compare-and-set failures such as `current_value_mismatch` return `200 OK` with `applied = false` and the failure `reason`; they are expected authored-state outcomes, not transport errors. Runtime/store failures that prevent evaluating or persisting the transition return `409`. This endpoint is an operator/bootstrap harness for testing authored quest-state progression and recovery. It is still not a client-visible quest packet, NPC dialog path, reward path, or remote admin API.

`GET /local/quest-state` is the no-argument read-only overview for the committed standalone quest-state store. It is loopback-only, accepts only `GET`, returns `409` when the committed snapshot cannot be loaded or validated, and treats a missing committed snapshot as an empty overview. Successful responses include deterministic counts, sorted `quest_refs`, exact per-character flag snapshots, and exact per-quest grouped snapshots. This is the store-backed counterpart to the content-bundle overview reader; it lets local QA inspect live committed quest flags directly without fetching the broader content bundle summary.

`GET /local/quest-state/characters/{character}` is the first read-only exact-character inspection endpoint for the same store. It is loopback-only, rejects non-`GET` methods with `405`, rejects blank or slash-containing character path values with `400`, returns `404` when the store has no flags for that character, and returns `409` when the committed quest-state snapshot cannot be loaded or validated. Successful responses use this deterministic JSON shape:

```json
{
  "character": "QuestHero",
  "flags": [
    {"quest_ref": "quest:first_steps", "name": "met_guard", "value": 1},
    {"quest_ref": "quest:first_steps", "name": "step", "value": 2}
  ]
}
```

The `flags` array is already in store-canonical order (`quest_ref`, then `name`) because the file-backed store normalizes the underlying snapshot by `character`, then `quest_ref`, then `name`. This endpoint does not infer account rosters, connected sessions, quest availability, or zero-valued flags. A character with no persisted non-zero quest flags is therefore indistinguishable from an unknown character at this seam and returns `404`.

`GET /local/quest-state/quests/{quest_ref}` and `GET /local/quest-state/flags/{character}/{quest_ref}/{flag}` are narrower read-only readers over the same committed snapshot. They are loopback-only, accept only `GET`, reject malformed path identities before loading the store, return `404` when the requested non-zero quest/flag row is absent, and return `409` when the committed snapshot cannot be loaded or validated.

The exact-quest response groups canonical rows by character:

```json
{
  "quest_ref": "quest:first_steps",
  "flag_count": 2,
  "characters": [
    {"character":"AnotherHero","flags":[{"quest_ref":"quest:first_steps","name":"met_guard","value":1}]},
    {"character":"QuestHero","flags":[{"quest_ref":"quest:first_steps","name":"step","value":2}]}
  ]
}
```

The exact-flag response uses the persisted row shape:

```json
{"character":"QuestHero","quest_ref":"quest:first_steps","name":"step","value":2}
```

All readback shapes are local QA/operator inspection aids only; they do not define quest objectives, NPC dialog state, reward state, or client quest packets.

## Store validation and crash-temp cleanup

`FileStore.Validate()` is the read-only primitive behind `/local/quest-state/validate` and `/local/persistence/status`. It does not mutate the committed snapshot. It returns a deterministic summary:

- `flag_count`,
- sorted distinct `characters`,
- sorted distinct `quest_refs`,
- sorted `flag_keys` using `character:quest_ref:name`,
- `crash_temp_count`,
- sorted `crash_temp_files`.

Validation treats a missing committed snapshot as an empty valid summary, matching the store-level “not found is not an implicit runtime” rule. Malformed committed snapshots, symlinked committed snapshots, malformed crash-temp directory reads, and symlinked crash-temp candidates fail closed.

`FileStore.CleanupCrashTempFiles()` removes only crash remnants that match the owned quest-state temp-file pattern:

```text
.quest-state-*.json
```

It validates the store before removal, leaves the committed `quest-state.json` and unrelated files alone, syncs the store directory after cleanup, and returns the post-cleanup validation summary.

These endpoints reuse the store primitives directly rather than duplicating snapshot parsing or temp-file matching rules.

## Content-bundle boundary

The content-bundle layer accepts an optional `quest_state` collection with the same row shape as the standalone file store:

```json
"quest_state": [
  {"character":"QuestHero","quest_ref":"quest:first_steps","name":"step","value":1}
]
```

Bundle canonicalization normalizes and sorts this collection with the same `queststate.NormalizeSnapshot(...)` ordering as the file store. Bundle validation rejects invalid or duplicate quest-state rows through `queststate.ValidSnapshot(...)`. Runtime `GET /local/content-bundle` exports the configured quest-state store into this collection, and runtime `POST /local/content-bundle` replaces the configured quest-state snapshot with the canonical bundle rows. Omitting `quest_state` imports an empty quest-state snapshot for this bootstrap content-bundle path. The checked-in `docs/examples/bootstrap-npc-service-bundle.json` fixture now carries one canonical `QuestHero / quest:first_steps / step = 1` row so local QA can validate the portable quest-state path together with authored NPC service content.

Import-preview and summary responses include `quest_state_flag_count`, `quest_state_character_count`, `quest_state_quest_count`, deterministic `quest_state_quest_refs`, per-character `quest_state_characters` rows, and per-quest `quest_state_quests` rows so operators can inspect candidate quest-state content without fetching the full bundle. They also include the authored `quest_flag` trigger catalog (`quest_flag_trigger_count`, `quest_flag_triggers`) and actor route rows (`quest_flag_route_count`, `quest_flag_routes`) so local QA can distinguish portable seed state from the visible NPCs that can advance or clear selected-character flags. Broad import-preview responses expose matching `deltas.quest_flag_triggers`, `deltas.quest_flag_routes`, and map-local `deltas.maps[].quest_flag_routes` rows. `gamed` exposes loopback-only focused readers for authored quest triggers through `GET /local/content-bundle/quest-flag-triggers/{kind}/{ref}`, authored quest-trigger placement through `GET /local/content-bundle/quest-flag-routes/{actor_name}`, map-local placement through `GET /local/content-bundle/maps/{map_index}/quest-flag-routes`, no-mutation exact trigger deltas through `POST /local/content-bundle/import-preview/quest-flag-triggers/{kind}/{ref}`, and no-mutation route deltas through `POST /local/content-bundle/import-preview/quest-flag-routes/{actor_name}`. The `{kind}` segment must be `quest_flag`; the `{ref}` segment must be a path-safe `interactionstore` ref such as `quest:first_steps`. The quest count is derived from the canonical distinct `quest_ref` set, not from static actor metadata or future quest definitions. `gamed` also exposes loopback-only read-only focused readers for the live exported bundle:

- `GET /local/content-bundle/quest-state` returns a compact quest-state overview with the quest-state counts, quest refs, per-character rows, and per-quest rows from the live exported bundle summary.
- `GET /local/content-bundle/quest-state/characters/{character}` returns one exact `quest_state_characters[]` summary row.
- `GET /local/content-bundle/quest-state/quests/{quest_ref}` returns one exact `quest_state_quests[]` summary row keyed by a valid `quest:<name>` ref.
- `GET /local/content-bundle/quest-state/flags/{character}/{quest_ref}/{flag}` returns one exact persisted non-zero quest flag row from the exported bundle summary.
- `POST /local/content-bundle/import-preview/quest-state` runs the ordinary content-bundle import preview for a candidate bundle, then returns a compact quest-state-only import-preview object with current/candidate quest-state overviews plus the `flag_count`, `character_count`, `quest_count`, and `flags[]` deltas.
- `POST /local/content-bundle/import-preview/quest-state/characters/{character}` runs the ordinary content-bundle import preview for a candidate bundle, then returns only changed `quest_state_flags[]` delta rows for that character.
- `POST /local/content-bundle/import-preview/quest-state/quests/{quest_ref}` runs the ordinary content-bundle import preview for a candidate bundle, then returns only changed `quest_state_flags[]` delta rows for that quest ref.
- `POST /local/content-bundle/import-preview/quest-state/flags/{character}/{quest_ref}/{flag}` runs the ordinary content-bundle import preview for a candidate bundle, then returns only the exact `quest_state_flags[]` delta for that flag identity.

The overview reader is a no-argument focused projection for local QA when the full authored content-bundle summary is too broad but character/quest/flag-specific endpoints are too narrow. The per-flag reader validates the same path-safe `character`, `quest_ref`, and lower-snake flag-name identities as the store primitive, then returns the canonical row shape (`character`, `quest_ref`, `name`, `value`) or `404` when that exact flag is absent. The per-quest summary groups the already-canonical quest-state rows by `quest_ref`, preserves deterministic character ordering within each quest, and includes each matching character's deterministic flag summaries. These are operator inspection shapes only; they do not define quest objectives or make quest refs executable.

The focused import-preview readers are no-mutation projections over the existing `POST /local/content-bundle/import-preview` result. They use the same candidate-bundle decoding, canonicalization, validation, and live-export comparison as the broad preview endpoint, but return either a compact quest-state preview object, a character-scoped list of `QuestStateDelta` rows, a quest-scoped list of `QuestStateDelta` rows, or one exact `QuestStateDelta` row instead of the full preview. The compact quest-state preview intentionally omits static actors, shops, rewards, items, and interaction-definition deltas, but keeps both current and candidate quest-state overviews so operators can audit the authored flag-state change without manual JSON filtering. These endpoints return `404` when the candidate import has no quest-state added/removed/changed flag deltas, or when the requested character, quest, or flag has no matching added/removed/changed delta; `400` for malformed path identities or candidate bundles; `403` for non-loopback callers; and `405` for wrong methods. This lets local QA inspect authored quest-state changes at the right granularity without manually filtering a full import-preview response.

The content-bundle boundary is still authored-content plumbing: it does not define client quest objectives, NPC dialogs, rewards, or client quest packets. It does now own one optional `quest_flag_graphs` overlay that sequences already-authored `quest_flag` writers.

## Authored two-step quest_flag graphs

Content bundles may optionally carry `quest_flag_graphs` as a process-local overlay on already-owned `quest_flag` writers. This is not a second compare-and-set primitive, not a new GC/CG opcode, not Lua/GM, and not a new file-backed store. Two independent `quest_flag` CAS writers already exist; the graph is the extra sequence/require overlay that makes a later writer illegal until the earlier writer has applied.

```json
"quest_flag_graphs": [
  {
    "ref": "quest:first_steps_graph",
    "steps": [
      {"kind": "quest_flag", "ref": "quest:first_steps"},
      {"kind": "quest_flag", "ref": "quest:first_steps_kill_turnin"}
    ]
  }
]
```

Owned rules:

- omitting `quest_flag_graphs` remains valid and leaves every `quest_flag` writer independent
- each graph `ref` uses the same `<namespace>:<name>` identity rule as interaction refs
- duplicate graph refs fail closed
- this freeze owns exactly two steps; one-step, empty, or longer graphs fail closed
- both steps must be distinct in-bundle `quest_flag` interaction identities (`kind` + `ref`); dangling or non-`quest_flag` steps fail closed
- the two steps must write different `(quest_ref, quest_flag)` pairs; repeating the same flag is not a graph
- the first step remains an ordinary `quest_flag` CAS
- the second step keeps its own authored CAS, and the graph extra-gates INTERACT plus loopback interaction-visibility on the first step's authored `(quest_ref, quest_flag, quest_to)`
- when that extra-gate mismatches, the client receives the already-owned self-only `Quest requirements are not met.` info chat, and the second writer's CAS / rewards / consumes do not apply
- when the extra-gate matches, the second writer continues through the ordinary `quest_flag` CAS path
- two graphs that share the same first writer and extra-gate different second writers are the owned branching form of this overlay; they still reuse one CAS primitive per writer
- graphs travel with content-bundle import/export/summary (`quest_flag_graph_count`, `quest_flag_graphs`, plus import-preview `deltas.quest_flag_graph_count` / `deltas.quest_flag_graphs`) and are restored by bundle import, not by a new persistence file
- no client quest UI packet, dialog window, or option tree is named by this freeze

## Spawn-group kill-quest credit

Authored `spawn_groups`, authoring-only `regen_spawns`, and authoring-only `drop_tables` may optionally carry one kill-quest credit descriptor that reuses the same compare-and-set primitive after an accepted non-player death edge:

```json
{
  "ref": "practice.qa_kill_quest_mob",
  "name": "QAKillQuestMob",
  "map_index": 1,
  "x": 469800,
  "y": 964200,
  "race_num": 20350,
  "combat_profile": "training_dummy",
  "reward_quest_ref": "quest:first_steps",
  "reward_quest_flag": "killed_qa_mob",
  "reward_quest_from": 0,
  "reward_quest_to": 1,
  "reward_quest_text": "Quest updated: first_steps.killed_qa_mob = 1.",
  "require_quest_ref": "quest:first_steps",
  "require_quest_flag": "met_guide",
  "require_quest_from": 1
}
```

Owned rules:

- absent / all-empty kill-quest fields remain valid and are a no-op
- when any kill-quest field is present (including optional require-gate fields), `reward_quest_ref`, `reward_quest_flag`, and non-blank `reward_quest_text` are all required
- `reward_quest_ref` and `reward_quest_flag` use the same identity rules as the standalone quest-state store
- `reward_quest_from` / `reward_quest_to` must differ when credit is present; omitted `reward_quest_from` means the ordinary absent-current-value / `0` transition case
- kill-quest credit may optionally carry one selected-character prerequisite gate with `require_quest_ref` + `require_quest_flag` (+ optional `require_quest_from`, default `0`)
- the require gate uses the same identity rules as service quest gates; partial require fields and orphan `require_quest_from` without both require identities fail store/bundle validation
- when any service gate or kill-quest require gate is present, content-bundle canonicalization also requires an in-bundle writer for that exact `(quest_ref, quest_flag)` / `(require_quest_ref, require_quest_flag)` pair: either a `quest_flag` interaction definition or a kill-quest credit descriptor that writes the same flag; portable `quest_state` seed rows alone are not writers and fail closed before runtime mutation
- the checked-in negative fixture `docs/examples/bootstrap-invalid-orphan-quest-gate-bundle.json` is the gated kill-quest-only drop-table authoring shape with the `met_guide` writer deliberately omitted, so `/local/content-bundle/validate` can prove that orphan-require-gate reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-orphan-require-quest-from-bundle.json` is a spawn group with complete kill-quest credit plus orphan `require_quest_from` (both require identities omitted), so `/local/content-bundle/validate` can prove that orphan-`require_quest_from` reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-partial-require-quest-gate-bundle.json` is a spawn group with complete kill-quest credit plus partial require gate (`require_quest_ref` without `require_quest_flag`), so `/local/content-bundle/validate` can prove that partial-require-gate reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-reverse-partial-require-quest-gate-bundle.json` is a spawn group with complete kill-quest credit plus reverse partial require gate (`require_quest_flag` without `require_quest_ref`), so `/local/content-bundle/validate` can prove that reverse-partial-require-gate reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-partial-kill-quest-credit-bundle.json` is a spawn group with incomplete kill-quest credit (`reward_quest_ref` / `reward_quest_flag` / `reward_quest_to` without `reward_quest_text`), so `/local/content-bundle/validate` can prove that partial-kill-quest-credit reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-kill-quest-from-equals-to-bundle.json` is a spawn group with complete kill-quest credit where `reward_quest_from == reward_quest_to`, so `/local/content-bundle/validate` can prove that no-op kill-quest transition reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-partial-drop-table-kill-quest-credit-bundle.json` is a drop-table authoring shape with incomplete kill-quest credit (`reward_quest_ref` / `reward_quest_flag` / `reward_quest_to` without `reward_quest_text`) expanded by a referencing spawn group, so `/local/content-bundle/validate` can prove that partial drop-table kill-quest-credit reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-orphan-service-quest-gate-bundle.json` is the gated `shop_preview` service shape with the `met_guide` writer deliberately omitted, so `/local/content-bundle/validate` can prove that orphan service-gate reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-quest-state-seed-alone-gate-writer-bundle.json` is a gated `talk` service backed only by a portable `quest_state` seed row for `quest:first_steps.met_guide` (no `quest_flag` interaction and no kill-quest credit writer), so `/local/content-bundle/validate` can prove that seed-alone-is-not-a-writer reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-partial-service-quest-gate-bundle.json` is a `talk` service with partial quest gate (`quest_ref` without `quest_flag`), so `/local/content-bundle/validate` can prove that partial service-gate reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-reverse-partial-service-quest-gate-bundle.json` is a `talk` service with reverse partial quest gate (`quest_flag` without `quest_ref`), so `/local/content-bundle/validate` can prove that reverse-partial service-gate reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-orphan-service-quest-from-bundle.json` is an ungated `talk` service with orphan `quest_from` (no `quest_ref` / `quest_flag`), so `/local/content-bundle/validate` can prove that orphan service `quest_from` reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-orphan-service-quest-to-bundle.json` is an ungated `talk` service with orphan `quest_to` (no `quest_ref` / `quest_flag`), so `/local/content-bundle/validate` can prove that orphan service `quest_to` reject without improvising JSON
- the checked-in negative fixture `docs/examples/bootstrap-invalid-gated-service-quest-to-bundle.json` is a gated `talk` service with complete `quest_ref` / `quest_flag` / `quest_from` plus mutating `quest_to` (and an in-bundle `quest_flag` writer so the only fail-closed reason is the mutate rule), so `/local/content-bundle/validate` can prove that gated service `quest_to` must remain `0` without improvising JSON
- a completely empty `drop_tables` row (no EXP/gold/drop channels and no kill-quest credit) remains invalid; the checked-in negative fixture `docs/examples/bootstrap-invalid-empty-drop-table-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for that reject without improvising JSON
- require-gate fields are part of the same kill-quest descriptor and must be authored with that credit on the spawn group, regen spawn, or drop table; they may not be split across a spawn row and an expanded table
- kill-quest credit is spawn-group-only at runtime: standalone static actors without `spawn_group_ref` may not carry these fields
- authoring-only `drop_tables` may carry the same kill-quest fields including the optional require gate; canonicalization expands them onto the referencing spawn group / regen spawn together with any authored EXP/gold/drop-vnum channels, then strips `drop_tables` and `reward_drop_table_ref`
- a kill-quest-only `drop_tables` row (complete kill-quest credit with empty EXP/gold/drop channels) is valid and expands the same way as a direct kill-quest-only spawn group; the checked-in authoring fixtures are `docs/examples/bootstrap-kill-quest-only-drop-table-authoring-bundle.json` (spawn-group reference) and `docs/examples/bootstrap-kill-quest-only-regen-authoring-bundle.json` (one-count `regen_spawns` reference); a completely empty table with neither combat channels nor kill-quest credit remains invalid
- a spawn group that already authors any kill-quest field may not also expand a table that carries kill-quest credit; that conflict fails closed before import; the checked-in negative fixture `docs/examples/bootstrap-invalid-conflicting-kill-quest-credit-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for that reject without improvising JSON
- the credit lives beside, not inside, the EXP/gold/drop death-reward descriptor; empty combat rewards may still apply kill-quest credit
- on the accepted killing hit, after death/clear and any independent EXP/gold/drop reward handling, the selected killer session first evaluates the optional require gate against the live selected-character quest-state snapshot
- when an authored EXP and/or gold death-reward scalar was tentatively applied but its selected-character account save fails, the accepted non-player death and any independently valid drop handling remain authoritative, but the associated kill-quest credit is not attempted: no `ApplyTransition` and no quest chat. The live scalar rollback therefore cannot leave durable quest progress claiming a reward payout that did not persist.
- when a require gate is present and the current flag value does not match `require_quest_from`, the kill-quest path stays silent: no `ApplyTransition`, no quest chat, and combat rewards are not rolled back
- when the require gate is absent or matches, the selected killer session attempts one `ApplyTransition` for `(reward_quest_ref, reward_quest_flag, reward_quest_from, reward_quest_to)`
- when the transition applies, the killer receives one self-only `CHAT_TYPE_INFO` frame with `reward_quest_text`
- `current_value_mismatch` and other fail-closed transition results stay silent for this combat path: no quest chat is emitted and combat rewards are not rolled back
- the narrow checked-in QA example remains `docs/examples/bootstrap-kill-quest-credit-bundle.json` and is also bound by a focused runtime-import twin (`TestGameRuntimeImportsKillQuestCreditExample`); the combined NPC service fixture `docs/examples/bootstrap-npc-service-bundle.json` now gates `practice.qa_reward_mob` kill credit on `quest:first_steps.met_guide = 1` and closes that credit with `QuestHunter` / `quest:first_steps_kill_turnin`, and is likewise bound by `TestGameRuntimeImportsNpcServiceExample`; `docs/examples/bootstrap-drop-table-authoring-bundle.json` shows the same kill-quest fields plus the optional require gate authored once on a shared `drop_tables` row and expanded into the referencing spawn group before runtime import, together with a minimal `quest:first_steps.met_guide` `quest_flag` writer so the gated table validates alone; `docs/examples/bootstrap-kill-quest-only-drop-table-authoring-bundle.json` is the matching kill-quest-only authoring form of that table (empty EXP/gold/drop channels, no item templates, same require gate + writer); `docs/examples/bootstrap-kill-quest-only-regen-authoring-bundle.json` is the matching regen authoring form of that kill-quest-only table (one-count `regen_spawns` + gated kill-quest-only `drop_tables`, no item templates, same require gate + writer); `docs/examples/bootstrap-regen-authoring-bundle.json` carries that same gated kill-quest credit through one-count `regen_spawns` + `reward_drop_table_ref` expansion with the same writer requirement before runtime import; `docs/examples/bootstrap-pve-vertical-authoring-bundle.json` composes the full authoring-form QA loop (`regen_spawns` including one denser multi-count practice pack beside the gated kill-quest mob + gated `drop_tables` + `QuestGuide` / gated services / `QuestHunter`) so validate/import expands into the same guide unlock -> kill credit -> turn-in path without keeping authoring-only collections at runtime; the composed gameplay proof now also kills `practice.qa_pve_vertical_pack.m02` at the same-map warp tile for EXP/gold-only `loot.qa_pve_vertical_pack_reward` without mutating `killed_qa_mob` (`docs/plans/2026-09-07-pve-vertical-authored-pack-kill-reward.md`); `docs/examples/bootstrap-pve-vertical-canonical-bundle.json` is the checked-in byte-canonical expanded twin of that authoring fixture

## Current non-goals

This seam does **not** yet freeze:

- client quest packets,
- NPC dialog windows or option selection,
- quest acceptance/completion UI,
- weighted/random turn-in loot or multi-entry gold/experience tables,
- quest item consume hooks beyond the owned flag CAS,
- party/guild/account-wide quest state,
- timers or daily reset policy,
- script VM compatibility,
- content-bundle quest definitions beyond portable flag rows and the owned two-step `quest_flag_graphs` extra-gate overlay,
- static-actor/NPC interaction hooks that call `/local/quest-state/transition` or the store transition primitive automatically beyond the owned `quest_flag` interaction kind, spawn-group kill-quest credit seam, and `quest_flag_graphs` extra-gate.

## Success definition

The current repository can now say:

- there is a tested, deterministic file-backed quest-flag primitive,
- one single-flag transition can initialize, advance, or clear a flag only when the caller-provided current value matches,
- `gamed` exposes a loopback-only `POST /local/quest-state/transition-preview` harness for dry-running the exact same primitive without writing the committed snapshot,
- `gamed` exposes a loopback-only `POST /local/quest-state/transition` harness for applying that primitive without inventing client quest packets or NPC dialog semantics,
- `gamed` exposes loopback-only readback harnesses for inspecting the whole committed quest-state overview, one persisted character flag set, all persisted flags for one quest ref, or one exact flag row without mutating quest state,
- content-bundle import/export now includes the configured quest-state snapshot and exposes focused `GET /local/content-bundle/quest-state`, `GET /local/content-bundle/quest-state/characters/{character}`, `GET /local/content-bundle/quest-state/quests/{quest_ref}`, `GET /local/content-bundle/quest-state/flags/{character}/{quest_ref}/{flag}`, `GET /local/content-bundle/quest-flag-triggers/{kind}/{ref}`, `POST /local/content-bundle/import-preview/quest-flag-triggers/{kind}/{ref}`, `POST /local/content-bundle/import-preview/quest-state/characters/{character}`, `POST /local/content-bundle/import-preview/quest-state/quests/{quest_ref}`, and `POST /local/content-bundle/import-preview/quest-state/flags/{character}/{quest_ref}/{flag}` readers for bundle-summary rows and scoped import-preview quest/quest-trigger deltas,
- the same store can be validated and cleaned of owned crash-temp files without mutating committed quest flags,
- bad identities, duplicate rows, malformed JSON, symlinked committed snapshots, symlinked crash-temp candidates, and mismatched current values fail closed,
- the first owned combat-adjacent content trigger can apply that same primitive for the selected killer after an accepted spawn-backed death edge when the spawn group authors kill-quest credit fields,
- the combined QA fixture can close that kill credit through an authored `quest_flag` turn-in NPC without inventing a second quest runtime,
- an authored two-step `quest_flag_graphs` overlay can extra-gate a later `quest_flag` writer until the earlier writer has applied, without a second CAS primitive or client quest UI,
- broader client-visible quest runtime remains future work.
