# NPC Shop Transaction Bootstrap

This document freezes the first real merchant-transaction gate for `go-metin2-server`.

The goal is intentionally narrow:
- move from read-only structured `shop_preview` catalogs toward real bootstrap merchant transactions
- record the buy request contract inside the now-frozen minimal merchant packet family without pretending the project already owns the full final merchant-window choreography
- record the first live sell-back seam only after it has its own focused packet/runtime coverage
- keep personal shops, storage, and richer merchant UI semantics out of scope, while routing owned `BUY`, `SELL`, and `SELL2` ingress through dedicated game-flow seams

It sits on top of:
- `npc-shop-open-close-bootstrap.md`
- `npc-shop-preview-bootstrap.md`
- `npc-shop-catalog-bootstrap.md`
- `inventory-equipment-bootstrap.md`
- `item-use-bootstrap.md`
- `static-actor-interaction-request.md`

## Scope

This first transaction contract applies only to:
- a connected selected character already in `GAME`
- a visible bootstrap static actor whose interaction resolves to a valid structured `shop_preview` catalog
- one merchant buy path that debits gold and grants exactly one authored catalog entry per request
- one merchant sell-back path that targets carried inventory slots while an active merchant window exists
- self-only state mutation for currency and carried inventory
- deterministic validation against the already-owned item-template catalog

This slice does **not** yet apply to:
- personal-shop runtime / accepted `MYSHOP` open mutation (codec shape is owned separately; see Owned `CG::MYSHOP` codec seam)
- safebox / mall / storage
- multi-tab transaction addressing or drag-drop basket semantics; a later narrow seam below now owns presentation-only `START_EX` for authored gold tabs
- quest-scripted merchant branching
- durable or cross-process merchant stock

## Finite merchant stock contract

One flat catalog entry may opt into finite `stock`. The runtime shares its process-local remaining entry-purchase count by definition identity and slot across sessions and actors. A successful BUY consumes one only after the selected-character write commits; failures, including failed persistence, never consume stock. A due deadline can replenish independently of whether that BUY succeeds. Stale reclaimed sessions cannot buy finite stock. Omitted stock retains the existing unlimited path. Definition changes require a process restart to reset an already initialized stock count.

Optional `restock_delay_seconds` applies only to a finite row. When a committed purchase exhausts the row, the server records a process-local deadline at commit time plus the authored delay. On a subsequent BUY of that row at or after the deadline, under the same stock lock, the server restores the authored stock once and clears the deadline before processing the buy; no background timer or repeated catch-up replenishments are run. A new deadline is created only when a later successful purchase exhausts it again. Before the deadline the exhausted row remains unavailable. Reopening does not reset stock or the deadline, and all sessions of this runtime share them. Restart discards both remaining stock and deadline and initializes the row at full stock. There is no durable scheduling or cross-process coordination.

The open shop snapshot remains the authored catalog, not a live stock display. No NPC `UPDATE_ITEM` is emitted: coherent refresh of all open viewers and newly opened snapshots is a follow-on. Exhaustion silently rejects without gold or inventory mutation; no sold-out wire semantics are inferred. Multi-tab transactions remain unsupported.

## Runtime prerequisites already satisfied

The first buy-only merchant path is intentionally gated behind runtime/state seams the repository already owns:
- carried inventory state
- equipped-state bookkeeping
- persisted/live currency (`gold`)
- deterministic item templates keyed by stable `vnum`
- deterministic structured merchant catalogs keyed by stable `kind + ref`

This slice does not reopen those earlier contracts.
It defines how the first merchant transaction path is allowed to depend on them.

## Known merchant packet families

Session open/close choreography is now frozen separately in:
- `npc-shop-open-close-bootstrap.md`

This section focuses only on the merchant packet-family facts that the buy-only transaction gate depends on.

Current compatibility references already indicate the merchant family names and top-level headers:
- client -> server: `SHOP`, header `0x0801`
- server -> client: `SHOP`, header `0x0810`

Current compatibility references also indicate these subheader families:
- client-side `SHOP` subheaders:
  - `END`
  - `BUY`
  - `SELL`
  - `SELL2`
- server-side `SHOP` subheaders:
  - `START`
  - `END`
  - `UPDATE_ITEM`
  - `UPDATE_PRICE`
  - `OK`
  - `NOT_ENOUGH_MONEY`
  - `SOLDOUT`
  - `INVENTORY_FULL`
  - `INVALID_POS`
  - `SOLD_OUT`
  - `START_EX`
  - `NOT_ENOUGH_MONEY_EX`

This document freezes the first packet/runtime `BUY` path, the later focused bootstrap `SELL` / `SELL2` sell-back seam, and the reusable `GC::SHOP UPDATE_ITEM` codec shape used by legacy shop-slot refreshes.
It does **not** claim that every listed subheader is already capture-confirmed or implemented by this repository.

## First owned transaction gate

The first owned merchant transaction path is anchored to the repository's already-owned merchant interaction resolution, not to a claimed full client-window model.

The gate is:
- the player must first resolve a visible merchant actor through the existing merchant interaction path
- that actor must resolve to a valid structured `shop_preview` definition
- the runtime must bind the resulting catalog snapshot to the interacting session as the current buyable merchant context
- only then may a later merchant `BUY` request be interpreted against that catalog
- while the session still owns live shared-world state, each later `BUY` must re-resolve that same merchant target and current `shop_preview` definition before mutating inventory or gold

The gate must fail closed when:
- no current merchant context exists for the session
- the merchant actor is no longer visible or interactable
- the bound interaction definition can no longer resolve
- the bound catalog snapshot is stale or inconsistent with the current authored definition
- an optional selected-character quest gate on that same `shop_preview` definition no longer matches the live quest-state flag value
- the session leaves `GAME`, disconnects, transfers maps, or otherwise loses the current merchant interaction context

This keeps the first real buy path tied to the existing authored merchant surface instead of inventing a second unrelated NPC economy entry seam.

## First BUY request contract

The first merchant buy request freezes only the minimum the repository can state honestly today:
- packet family: client -> server `SHOP`
- header: `0x0801`
- required subheader: `BUY`
- the request is only valid while the session currently holds an active merchant transaction gate

Current compatibility references indicate that the `BUY` request carries exactly two trailing bytes after the common `SHOP` envelope.
This document freezes only one semantic fact from that shape:
- the **second trailing byte** is the zero-based merchant `catalog_slot` to purchase

The **first trailing byte** is still treated as unknown for project-owned protocol purposes.
It must be present for compatibility, but its final meaning remains capture-gated before full wire-level ownership is claimed.

The purchased slot must address the same stable merchant entry identity already frozen in `npc-shop-catalog-bootstrap.md`:
- `catalog[].slot`
- dense zero-based ordering
- one-page bootstrap catalog size capped at the currently owned `SHOP_HOST_ITEM_MAX = 40` normal shop entries
- catalog `price` / `count` values already guarded to fit the current `GC::SHOP START` carriers (`price uint32`, `count uint8`) before the catalog is persisted or imported
- template-backed `item_vnum`
- authored `price`
- authored `count`

Where the local `/shop_buy <slot>` debug harness exists, it must resolve through the same owned validation and carried-placement path as the current packet `SHOP BUY` gate for those same authored slots.

## Server-side validation rules

When a gated `BUY` request arrives, the runtime must validate all of the following before mutating state:
- a current merchant transaction gate exists for the session
- the requested `catalog_slot` exists in the bound catalog snapshot
- the resolved catalog entry still refers to a valid owned item template
- the entry `price` is greater than zero and still fits the owned `GC::SHOP START` `uint32` price carrier
- the entry `count` is greater than zero and still fits the owned `GC::SHOP START` `uint8` count carrier
- the selected character has at least that much gold available
- the selected character has a valid carried-inventory placement for that template/count under `item-stack-bootstrap.md`, including `anti_stack` templates skipping existing-stack merge/fan-out paths
- the resolved template does not carry the acquisition guard `anti_get`
- the resolved template does not carry a selected-character job/sex/empire/level restriction (`anti_warrior`, `anti_assassin`, `anti_sura`, `anti_shaman`, `anti_male`, `anti_female`, `anti_empire_a`, `anti_empire_b`, `anti_empire_c`, or `min_level` above the selected character's level)
- persistence/writeback can succeed before the new live state is committed

The first buy contract intentionally remains single-entry and immediate:
- one request buys one catalog entry
- no basket
- no multi-buy quantity chooser
- no sell-side inventory input on `BUY` itself; sell-back is frozen separately below through `SELL` / `SELL2`
- finite stock decrement follows the opt-in contract above; unlimited entries remain unchanged

## Success and failure semantics

### Success path

When validation succeeds:
1. exactly the requested entry price is debited from the selected character's gold
2. exactly the requested entry count of that template is granted into carried inventory according to `item-stack-bootstrap.md`
3. the updated selected-character snapshot is persisted before the new live state is committed
4. the transaction commits atomically from the perspective of the selected runtime
5. if that account-store write fails, the buy fails closed: live gold/inventory roll back, no success frames are emitted, and the persisted account snapshot remains unchanged

This slice freezes the success path primarily at the **state** level.
It does **not** yet claim the final client-visible merchant-window choreography.

### Merchant-buy success companion

The live merchant-window success step is now owned explicitly for both the real packet path and the local debug harness:
- successful packet `SHOP BUY` emits one self-only inventory refresh for every changed carried slot in carried-slot order
- successful local `/shop_buy <slot>` uses that same refresh-only success burst while it remains available as a bootstrap QA/debug ingress
- newly occupied carried slots use `ITEM_SET`; existing compatible stack merges use the count-only `ITEM_UPDATE` carrier
- neither successful `SHOP BUY` nor successful `/shop_buy <slot>` appends an extra bare self-only `GC::SHOP OK`; the changed carried-slot refreshes are the complete visible success companion for the current buy path
- the buy success path no longer ends on the older placeholder `CHAT_TYPE_INFO("Merchant purchase complete.")`

That owned seam remains intentionally small:
- it applies to successful merchant buys while the merchant session is still active
- `/shop_buy <slot>` remains a local QA/debug ingress, not the primary client-facing merchant path
- it does not yet emit any extra merchant-family `UPDATE_ITEM` / `UPDATE_PRICE` choreography

### Stale post-reclaim isolation

If a socket already lost live shared-world ownership because another session reclaimed the same selected character:
- packet `SHOP BUY` may still return the same self-local packet success burst (`ITEM_SET` for newly occupied slots and `ITEM_UPDATE` for existing-stack count refreshes, with no extra `GC::SHOP OK`) to that stale socket
- the local `/shop_buy <slot>` debug harness now returns that same refresh-only self-local success burst to that stale socket, without an extra `GC::SHOP OK`
- that stale buy mutation must not persist updated `gold` or `inventory`
- that stale buy mutation must not replace the replacement live owner's exact-name loopback inventory/currency snapshots
- if that stale socket later closes, a fresh reconnect/bootstrap must still reload the authoritative persisted `gold`/inventory state rather than the stale socket's local divergence
- no peer-facing packets are emitted from that stale socket for this bootstrap merchant-buy path

This keeps the first merchant transaction seam consistent with the current reconnect/reclaim ownership contract without widening it into final duplicate-session merchant semantics.

### Failure path

The first buy path must fail closed when any of these are true:
- no active merchant transaction gate exists
- the requested slot is unknown or stale
- the catalog/template resolution fails
- the player has insufficient gold
- no valid carried inventory placement exists
- the resolved template is marked with the acquisition guard `anti_get`
- the resolved template carries a selected-character job/sex/empire/level restriction (`anti_warrior`, `anti_assassin`, `anti_sura`, `anti_shaman`, `anti_male`, `anti_female`, `anti_empire_a`, `anti_empire_b`, `anti_empire_c`, or `min_level` above the selected character's level)
- persistence/writeback fails

The first sell/sell2 path must fail closed when any of these are true:
- no active merchant transaction gate exists
- the requested carried slot is unknown or empty
- explicit `SELL` / `SELL2` counts larger than the carried stack fail closed instead of silently selling the whole stack
- the legacy whole-stack sentinel remains `count = 0` for the currently owned sell-back path
- the item is currently equipped, malformed, or otherwise not in a plain carried state
- the requested carried cell has duplicate live item occupancy
- the carried item is marked runtime-locked
- the template is marked with a transfer/sell restriction (`anti_get`, `anti_drop`, `anti_give`, `anti_sell`, or `anti_stack`)
- the resolved template carries a selected-character job/sex/empire/level restriction (`anti_warrior`, `anti_assassin`, `anti_sura`, `anti_shaman`, `anti_male`, `anti_female`, `anti_empire_a`, `anti_empire_b`, `anti_empire_c`, or `min_level` above the selected character's level)
- the live carried stack already exceeds the resolved template-authored `max_count`
- the template has no sell price
- the template-authored sell credit or resulting selected-character gold value would exceed the current signed `PLAYER_POINT_CHANGE` carrier
- persistence/writeback fails

Current authored-content summary support:
- `GET` / dry-run `POST /local/content-bundle/summary` surface non-zero template-authored `shop_sell_price` values in the top-level `item_templates` rows
- the same sell-price metadata is repeated in template-backed `shop_catalogs[].entries`, `spawn_groups[].reward_drop_items`, and grouped `reward_drops` rows when those rows resolve through a bundled item template
- the same summary rows now surface template-authored transfer/merchant guard flags plus selected-character guard metadata (`anti_male`, `anti_female`, job/empire guards, and `min_level`) so operators can see merchant buy/sell deny reasons next to the existing reject-message text before applying a bundle
- the same summary rows now also surface direct-use guard metadata (`confirm_when_use`, `quest_use`, `quest_use_multiple`, `applicable`, and `use_reject_message`) so confirmation-flagged / quest-/applicable-gated consumables are visible in dry-run content audits even when they appear only as merchant catalog entries or reward drops
- this is an operator/QA read model only; it does not change the already-owned merchant sell validation or packet choreography

Exchange-shell interaction in this bootstrap contract:
- if a merchant `SHOP BUY`, `SHOP SELL`, or `SHOP SELL2` succeeds while the same socket is paired in the bootstrap exchange shell, the runtime first closes that display shell with self/peer `GC::EXCHANGE END`
- the exchange close is a presentation teardown only; the merchant transaction then follows the normal self-only item/gold refresh and persistence path below
- no exchange item/gold transfer or exchange finalization result is produced by the merchant transaction

Failure behavior in this bootstrap contract:
- no partial live mutation may remain committed
- no gold may be debited on failure
- no item may be granted on failure
- the runtime must preserve the pre-request selected-character state
- packet `SHOP BUY` insufficient-gold failure now emits one bare self-only `GC::SHOP NOT_ENOUGH_MONEY`
- packet `SHOP BUY` no-valid-placement failure now emits one bare self-only `GC::SHOP INVENTORY_FULL`
- packet `SHOP BUY` unknown-slot failure now emits one bare self-only `GC::SHOP INVALID_POS`
- packet `SHOP BUY` anti-get/template-acquisition failure emits the same self-only `GC::SHOP INVALID_POS` companion and then appends one self-only `CHAT_TYPE_INFO` rejection text sourced from template `buy_reject_message` when present or the deterministic fallback `"The merchant will not sell this item to you."` when omitted
- packet `SHOP BUY` selected-character job/sex/empire/level restriction failure emits the same self-only `GC::SHOP INVALID_POS` companion and appends one self-only `CHAT_TYPE_INFO` rejection only when the template authors `buy_reject_message`; otherwise it preserves the older bare `INVALID_POS` rejection
- packet `SHOP SELL` / `SELL2` transfer/sell guard failures emit the same self-only `GC::SHOP INVALID_POS` companion and append one self-only `CHAT_TYPE_INFO` rejection when the template authors `sell_reject_message`; `anti_sell` keeps the deterministic fallback text `"The merchant refuses to buy this item."` when omitted, while `anti_get`, `anti_drop`, `anti_give`, and `anti_stack` stay on the bare invalid-position companion when no text is authored
- packet `SHOP SELL` / `SELL2` selected-character job/sex/empire/level restriction failure emits the same self-only `GC::SHOP INVALID_POS` companion and appends one self-only `CHAT_TYPE_INFO` rejection only when the template authors `sell_reject_message`; otherwise it preserves the older bare `INVALID_POS` rejection
- packet `SHOP BUY` against a still-open merchant window whose live actor/context or bound catalog snapshot has gone stale now emits one self-only `GC::SHOP END`, clears the active merchant context immediately, and still leaves gold/inventory unchanged
- packet `SHOP BUY`, packet `SHOP SELL` / `SHOP SELL2`, and the local `/shop_buy` harness against a still-open merchant window whose authored optional quest gate no longer matches the selected character's live quest-state flag likewise emit one self-only `GC::SHOP END`, clear the active merchant context immediately, and leave gold/inventory unchanged
- a successful warp interaction or exact-position transfer trigger while that merchant window is still open now prepends one self-only `GC::SHOP END` before the self transfer rebootstrap burst and clears the active merchant context immediately, so later `SHOP BUY` requests on the destination side fail closed until the player opens a fresh merchant window again
- the local `/shop_buy <slot>` debug harness now reuses those same merchant-family insufficient-gold / no-valid-placement / unknown-slot visible failures (`GC::SHOP NOT_ENOUGH_MONEY` / `GC::SHOP INVENTORY_FULL` / `GC::SHOP INVALID_POS`) instead of keeping a second placeholder or silent unknown-slot surface

### Frozen packet-path merchant error seam

The narrowest honest merchant-window failure contract is now live too:
- packet `SHOP BUY` insufficient-gold failure answers with one bare `GC::SHOP NOT_ENOUGH_MONEY`
- packet `SHOP BUY` no-valid-placement failure answers with one bare `GC::SHOP INVENTORY_FULL`
- packet `SHOP BUY` unknown-slot failure answers with one bare `GC::SHOP INVALID_POS`; anti-get/template-acquisition failure uses that same first frame and appends the owned info-chat rejection text described above
- packet `SHOP BUY` on a stale merchant window now answers with one bare `GC::SHOP END` instead of a merchant error subheader
- all three merchant error frames use only the common `SHOP (0x0810)` envelope plus the selected error subheader, with no extra payload bytes

This freeze is intentionally narrower than the whole failure surface:
- it applies only to packet `SHOP BUY` while an active merchant session still exists
- the stale-window `GC::SHOP END` path is a close-path companion, not an additional merchant error-subheader claim
- local `/shop_buy <slot>` now mirrors the same `GC::SHOP INVALID_POS` unknown-slot companion as the packet path for this first bootstrap merchant-buy surface

### Frozen bare server shop result codecs

The repository also owns the exact bare-frame codec shape for the remaining compatibility-oriented no-payload shop result subheaders in the current `ShopSub::GC` ordering:
- `SOLDOUT = 6`
- `SOLD_OUT = 9`
- `NOT_ENOUGH_MONEY_EX = 11`

Each currently freezes only the common server `SHOP` envelope (`0x0810`) plus the one-byte subheader payload, with no trailing fields.

This is a codec-only ownership step for later stock, extended-shop, and player-shop slices:
- the bootstrap NPC `BUY`, `SELL`, and `SELL2` runtime paths still do not emit `SOLDOUT`, `SOLD_OUT`, or `NOT_ENOUGH_MONEY_EX`
- the exact mapping between future merchant failure causes and these result subheaders remains capture-/slice-gated

### Frozen `GC::SHOP START_EX` codec seam

The legacy-compatible extended shop open packet is now frozen at the codec level:
- server family: `SHOP`, header `0x0810`
- subheader: `START_EX = 10`
- fixed fields after the subheader: `owner_vid uint32 LE`, `shop_tab_count uint8`
- the fixed fields are followed by exactly `shop_tab_count` tab records
- each tab record is `name[32]`, `coin_type uint8`, and `40` normal shop item entries
- each item entry uses the same layout as the existing `START` and `UPDATE_ITEM` item entries

The first runtime presentation seam is now owned for authored NPC `shop_preview` definitions:
- the existing flat `catalog` form remains unchanged and emits `GC::SHOP START`
- an authored `tabs` collection contains `1..255` ordered tab records; each tab carries a non-empty UTF-8 `name` of at most `32` wire bytes and `coin_type`, while the existing `catalog` entries select their zero-based tab with `tab` (omitted/zero preserves the flat-catalog form) and keep zero-based per-tab `slot`
- this first GREEN accepts only `coin_type = 0` (`gold`) on every tab; any secondary-coin value fails content validation rather than inventing debit semantics
- opening a visible authored tabbed merchant through the existing `INTERACT` path emits one self-only `GC::SHOP START_EX` with the actor VID and the authored tabs/items, including the already-owned item-template socket/attribute projection
- the active merchant presentation may still close through the already-owned `GC::SHOP END` lifecycle paths

Transaction behavior remains deliberately narrower than presentation:
- client `BUY` addressing is still only frozen for the flat catalog, so `BUY` against an authored multi-tab window stays fail-closed with no mutation or result frame until a dedicated tab-addressing capture owns it
- `SELL` / `SELL2` are likewise not widened by this presentation seam
- secondary-coin purchase/debit, `NOT_ENOUGH_MONEY_EX`, tax/empire multipliers, mall checkout, and player-shop `START_EX` remain out of scope

### Frozen `GC::SHOP UPDATE_ITEM` codec seam

The legacy client handles `GC::SHOP UPDATE_ITEM` as a merchant-slot refresh: it reads one `pos` byte plus one `packet_shop_item` payload and refreshes the shop window for that slot.
The repository now owns that packet shape at the codec level:
- server family: `SHOP`, header `0x0810`
- subheader: `UPDATE_ITEM = 2`
- payload after the subheader: `pos uint8` + one normal shop catalog item entry
- item entry layout matches the currently frozen `START` catalog entry layout: `vnum uint32 LE`, `price uint32 LE`, `count uint8`, `display_pos uint8`, three little-endian `int32` sockets, and seven `(type uint8, value int16 LE)` attributes

This is a codec-only compatibility seam for later stock/sold-out/player-shop refresh work.
The current bootstrap NPC `BUY`, `SELL`, and `SELL2` runtime paths still use the already-owned selected-character inventory refreshes plus their separately frozen merchant companions: packet `SHOP BUY` success is item-refresh-only, sell success is item/currency-refresh-only, and error paths use the owned bare merchant error frames.
They do not emit `UPDATE_ITEM` yet.
NPC merchant `SHOP BUY` / `BuyMerchantItem` / `GrantCarriedItem` compatible-stack merges stay count-only with destination presence-aware instance sockets/attributes authoritative (including explicit zero; omitted destination stays omitted so later encode may keep template fallback), and free-cell grant remainders stay omit→template encode rather than inventing template-copy onto instance presence (`docs/plans/2026-09-04-merchant-buy-compatible-merge-destination-wins-instance-sockets-attributes.md`, `docs/plans/2026-09-03-compatible-stack-merge-destination-wins-instance-sockets-attributes.md`).
Guest private-shop buy now emits this `UPDATE_ITEM` companion with `vnum = 0` for sold display slots, and whole-stack free-cell guest placement preserves the host live presence-aware instance sockets/attributes (including explicit zero) onto the guest `ITEM_SET` / persisted inventory while compatible-stack merges stay count-only with destination presence-aware instance sockets/attributes authoritative (including explicit zero; host/source presence discarded; omitted destination stays omitted; `docs/plans/2026-08-24-myshop-guest-buy-mutation-contract-freeze.md`, `docs/plans/2026-09-03-myshop-guest-buy-preserve-instance-sockets-attributes.md`, `docs/plans/2026-09-03-compatible-stack-merge-destination-wins-instance-sockets-attributes.md`).


### Owned `CG::MYSHOP` codec seam

The legacy client builds private-shop open requests as `CG::MYSHOP` (`0x0802`) with a fixed sign/count header plus a trailing packed item-table blob.
The repository now owns that packet shape at the codec level in `internal/proto/shop` (`HeaderClientMyShop`, `EncodeClientMyShop`, `DecodeClientMyShop`):

- client family: `MYSHOP`, header `0x0802`
- fixed payload after the common frame envelope: `sign[33]` (`SHOP_SIGN_MAX_LEN = 32` plus one NUL pad byte) then `count uint8`
- trailing blob: exactly `count` packed `TShopItemTable` records
- each packed table is 13 bytes: `vnum uint32 LE`, `count uint8`, packed `TItemPos` (`window_type uint8`, `cell uint16 LE`), `price uint32 LE`, `display_pos uint8`
- decode rejects unexpected header, `count > ShopHostItemMax` (`40`), and any payload whose length is not `34 + count*13`

This remains the owned codec seam for private-shop open requests:

- accepted host-only open presentation now lives beside this codec (see Owned accepted private-shop open presentation seam)
- guest browse open/leave/buy are owned separately below; empty-sign close companion is owned separately below
- partner-side open player-shop exchange `START` / `ACCEPT` busy rejects are now owned beside merchant/safebox/refine (see Owned partner-side open player-shop exchange busy-window reject seam); partner-side open cube `START` / `ACCEPT` busy-window rejection text is already owned beside that same gate (see Owned lab cube open/close presentation seam)
- template-authored `anti_myshop` now also fail-closes host-only open stock validation, in addition to projecting into `ITEM_SET.anti_flags`

### Owned `CG::MYSHOP` deny-no-response GAME dispatch seam

`internal/game` now routes the owned codec through a deny-no-response GAME hook:

- `HandleClientFrame` decodes `HeaderClientMyShop` via `DecodeClientMyShop` into `HandleMyShop`
- the default handler returns `ShopResult{Accepted: false}` so valid packets emit no frames, no error, and leave the session in `GAME` (no unexpected-packet disconnect)
- malformed payloads still fail closed at the codec/dispatcher boundary
- runtime wiring may now opt into the owned host-only accepted open presentation (see Owned accepted private-shop open presentation seam); the default stays fail-closed until that opt-in
- guest browse open/leave/buy are owned separately; partner player-shop exchange busy rejects are owned separately; exchange open-cube busy rejects are owned separately; MYSHOP/safebox/refine open/confirm cube rejects are owned; cube `r_info`/`r_list`/`m_info` are owned (`docs/plans/2026-08-25-cube-r-info-result-list-implementation.md`, `docs/plans/2026-08-25-cube-m-info-material-info-implementation.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); list / cancel / make stay deferred; empty-sign close companion is owned separately below

See `docs/plans/2026-08-23-myshop-deny-no-response-dispatch-contract-freeze.md`.

### Owned `GC::SHOP_SIGN` codec seam

The legacy server publishes private-shop signs as `GC::SHOP_SIGN` (`0x0811`) with a host VID plus a fixed NUL-padded sign field.
The repository now owns that packet shape at the codec level in `internal/proto/shop` (`HeaderServerShopSign`, `EncodeServerShopSign`, `DecodeServerShopSign`):

- server family: `SHOP_SIGN`, header `0x0811`
- payload after the common frame envelope: `vid uint32 LE` then `sign[33]` (`SHOP_SIGN_MAX_LEN = 32` plus one NUL pad byte)
- decode rejects unexpected header and any payload whose length is not `37`
- empty sign is a valid clear/close companion payload
- encode zero-pads / truncates into the fixed 33-byte field; decode stops at the first embedded NUL

The codec is now also used by the first host-only accepted open presentation:

- successful host-only open emits one live `GC::SHOP_SIGN` with host VID + non-empty sign
- empty-sign clear/close companion emission is owned separately below; guest browse open/leave/buy are owned separately
- partner-side open player-shop exchange `START` / `ACCEPT` busy rejects are now owned beside merchant/safebox/refine (see Owned partner-side open player-shop exchange busy-window reject seam); partner-side open cube `START` / `ACCEPT` busy-window rejection text is already owned beside that same gate (see Owned lab cube open/close presentation seam)

See `docs/plans/2026-08-23-shop-sign-codec-contract-freeze.md`.

### Owned partner-side open player-shop exchange busy-window reject seam

Open private shop now participates in the exchange busy-window gate with the same self-only info-chat already owned by merchant / safebox / refine (`docs/plans/2026-08-24-exchange-myshop-busy-window-reject-chat.md`):

- requester-side open private shop (`hasActiveMyShopOpen`) rejects `EXCHANGE START` with one self-only `CHAT_TYPE_INFO` `You cannot trade while another trade window is open.`, creates no pairing, and leaves the shop open
- partner-side open private shop rejects `EXCHANGE START` with one self-only `CHAT_TYPE_INFO` `That player cannot trade right now.`, queues no peer frames, creates no pairing, and leaves the partner shop open
- `EXCHANGE ACCEPT` (first or second) and commit-time busy drift reuse those same requester/partner strings, then self/peer `GC::EXCHANGE END` (shell cleared), with no inventory/gold mutation; the private shop stays open
- when both sides are busy, requester busy text wins (local-first), matching merchant/safebox/refine ordering
- shared-world publishes a peer-visible open-private-shop busy bit so partner START/ACCEPT/commit can observe it
- partner-side open cube `START` / `ACCEPT` busy-window rejection text is already owned beside that same gate (see Owned lab cube open/close presentation seam)

### Owned accepted private-shop open presentation seam

The first host-only accepted open path is now owned on top of the codec + deny-no-response hook:

- valid `CG::MYSHOP` may become `Accepted: true` only after sign/count/stock/busy-shell gates pass
- success remembers a same-socket private-shop open/busy flag and emits one owned `GC::SHOP_SIGN` (`host VID` + non-empty sign)
- empty sign / zero count / duplicate or invalid stock / `anti_give|anti_myshop` / open merchant|safebox|refine|cube stay fail-closed with no second live `SHOP_SIGN`
- busy shells reject with the same self-only requester busy info-chat already owned by exchange START for merchant/safebox/refine/cube; an active same-socket bootstrap exchange is **not** a busy reject for host `CG::MYSHOP` open
- worn `EquipmentSlotBody` rejects with self-only `CHAT_TYPE_INFO` `You must unequip your armor to open a private shop.`
- non-empty signs that match the bootstrap banword list reject with self-only `CHAT_TYPE_INFO` `You can't give your shop an invalid name.` after armor and before stock walk, with no bag debit / no open (`docs/plans/2026-08-27-myshop-open-banword-sign-reject.md`)
- listed `anti_give|anti_myshop` stock rejects with self-only `CHAT_TYPE_INFO` `Cash items cannot be sold in a private shop.` when the template omits `myshop_reject_message`
- listed `anti_give|anti_myshop` stock with non-empty template-authored `myshop_reject_message` emits that trimmed text instead (`docs/plans/2026-08-27-myshop-open-myshop-reject-message.md`)
- listed locked stock rejects with self-only `CHAT_TYPE_INFO` `Items currently in use cannot be sold in a private shop.`
- listed equipped stock rejects with self-only `CHAT_TYPE_INFO` `Equipped items cannot be sold in a private shop.` after cash-item and before locked (`docs/plans/2026-08-27-myshop-open-equipped-stock-reject-chat.md`)
- listed-price gold overflow past `math.MaxInt32` rejects with self-only `CHAT_TYPE_INFO` `You cannot open a private shop because it would exceed 2 Billion Yang.` after armor and before banword/stock walk (sum every request-table listed `price` plus live gold; no stock-row resolution required yet — `docs/plans/2026-08-27-myshop-open-gold-overflow-gate-reorder.md`)
- already-open host second accepted-decode `CG::MYSHOP` (non-empty sign + non-zero count) clears/closes with the owned empty-sign companion after other busy shells and body-armor, before gold/banword/stock: one empty-sign `GC::SHOP_SIGN` to self + peer around-broadcast, guest browse cleared with one guest-only `GC::SHOP END` as already owned, no busy INFO, no bag refund / inventory/quickslot/gold/persistence mutation (`docs/plans/2026-08-27-myshop-open-already-open-second-open-empty-sign-close.md`); empty-sign / zero-count second packets stay silent and leave the shop open; armor still wins over already-open close
- structural stock fails (empty sign / zero count / missing cell / count-vnum mismatch / duplicate display) stay silent/no-frame
- after those gates, the bag branch prefers an unlisted carried unlocked unequipped silk bag (`vnum = 71049`) when present: accepted open skips ordinary `50200` consume, leaves inventory/quickslots/gold unchanged by the bag branch, and emits bag-less live `GC::SHOP_SIGN` (+ peer around-broadcast as already owned) without inventing GD/DB `MYSHOP_PRICELIST_*` packets (`docs/plans/2026-08-27-myshop-silk-bag-71049-consume-skip.md`); listed-only / locked-only silk bags do not unlock that path; silk-path success also replaces the same-socket process-local remembered unit-price map with `unitPrice = listed_price / listed_count` per distinct listed stock `vnum` and persists that map on the selected character account FileStore as optional `myshop_unit_prices` so a later silk-bag `ITEM_USE` / `/use_item` can rematerialize `MyShopPriceList` command chat across reconnect / process restart without GD/DB packets (`docs/plans/2026-08-28-myshop-bag-use-openprivateshop-pricelist.md`, `docs/plans/2026-08-29-myshop-unit-prices-durable-filestore.md`)
- otherwise accepted open requires one carried unlocked ordinary shop bag (`vnum = 50200`) whose cell is not also listed in this open's stock table; success consumes exactly one bag (lowest eligible cell), persists inventory/quickslots, emits self-only bag `ITEM_UPDATE`/`ITEM_DEL` (+ emptied-cell `QUICKSLOT_DEL` when needed) before the owned live `GC::SHOP_SIGN`, and peer around-broadcast stays owned; missing / listed-only / locked-only bag stays silent/no-frame with no open (`docs/plans/2026-08-27-myshop-shop-bag-50200-require-consume.md`)
- on those accepted success paths only, an active same-socket bootstrap exchange is cancelled before the live `SHOP_SIGN`: ordinary bag → bag refresh → self `GC::EXCHANGE END` → live `SHOP_SIGN` (peer queued `END` then around-broadcast live sign); silk → self `END` → live `SHOP_SIGN` (peer queued `END` then live sign); cancel clears pairing/display/accept with no inventory/equipment/quickslot/gold/ground mutation from the cancel itself (`docs/plans/2026-08-28-myshop-open-cancel-active-exchange.md`)
- reject paths (armor / gold / banword / cash / equipped / locked / structural silent / missing-bag / merchant|safebox|refine|cube busy) leave any open exchange shell cancellable and do not emit `SHOP_SIGN`
- open does not yet remove listed carried stock, invent GD/DB silk-bag pricelist packets, polymorph, Canada-locale banword bypass, DB banword reload, or quest-running open blocks
- carried ordinary shop-bag (`50200`) / silk-bag (`71049`) `ITEM_USE` / `/use_item` is the owned client-visible private-shop setup companion (`docs/plans/2026-08-28-myshop-bag-use-openprivateshop-pricelist.md`): success never consumes the bag; busy merchant/safebox/refine/myshop/cube/exchange rejects with self-only `CHAT_TYPE_INFO` `You cannot use a shop bag or silk bag while another trade window is open.`; worn body armor reuses `You must unequip your armor to open a private shop.`; ordinary bag success emits one self-only `CHAT_TYPE_COMMAND` `OpenPrivateShop`; first silk USE in the same-socket session rematerializes remembered unit prices (hydrated from durable `myshop_unit_prices` on select/EnterGame when present) as `MyShopPriceList <vnum> <unitPrice>` (dummy `MyShopPriceList 1 0` when empty) then `OpenPrivateShop`, and later same-session silk USE emits only `OpenPrivateShop`
- accepted open success deactivates listed auto-potion `socket0` (`vnum` in `72723..72730` with live/effective `socket0 == 1` → `0`) via the minimal per-instance inventory sockets substrate: seed instance sockets from the resolved template when absent, clear `socket0` only, persist the host inventory with the open Save boundary, and emit self-only `ITEM_UPDATE` after any bag refresh and before exchange `END` / live `SHOP_SIGN` (ordinary bag → bag refresh → auto-potion `ITEM_UPDATE`(s) → `END` (if any) → `SHOP_SIGN`; silk → auto-potion `ITEM_UPDATE`(s) → `END` (if any) → `SHOP_SIGN`); listed cells with `socket0 != 1`, non-auto / non-listed cells, and reject/busy/missing-bag/already-open-close paths stay non-mutating (`docs/plans/2026-08-28-myshop-open-auto-potion-socket0-deactivate.md`); auto-potion USE/affects, shopkeeper polymorph / horse / mount teardown, `MYSHOP_PRICELIST`, quest-running, and bag-missing INFO stay deferred
- while the same-socket private-shop open/busy flag is set, host item mutations fail closed with no frames (packet `ITEM_USE` / `ITEM_USE_TO_ITEM` / `ITEM_MOVE` / `ITEM_DROP` / `ITEM_DROP2` / `ITEM_PICKUP` / `ITEM_GIVE`, slash `/use_item` / `/inventory_move` / `/equip_item` / `/unequip_item`, open-presentation safebox check-in/out/move, and refine preview/confirm); empty-sign close clears the lock
- while the same-socket private-shop open/busy flag is set, host `CG::MOVE` / self-targeted `CG::SYNC_POSITION` fail closed with no frames and no live/persisted position mutation (shop stays open — no walk-away auto-close / no reject chat; oracle `CanMove` style — `docs/plans/2026-08-29-myshop-open-host-move-fail-closed-contract-freeze.md`); empty-sign close clears the deny
- accepted open also `EnqueueToVisibleSessions` the same live `GC::SHOP_SIGN` bytes to currently visible peer sessions (host still returns bag refresh frames when the ordinary `50200` path ran, otherwise bag-less silk success is `END` (when cancelling) then one self `SHOP_SIGN`; no second host self sign through the peer queue)
- guest browse open/leave/buy are owned separately below; exchange open-cube busy rejects are owned separately; MYSHOP/safebox/refine open/confirm cube rejects are owned; cube `r_info`/`r_list`/`m_info` are owned (`docs/plans/2026-08-25-cube-r-info-result-list-implementation.md`, `docs/plans/2026-08-25-cube-m-info-material-info-implementation.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); `/cube list` / `/cube cancel` / `/cube close` / make / make-all / percent seams are owned (`docs/plans/2026-08-26-cube-list-cancel.md`); empty-sign close companion is owned separately below; partner open-private-shop exchange busy rejects are owned separately; view-entry rematerialization of a remembered live sign is owned separately below

See `docs/plans/2026-08-23-myshop-accepted-open-presentation-contract-freeze.md`, `docs/plans/2026-08-26-myshop-open-reject-chat-hardening.md`, `docs/plans/2026-08-27-myshop-shop-bag-50200-require-consume.md`, `docs/plans/2026-08-27-myshop-silk-bag-71049-consume-skip.md`, `docs/plans/2026-08-27-myshop-open-banword-sign-reject.md`, and `docs/plans/2026-08-27-myshop-open-myshop-reject-message.md`, and `docs/plans/2026-08-27-myshop-open-gold-overflow-gate-reorder.md`, and `docs/plans/2026-08-27-myshop-open-already-open-second-open-empty-sign-close.md`, and `docs/plans/2026-08-28-myshop-open-cancel-active-exchange.md`, and `docs/plans/2026-08-28-myshop-open-auto-potion-socket0-deactivate.md`.

### Owned host-only MYSHOP empty-sign close companion seam

Host-only accepted open now also owns the first empty-sign clear/close companion:

- while the same-socket private-shop open/busy flag is set, lifecycle teardown (`/phase_select` / `/quit` / `/logout`, practice-mob floor, exact-position transfer/warp) clears that flag and emits one owned empty-sign `GC::SHOP_SIGN` (`host VID` + empty sign)
- the same empty-sign bytes are also `EnqueueToVisibleSessions` to currently visible peer sessions when the flag was open; already-closed close stays silent for both host and peers
- already-closed paths emit no MYSHOP empty-sign frame; inventory/gold stay unchanged
- lab `/close_myshop` reuses the same helper and stays silent when already closed; no new close packet family is invented here
- ordering beside already-owned busy-shell teardown keeps merchant `GC::SHOP END` before empty-sign `SHOP_SIGN`, and empty-sign before exchange `END` when those shells close together; peer sign fanout is additive beside those host frames
- guest browse open/leave/buy are owned separately below; partner player-shop exchange busy rejects are owned separately; exchange open-cube busy rejects are owned separately; MYSHOP/safebox/refine open/confirm cube rejects are owned; cube `r_info`/`r_list`/`m_info` are owned (`docs/plans/2026-08-25-cube-r-info-result-list-implementation.md`, `docs/plans/2026-08-25-cube-m-info-material-info-implementation.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); list / cancel / make stay deferred; view-entry rematerialization of a remembered live sign is owned separately below

See `docs/plans/2026-08-23-myshop-close-sign-clear-contract-freeze.md`.

### Owned MYSHOP peer SHOP_SIGN around-broadcast seam

Accepted host-only open/close now also own peer around-broadcast of the already-owned live/empty `GC::SHOP_SIGN` frames:

- accepted open keeps the host-return live `SHOP_SIGN` unchanged and additionally fans the same bytes to currently visible peer sessions via `EnqueueToVisibleSessions`
- empty-sign close companions keep the host-return empty-sign frame unchanged and additionally fan the same empty-sign bytes to currently visible peers when the open flag was set
- peer fanout skips bootstrap HP-floor peers the same way other peer item/appearance frames do
- guest browse open/leave/buy are owned separately; exchange open-cube busy rejects are owned separately; MYSHOP/safebox/refine open/confirm cube rejects are owned; cube `r_info`/`r_list`/`m_info` are owned (`docs/plans/2026-08-25-cube-r-info-result-list-implementation.md`, `docs/plans/2026-08-25-cube-m-info-material-info-implementation.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); list / cancel / make stay deferred

See `docs/plans/2026-08-24-myshop-peer-shop-sign-around-broadcast-contract-freeze.md`.

### Owned MYSHOP peer SHOP_SIGN view-entry rematerialization seam

Already-open private shops now also rematerialize one live `GC::SHOP_SIGN` when a peer newly becomes visible to the host:

- accepted open remembers the non-empty sign beside the shared-world MyShop busy bit for the life of the open presentation
- Join / EnterGame trailing peer bootstrap and relocate/transfer visibility adds deliver exactly one rematerialized live `SHOP_SIGN` (`host VID` + remembered sign) after ordinary peer character add/info/update frames
- empty-sign close / Leave / reclaim clear the remembered sign with the busy bit; closed hosts rematerialize nothing on later view-entry
- bootstrap HP-floor peers are skipped the same way other peer item/appearance frames are
- guest browse open/leave/buy are owned separately; exchange open-cube busy rejects are owned separately; MYSHOP/safebox/refine open/confirm cube rejects are owned; cube `r_info`/`r_list`/`m_info` are owned (`docs/plans/2026-08-25-cube-r-info-result-list-implementation.md`, `docs/plans/2026-08-25-cube-m-info-material-info-implementation.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); list / cancel / make stay deferred

See `docs/plans/2026-08-24-myshop-peer-shop-sign-view-entry-rematerialization-contract-freeze.md`.

### Owned MYSHOP guest browse open presentation seam

Visible peers may now open a guest-only stock table against an already-open private shop:

- guest ingress is `CG::ON_CLICK` (`0x0A02`) targeting the host VID; non-open-MyShop / unsupported click targets keep the existing silent fail-closed no-frame guard
- accepted host open remembers the validated stock listing (`display_pos`, `vnum`, `count`, `price`, source carried cell) beside the shared-world MyShop busy bit / sign; empty-sign close / Leave / reclaim clear that listing with the busy bit
- success emits exactly one guest-only `GC::SHOP START` (`OwnerVID` = host VID + fixed `[ShopHostItemMax]` table filled by remembered `display_pos`); sockets/attributes project from the host's current live matching carried cell via presence-aware `EffectiveSockets` / `EffectiveAttributes` (instance presence including explicit zero wins over template; omitted keeps template fallback encode), otherwise that display slot stays empty (`TestGameRuntimeMyShopGuestBrowsePrefersInstancePresenceOverTemplate`)
- guest silent/no-frame when dead / at bootstrap HP floor, or when the guest currently has own open MYSHOP; guest open merchant / safebox / refine / exchange / cube rejects with the already-owned requester busy info-chat string and no START
- host open exchange / safebox / refine rejects with the already-owned partner busy info-chat string and no START (host open MYSHOP is required for success and is not itself a reject)
- open still does not remove carried stock or mutate gold on browse; browse does not re-emit `SHOP_SIGN` or invent a distance gate on open
- guest leave is now owned: `CG::SHOP END` while browsing emits one guest-only `GC::SHOP END` and clears the remembered browse association; host empty-sign close / Leave / reclaim queues the same guest END while clearing host stock/busy; guest `/phase_select` / `/quit` / `/logout`, practice-mob floor, and transfer/warp prepend one guest END when browse is open; already-closed END stays silent
- duplicate / out-of-range host `display_pos` now also fail closed on accepted open so guest START indexing stays unambiguous
- guest private-shop buy is now owned (see Owned MYSHOP guest private-shop buy mutation seam below); guest `SHOP SELL` / `SELL2` while browsing a private shop are now owned as fail-closed silent/no-mutation rejects (`docs/plans/2026-08-25-myshop-guest-sell-while-browsing-fail-closed.md`)

See `docs/plans/2026-08-24-myshop-guest-browse-open-presentation-contract-freeze.md`.
See `docs/plans/2026-08-24-myshop-guest-browse-leave-end-contract-freeze.md`.
See `docs/plans/2026-08-24-myshop-guest-buy-mutation-contract-freeze.md`.

### Owned lab cube open/close presentation seam

Lab cube open/close is owned outside the MYSHOP family (`docs/plans/2026-08-25-cube-open-close-presentation-busy-bit.md`): `/open_cube` / `/close_cube` command-chat presentation plus peer-visible cube busy bit. Open cube now also rejects host `CG::MYSHOP` open, guest browse open, `/open_safebox` / successful `/safebox_password`, and refine confirm beside the already-owned exchange busy rejects (`docs/plans/2026-08-25-myshop-safebox-refine-cube-busy-rejects.md`). Guest `SHOP SELL` / `SELL2` while browsing are owned fail-closed (`docs/plans/2026-08-25-myshop-guest-sell-while-browsing-fail-closed.md`); cube `r_info`/`r_list`/`m_info` are owned (`docs/plans/2026-08-25-cube-r-info-result-list-implementation.md`, `docs/plans/2026-08-25-cube-m-info-material-info-implementation.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); list / cancel / make stay deferred.

### Owned MYSHOP guest private-shop buy mutation seam

Guest `CG::SHOP BUY` while browsing an already-open private shop is now owned:

- ingress reuses owned `HandleShopBuy` / `ClientBuyPacket.CatalogSlot` as the host `display_pos` when `activeGuestMyShopHostVID != 0` and no same-socket NPC merchant window is open; merchant buy keeps the already-owned path; no-browse / no-merchant stays silent
- distance `ApproxDistance > 2000` (or host no longer a live same-map peer) rejects with one self-only `CHAT_TYPE_INFO` `You are too far away from the shop to buy something.` and no shop error frame / no mutation; browse stays open
- success transfers the matched live host carried stack into the guest, debits guest gold and credits host gold by the remembered listed price (no empire `*3`, tax deferred at full price), clears that remembered stock row, persists both account snapshots, emits guest/host inventory + gold refreshes (no bare `GC::SHOP OK`), and emits `GC::SHOP UPDATE_ITEM` with `vnum = 0` for that display slot to remaining browsing guests (buyer receives it in the direct buy burst; other guests via shared-world fanout)
- multi-guest fan-out is now session-proven: when a second guest is still browsing the same open host, that watcher receives exactly one queued `UPDATE_ITEM(vnum=0)` for the sold `display_pos` with no watcher inventory/gold mutation, and a later watcher buy of that cleared slot fails sold-out/invalid (`docs/plans/2026-08-24-myshop-guest-buy-multi-guest-update-item-fanout.md`)
- insufficient gold → bare `GC::SHOP NOT_ENOUGH_MONEY`; no placement → bare `GC::SHOP INVENTORY_FULL`; never-listed / out-of-range → bare `GC::SHOP INVALID_POS`; already-cleared / live stock mismatch → bare `GC::SHOP SOLD_OUT` / `SOLDOUT`; host gold-carrier overflow stays silent fail-closed
- guest `SHOP SELL` / `SELL2` while browsing a private shop are owned fail-closed with no frames and no inventory/gold/host mutation (`docs/plans/2026-08-25-myshop-guest-sell-while-browsing-fail-closed.md`); ordinary shop-bag `50200` consume on host open is owned (`docs/plans/2026-08-27-myshop-shop-bag-50200-require-consume.md`); tax/empire multipliers and silk-bag `MYSHOP_PRICELIST` DB rematerialize stay deferred; silk-bag `71049` consume-skip on open is owned (`docs/plans/2026-08-27-myshop-silk-bag-71049-consume-skip.md`); craft-slot add/del → `cube info` is owned (`docs/plans/2026-08-25-cube-add-del-slot-binding-implementation.md`); list / cancel / make stay deferred (cube `r_info`/`r_list`/`m_info` owned separately)

See `docs/plans/2026-08-24-myshop-guest-buy-mutation-contract-freeze.md`, `docs/plans/2026-08-24-myshop-guest-buy-multi-guest-update-item-fanout.md`, and `docs/plans/2026-08-25-myshop-guest-sell-while-browsing-fail-closed.md`.

#### Private-shop buy identity exception

Item identities are only unique within one character, so the identity of a stack listed in a private shop can already be used by something the buying guest carries or wears (for example two characters that each hold their first item both own identity 1). The guest buy used to fail closed in that case, with no frames and no debit, because the guest placement could not tell the two items apart. The runtime now resolves the collision before placing the stack:

- When the listed stack's identity already appears in the guest's live inventory or equipment, the buy is not rejected. It completes with a fresh free identity allocated as for the other partial-identity paths: the highest identity in the guest's live inventory and equipment plus one. When that maximum is unavailable because an identity at the largest value is in use, the lowest identity free in the guest's inventory and equipment is used. Only the guest's identities are consulted; the host loses the stack, so its identities do not constrain the fresh one.
- The accepted buy keeps the ordinary burst: the guest receives `ITEM_SET` for the new cell, the gold `PLAYER_POINT_CHANGE` debit and `UPDATE_ITEM` with `vnum = 0` for the sold display slot; the host receives `ITEM_DEL` and the gold credit. Reloaded accounts show no repeated identity for either character, and what the guest already carried or wore keeps its identity, cell and count. Presence-aware sockets and attributes of the listed stack carry over to the placed stack as before.
- A collision with a worn guest item is resolved the same way as a collision with a carried one.
- A compatible same-`vnum` guest stack that can absorb the whole count still merges it: the guest receives `ITEM_UPDATE`, the merged stack keeps the guest's identity with the summed count, and the listed identity is not stored. When a merge absorbs only part of the count, the remainder is placed in a free cell under the fresh identity.
- Without a collision the stack keeps its current identity, exactly as before.
- Everything else stays fail-closed with no frames and no live or saved mutation, and the private shop stays open with the stack listed: the lack of any free identity (the stack is then left unchanged, so a placement into a new cell is still refused when the guest account is saved, while a merge that absorbs the whole count stores no identity and is unaffected), and a failure to save either account (the guest account is restored when the host save fails). The current bare `GC::SHOP NOT_ENOUGH_MONEY`, `GC::SHOP INVENTORY_FULL` and sold-out / invalid-position answers are unchanged. The exchange finalize identity rejection and `player.PickupGroundItem` keep rejecting a duplicate identity for every other caller.

This exception is frozen by `TestGameRuntimeMyShopGuestBuyReusedIdentityVariants`, `TestGameRuntimeMyShopGuestBuyReusedIdentityFailsClosed`, `TestGameRuntimeMyShopGuestBuyReusedIdentityKeepsAnswers` and `TestMyShopGuestBuyIdentityAllocatorBounds`.

### Frozen `GC::ITEM_UPDATE` codec seam

The legacy client handles `GC::ITEM_UPDATE` as a count/socket/attribute refresh for an already-known item cell.
The repository now owns that packet shape at the codec level:
- server family: item update, header `0x0514`
- payload: `TItemPos` (`window_type uint8`, `cell uint16 LE`) + `count uint8` + three little-endian `int32` sockets + seven `(type uint8, value int16 LE)` attributes
- unlike `GC::ITEM_SET`, this packet does not carry `vnum`, flags, anti-flags, or highlight

This packet shape is now reused by the first lighter-weight runtime refresh slice.
The current bootstrap merchant buy path still emits `ITEM_SET` for changed non-empty stacks, and whole-stack merchant sells still emit `ITEM_DEL` for removed stacks.
Partial-stack `SHOP SELL2` success now emits `ITEM_UPDATE` for the already-known carried cell instead of replaying a full `ITEM_SET` with `vnum`, flags, anti-flags, or highlight. That count-only refresh projects presence-aware instance sockets/attributes via ordinary `EffectiveSockets` / `EffectiveAttributes` (instance presence including explicit zero wins over template; omitted instance keeps template fallback) while only the stack count changes, and the remainder keeps an independent presence clone so later writes cannot alias the pre-sell live inventory pointer (`docs/plans/2026-09-05-merchant-sell-partial-remainder-preserve-instance-sockets-attributes.md`).

### Runtime-locked item sell guard

The bootstrap item instance model now carries a runtime `locked` flag so merchant sell validation can preserve a narrow legacy-style guard for items that should remain visible in carried inventory but temporarily cannot be sold.
For this slice:
- account and login-ticket stores round-trip the `locked` bit as part of each carried/equipped item instance
- carried-item slot movement preserves the lock bit while clearing equipment state as before
- packet `SHOP SELL` / `SHOP SELL2` reject locked carried items before mutation
- rejection emits the same self-only `GC::SHOP INVALID_POS` frame used by the current anti-sell / equipped-item sell guards
- live inventory, live gold, persisted inventory, and persisted gold remain unchanged on the locked-item rejection path

This is still a bootstrap runtime guard, not a full legacy item-lock system:
- the current runtime does not yet own lock acquisition/release packets or timers
- equipment, trade, storage, drop, and personal-shop lock semantics remain later slices
- no new gameplay client-visible lock state packet is introduced in this slice

The loopback-only runtime snapshots now expose that authored/loaded lock state for QA and operator debugging:
- `/local/inventory/{name}` includes optional `locked: true` on carried item rows whose live runtime item is locked
- `/local/equipment/{name}` includes optional `locked: true` on equipped item rows whose live runtime item is locked
- unlocked rows omit the field to preserve the compact existing snapshot shape

### Frozen `GC::SHOP UPDATE_PRICE` codec seam

The legacy client packet headers define `GC::SHOP UPDATE_PRICE` as a merchant-window price refresh with one signed Elk amount:
- server family: `SHOP`, header `0x0810`
- subheader: `UPDATE_PRICE = 3`
- payload after the subheader: `iElkAmount int32 LE`

The repository now owns that packet shape at the codec level only.
The current bootstrap NPC `BUY`, `SELL`, and `SELL2` runtime paths still do not emit `UPDATE_PRICE`; runtime use remains capture-/slice-gated.

The first repository-owned carried placement contract now lives beside this document in `item-stack-bootstrap.md`:
- validate merchant grants against template `stackable` / `max_count`
- prefer one deterministic full merge into an existing compatible carried stack
- otherwise allow deterministic full fan-out across several existing compatible non-locked carried stacks
- otherwise allow deterministic existing-stack fan-out plus one fresh carried slot while skipping locked stacks
- otherwise claim one deterministic fresh carried slot
- otherwise fail closed

## Explicit unknowns before full GREEN ownership

The following are still intentionally unknown and must be captured or pinned by RED tests before broader implementation claims:
- the final semantic meaning of the first trailing byte in client `SHOP BUY`
- whether later compatibility work must widen the current owned buy success burst (`ITEM_SET` / `ITEM_UPDATE` refreshes only, with no extra bare `GC::SHOP OK`) by emitting the now-owned `UPDATE_ITEM` codec, `UPDATE_PRICE`, or both to keep the client UI fully stable
- whether explicit `GC::SHOP END` is mandatory on every close path while the socket remains alive in `GAME`
- whether multi-tab addressing changes the future meaning of `catalog_slot`

The flat-vs-extended open question is resolved only for authored NPC presentation: flat catalogs keep `START`, while tabbed catalogs use `START_EX`. Multi-tab `BUY` addressing remains the implementation gate.
The repository should not pretend the remaining unknowns are solved before tests or captures prove them.

## Bootstrap sell-back packet/runtime seam

The client-originated sell packet layouts are now owned as packet ingress plus the first live merchant-window runtime path:
- `SELL(slot)` is decoded in `GAME` and routed to the shop-sell handler when one is configured.
- `SELL2(slot,count)` is decoded in `GAME` and routed to the shop-sell2 handler when one is configured.
- The generic game-flow default handlers still reject both requests silently with no response and no phase change.
- The shipped bootstrap `gamed` runtime now configures both handlers while a structured merchant `shop_preview` window is active.

The first live sell-back contract remains intentionally narrow:
- sell requests target carried inventory slots only
- `SELL(slot)` uses count `0`, meaning the full current stack
- `SELL2(slot,count)` sells the requested count; count `0` and counts larger than the current stack fail closed instead of silently widening into a whole-stack sell
- explicit zero-count `SELL2` is rejected before credit calculation or mutation, returns bare self-only `GC::SHOP INVALID_POS` while a merchant window is active, and leaves live plus persisted inventory/currency unchanged
- accepted sells remove the whole stack or decrement the stack count and credit the selected character's live gold total with the owned template-authored or template-derived sell credit only when both the credited amount and resulting gold value fit the current signed `PLAYER_POINT_CHANGE` carrier
- templates with non-zero `shop_sell_price` use that authored value as the explicit per-unit sell credit: `shop_sell_price * sold_count`; this branch bypasses the older derived `/5` and 3% tax floors because the authored sell price is already the content-owned runtime credit
- when `shop_sell_price` is omitted or zero, ordinary sell credit derives from loaded item-template `shop_buy_price` as `floor((shop_buy_price * sold_count) / 5)` minus `floor(3% tax)`
- when `shop_sell_price` is omitted or zero, templates flagged `sell_count_per_gold` follow the legacy count-per-gold branch first: use `floor(sold_count / shop_buy_price)` when `shop_buy_price > 0`, or `sold_count` when it is zero, then apply the same `/5` and 3% tax floor; if the resulting credit is zero, the bootstrap runtime fails closed
- templates flagged `anti_sell` or `anti_stack` fail closed before credit calculation and leave live plus persisted inventory/currency unchanged; `anti_stack` still returns bare self-only `GC::SHOP INVALID_POS`, while `anti_sell` returns that same merchant invalid-position companion and then appends one self-only `CHAT_TYPE_INFO` rejection text sourced from template `sell_reject_message` when present or the deterministic fallback `"The merchant refuses to buy this item."` when omitted
- the player mutation boundary also exposes a template-backed sell helper that rejects `anti_sell` / `anti_stack` templates, template/item-`vnum` mismatches, invalid template metadata, invalid counts, malformed carried item snapshots (`id = 0`, `vnum = 0`, or stale equipment-slot metadata on an unequipped carried item), live carried stacks above the template-authored `max_count`, locked carried items, equipped carried items, selected-character job/sex/empire/level restrictions, and zero-credit pricing before mutating live inventory or gold
- successful template-backed sell uses the same template-derived `MerchantSellCredit` calculation as the packet/runtime sell path, then delegates to the existing credit mutation so whole-stack and partial-stack state results stay aligned
- selected-character `min_level` and empire anti-flag restrictions are checked through the same template-use guard as job/sex anti-flags; packet `SHOP BUY`, packet `SHOP SELL` / `SELL2`, and the template-backed player-runtime sell helper all fail closed before inventory, quickslot, gold, or persistence mutation when the selected character fails an authored `anti_empire_a` / `anti_empire_b` / `anti_empire_c` guard or is below the authored minimum level (`docs/plans/2026-08-22-merchant-buy-sell-empire-restriction-matrix.md`)
- the updated selected-character snapshot is persisted before the live shared-world registration is refreshed
- if a still-live owner has already taken runtime-only practice-mob retaliation HP loss before an accepted sell, the sell persistence writes only the merchant-owned inventory/quickslot/gold changes and keeps the persisted bootstrap HP point at its pre-retaliation value; a later reconnect rebuilds from that pre-retaliation HP while preserving the accepted sell result
- if persistence/writeback fails, the runtime rolls the selected character's live gold and carried inventory back to the pre-sell snapshot, emits no success frames, and leaves the persisted account snapshot unchanged
- whole-stack success emits self-only `ITEM_DEL(slot)`, then zero or more self-only `QUICKSLOT_DEL(position)` frames for item quickslots that referenced the removed carried slot, then self-only `PLAYER_POINT_CHANGE(type = POINT_GOLD, amount = credited_elk, value = new_gold)`
- partial-stack success emits self-only `ITEM_UPDATE(slot, remaining_count)`, preserving the loaded template-authored display sockets/attributes for that carried item, then self-only `PLAYER_POINT_CHANGE(type = POINT_GOLD, amount = credited_elk, value = new_gold)`; it does not delete quickslots because the item remains at the source cell
- packet `SHOP SELL` / `SHOP SELL2` success does not append an extra bare self-only `GC::SHOP OK`; the owned visible success companion is the item refresh plus gold `POINT_CHANGE`
- invalid slots, malformed carried item snapshots, locked carried items, equipped items, explicit `SELL2` count `0`, over-count `SELL2`, live carried stacks above the template-authored `max_count`, zero unit price, computed sell-credit overflow, resulting-gold carrier overflow, and other arithmetic overflow fail closed without mutating live or persisted state
- `anti_sell` is the only current merchant sell rejection that appends a template-authored self-only info chat after `GC::SHOP INVALID_POS`; adjacent invalid-price/stack/count/equipment/lock/restriction failures keep the narrower merchant-family error frame only until their own UI text contracts are frozen
- an invalid packet/runtime sell while an active merchant window exists returns bare self-only `GC::SHOP INVALID_POS`
- stale active merchant context still returns `GC::SHOP END`, clears the active context, and leaves inventory/currency unchanged
- if a socket already lost live shared-world ownership because another session reclaimed the same selected character, packet `SHOP SELL` / `SHOP SELL2` may still return the same self-local sell success burst (`ITEM_DEL` or `ITEM_UPDATE` plus gold `PLAYER_POINT_CHANGE`) to that stale socket
- that stale sell mutation must not persist updated `gold` or `inventory`
- that stale sell mutation must not replace the replacement live owner's exact-name loopback inventory/currency snapshots
- no peer-facing packets are emitted from that stale socket for this bootstrap merchant-sell path

The packet/runtime path now loads the item shop-sell price, shop-buy price, count-per-gold flag, first anti-sell policy, and anti-sell rejection text through `itemstore.Template.shop_sell_price`, `itemstore.Template.shop_buy_price`, `itemstore.Template.sell_count_per_gold`, `itemstore.Template.anti_sell`, and `itemstore.Template.sell_reject_message`. Non-zero `shop_sell_price` is preferred as explicit per-unit sell credit; otherwise the runtime applies the legacy-compatible count/price branch before the shared `/5` and 3% tax floors. Template-authored sell credit is still clamped to the current signed point-change carrier used by the bootstrap gold refresh; over-carrier credit or resulting gold fails closed with `INVALID_POS` while preserving live and persisted inventory/currency. The first runtime-locked and malformed carried item-instance guards are also owned for packet sell-back: locked or invalid carried items fail closed with `INVALID_POS` and leave live plus persisted inventory/currency unchanged. This still is not a full 1:1 pricing claim: broader bound-item policy, locale-specific tax variants, and final UI/result choreography remain later slices.

This slice owns the state mutation and smallest visible merchant-window companion only. It still does not freeze richer sell-result packets, merchant stock updates, tax formulas, or final client UI refresh choreography.

## Explicit non-goals

This slice does **not** yet freeze:
- full compatibility-grade sell-price rules including broader bound item-instance policy and locale-specific tax variants
- final client-visible sell-result choreography beyond `ITEM_DEL` / `ITEM_UPDATE` plus gold `POINT_CHANGE`
- personal-shop (`MYSHOP`) runtime open/close/browse/buy behavior beyond the owned codec shape
- merchant stock depletion
- merchant refresh timers
- secondary-coin purchase/debit and multi-tab `BUY` addressing beyond the owned gold-tab `START_EX` presentation
- safebox, mall, or storage integration
- quest-driven merchant dialogs or special-case shop scripts

## Temporary local debug harness beside wire ownership

The bootstrap runtime now accepts the client `SHOP BUY` packet family as the primary ingress for the first buy-only merchant path:
- resolve merchant context through the already-owned `INTERACT` path against a visible structured `shop_preview`
- bind that catalog snapshot as the session's active merchant transaction gate
- interpret the later client `SHOP BUY` request against that active context by authored `catalog_slot`
- assert authoritative **state-level** outcomes first: gold debit, inventory grant, insufficient-gold rejection, and no-free-slot rejection

The local talking-chat command seam may still exist as a **temporary local-only debug harness**:
- `/shop_buy <catalog_slot>` may exercise the same state contract for QA and recovery
- it must remain bootstrap-scoped rather than becoming the primary client-facing merchant path

This does **not** replace the long-term ownership target:
- the compatibility-facing ingress is the client `SHOP` family
- the temporary slash harness must stay local/bootstrap-scoped
- later merchant-window slices may refine success/failure choreography without changing the state contract frozen above

## Success definition

After this slice, the repository should be able to say:
- the first real merchant transaction family is no longer undefined in project-owned docs
- the project now knows the buy-only gate sits on top of the existing structured `shop_preview` merchant surface
- the known `SHOP` family names and headers are recorded without overstating full UI ownership
- the minimum stable `BUY` addressing fact is frozen: the second trailing byte selects the authored catalog slot
- active merchant sessions can now route real client `SHOP BUY`, `SHOP SELL`, and `SHOP SELL2` requests through the same authoritative gold/inventory mutation contract
- the temporary `/shop_buy <catalog_slot>` harness remains available only as a local debug seam
- focused tests can target gold debit, inventory grant, sell-back credit, partial-stack sell `ITEM_UPDATE` refresh metadata, insufficient-gold rejection, and no-free-slot rejection without pretending full merchant-window choreography is complete
- the composed PvE vertical authoring fixture now packet-unequips turn-in `11200` and packet-sells that last stack for authored `shop_sell_price = 100` after `QuestGuide` re-unlock (`TestPveVerticalAuthoringBundleClosesGuideUnlockKillCreditAndTurnIn`); `SHOP SELL` while the sword is still worn stays fail-closed `INVALID_POS`. The dedicated NPC-service merchant proof now packet-buys catalog slot `1` (`Wooden Sword` `11200` @ `500g`) after `QuestGuide` unlock, then packet-equips/unequips that bought last stack through the ordinary template-backed appearance/`equip_effect` burst (`TestNpcServiceBundleMerchantSwordBuyEquipsAppearanceAndEquipEffect`, `docs/plans/2026-09-08-npc-service-authored-sword-appearance-equip.md`). `MerchantSellCredit` for that same template returns `100` and fails closed when `shop_sell_price` / `shop_buy_price` are both omitted (`TestMerchantSellCreditPrefersAuthoredWoodenSwordShopSellPrice`)
