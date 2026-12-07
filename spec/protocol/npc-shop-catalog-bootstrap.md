# NPC Shop Catalog Bootstrap

This document freezes the first structured merchant-catalog contract that sits behind `shop_preview` in `go-metin2-server`.

It sits on top of:
- `npc-shop-preview-bootstrap.md`
- `inventory-equipment-bootstrap.md`
- `static-actor-interaction-authoring.md`

The goal is intentionally narrow:
- stop treating merchant previews as arbitrary authored text
- give `shop_preview` a deterministic catalog payload that refers to owned item templates by stable ID
- keep the current merchant identity, preview render, and bootstrap open/buy flow anchored to one deterministic catalog source of truth
- keep the owned surface small enough that later merchant-window acknowledgement or sell-flow slices do not need to reopen the authored catalog contract

## Scope

This contract currently applies only to:
- a bootstrap static actor that is already visible to a connected `GAME` session
- the existing `INTERACT (0x0501)` request targeting that actor by visible `VID`
- one authored `shop_preview` definition identified by stable `kind + ref`
- a structured merchant catalog whose entries refer to owned item templates through stable `vnum`
- a deterministic self-only preview render with no inventory, gold, or persistence mutation

This contract is now implemented across the structured interaction-definition store, loopback authoring/bundle surfaces, interaction-visibility previews, merchant-window open responses, and the first buy-only merchant transaction gate.

## Structured authored definition shape

The first structured `shop_preview` shape is:

```json
{
  "kind": "shop_preview",
  "ref": "npc:village_merchant",
  "title": "Village Merchant",
  "catalog": [
    {
      "slot": 0,
      "item_vnum": 27001,
      "price": 50,
      "count": 1
    },
    {
      "slot": 1,
      "item_vnum": 11200,
      "price": 500,
      "count": 1
    }
  ]
}
```

Top-level fields:
- `kind` — must equal `shop_preview`
- `ref` — stable non-blank authored identity
- `title` — non-blank merchant preview title
- `catalog` — non-empty list of merchant entries

Catalog entry fields:
- `slot` — stable zero-based catalog position used for deterministic preview ordering and later buy-addressing
- `item_vnum` — stable reference into the deterministic file-backed `internal/itemstore` template catalog
- `price` — non-zero gold price for the entry; it must fit the current `GC::SHOP START` catalog-entry price carrier (`uint32`)
- `count` — non-zero quantity previewed/sold by one future buy action; it must fit the current `GC::SHOP START` catalog-entry count carrier (`uint8`)
- `stock` — optional positive `uint32` number of entry purchases, independent of `count`. Omission means unlimited; zero, null, negative and overflow are invalid. At most one entry may opt in, only in a flat catalog. SQL tip-0013 cannot represent this field and must reject it.
- `restock_delay_seconds` — optional positive `uint32` seconds, permitted only alongside `stock`; null, zero, negative and overflow are invalid. Omission disables restocking. SQL tip-0013 cannot represent it.

## Validation rules

The structured merchant contract must validate all of the following:
- `kind` must equal `shop_preview`
- `ref` must be non-blank after trimming
- `title` must be non-blank after trimming
- `catalog` must contain at least one entry
- legacy location fields `map_index`, `x`, and `y` remain zero for this kind
- freeform `text` is no longer the contract-bearing merchant payload once the structured shape is wired
- foreign turn-in fields such as scalar `reward_item_vnum` / `reward_item_count` shorthand fail closed at store / content-bundle validation; the checked-in negative fixture `docs/examples/bootstrap-invalid-shop-preview-foreign-reward-item-vnum-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for a merchant catalog that illegally authors that shorthand beside an otherwise valid `title` + `catalog` + matching `item_templates`
- each `slot` must be unique inside the catalog
- slots must form a dense zero-based sequence after sorting (`0..n-1`) so later transaction addressing stays deterministic
- each `item_vnum` must be non-zero and must resolve to a valid template in the loaded `internal/itemstore` catalog
- portable content bundles that include `shop_preview` definitions must also include the referenced `item_templates`; canonicalization rejects merchant bundles that omit the item-template section instead of deferring that failure to runtime import
- the checked-in negative fixture `docs/examples/bootstrap-invalid-merchant-catalog-without-item-templates-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for a structured merchant catalog that omits top-level `item_templates` entirely
- the checked-in negative fixture `docs/examples/bootstrap-invalid-merchant-catalog-count-above-stack-limit-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for a structured merchant catalog whose entry `count` exceeds the matching bundled template `max_count`
- the checked-in negative fixture `docs/examples/bootstrap-invalid-merchant-catalog-count-above-non-stackable-limit-bundle.json` is the preferred `/local/content-bundle/validate` dry-run for a structured merchant catalog whose entry `count` exceeds `1` for a non-stackable bundled template
- each `price` must be greater than zero and no larger than `4294967295` (`uint32` max), matching the owned `GC::SHOP START` item-entry price field
- each `count` must be greater than zero and no larger than `255` (`uint8` max), matching the owned `GC::SHOP START` item-entry count field
- if the referenced template is non-stackable, `count` must equal `1`
- if the referenced template is stackable, `count` must not exceed that template's `max_count`

## Deterministic preview rendering

The structured merchant catalog still owns a deterministic **preview render** in this slice.
That render now lives beside the already-landed merchant-window open / buy flow rather than replacing it.

When a visible static actor resolves to a valid structured `shop_preview` catalog, the deterministic preview string is built like this:
- sort entries by `slot` ascending
- render each entry as:
  - `[<slot>] <template.name> x<count> @ <price>g`
- join rendered entries with `; `
- prefix the joined entry list with `<title>: `

Example rendered preview:

```text
Village Merchant: [0] Small Red Potion x1 @ 50g; [1] Wooden Sword x1 @ 500g
```

This exact compact render is the frozen preview string for:
- the compact preview string shown by `GET /local/interaction-visibility`
- lower-level runtime resolution / QA-debug surfaces that still need a deterministic merchant summary without opening the live merchant window

## Runtime behavior contract

With the structured merchant catalog wired, runtime behavior now stays narrow in two coordinated surfaces:
- the runtime keeps the existing visibility and distance checks
- the runtime keeps the existing per-session per-target `1s` cooldown
- live session handling of `INTERACT` now opens the current bootstrap merchant window through `GC::SHOP START`, built from that structured catalog
- non-empty `GC::SHOP START` entries keep their catalog-authored `vnum`, `price`, `count`, and `display_pos` after the catalog has passed the owned `uint32` price / `uint8` count carrier guards, and now copy the resolved item template's authored display `sockets` and `attributes` into the shop entry
- the same deterministic preview render remains available for QA/debug and lower-level resolution surfaces without opening the live merchant window
- later `SHOP BUY` / `SHOP END` handling continues to reuse the same active merchant context and the same authored catalog identity
- no peer-visible frames are emitted
- optional finite stock follows the process-local transaction contract; no persistent stock state is created

## Current implemented scope

The structured merchant catalog now already drives:
- loopback interaction CRUD payloads
- content-bundle export/import
- bundled `item_templates` validation and runtime persistence for portable merchant bundles
- bundled `item_templates` presence checks, so merchant catalogs cannot be imported as portable content without their referenced item-template definitions
- bundled and file-backed merchant catalog carrier guards, so oversized `price` / `count` values fail closed before the runtime can persist a catalog that cannot be represented in the current `GC::SHOP START` item-entry layout
- bundled `item_templates` count checks, so a merchant entry cannot exceed a stackable template's `max_count` and non-stackable templates can only be sold one at a time
- content-bundle summaries that expose deterministic `shop_catalogs` entries with the resolved template name, stackability, maximum count, optional template buy-price metadata, optional template sell-price metadata, optional template transfer/acquisition/sell guard flags (`anti_get`, `anti_drop`, `anti_give`, `anti_sell`, `anti_stack`), optional selected-character guard metadata (`anti_male`, `anti_female`, `anti_warrior`, `anti_assassin`, `anti_sura`, `anti_shaman`, `anti_empire_a`, `anti_empire_b`, `anti_empire_c`, `min_level`), optional template-authored buy/sell rejection messages, and optional authored pickup range next to each authored merchant slot / vnum / count / price
- content-bundle import previews that expose exact `deltas.shop_catalogs` rows for added, removed, or changed structured merchant catalogs, keyed by interaction `kind` + `ref` and carrying the same resolved per-entry template metadata as the summary rows
- content-bundle summaries that expose deterministic `shop_routes` entries for every interactable static actor that resolves to a `shop_preview` definition, carrying the actor name, source `map_index`/`x`/`y`, interaction `ref`, merchant `title`, and catalog `entry_count`
- content-bundle map import previews now embed map-local `shop_routes` deltas under `deltas.maps[]`, so a focused `POST /local/content-bundle/import-preview/maps/{map_index}` response shows merchant placement/detail changes for that map without separately filtering top-level service-route deltas
- the exact loopback `GET /local/content-bundle/item-templates/{vnum}` reader for a single summarized item-template row, so local QA can inspect one merchant/reward template and its guard/rejection metadata without fetching the full bundle summary or opening an in-game merchant window
- the exact loopback `GET /local/content-bundle/shop-catalogs/{kind}/{ref}` reader for a single `shop_preview` catalog row, so local QA can inspect one resolved merchant catalog without fetching the full bundle summary or opening an in-game merchant window
- the exact loopback `GET /local/content-bundle/shop-routes/{actor_name}` reader for all merchant route rows that share one authored actor name, so local QA can inspect duplicated actor-to-catalog placement without fetching the full bundle summary or opening an in-game merchant window
- content-bundle `maps[]` summaries that expose `shop_preview_actor_count` and `shop_catalog_entry_count` for each authored map, where catalog entries are counted per placed merchant actor so duplicated actors remain visible as duplicated local service capacity
- interaction-visibility previews
- the merchant-window `GC::SHOP START` open response, including template-authored display socket/attribute metadata for rendered catalog entries
- the first buy-only `SHOP BUY` transaction gate

The next merchant slices are now about richer compatibility-facing `GC::SHOP` acknowledgement choreography and broader merchant semantics, not about replacing text-backed payloads anymore.

## Explicit non-goals

This slice does **not** yet freeze:
- buy or sell request packets
- sell-back
- inventory free-slot checks
- gold balance checks or debit flows
- live merchant stock refresh
- page switching or multi-tab shop windows
- drag/drop shopping semantics
- quest-scripted merchant branching
- storage, safebox, or mall integration

## Success definition

After this slice, the repository should be able to say:
- `shop_preview` no longer has to stay conceptually tied to arbitrary merchant text
- the first structured merchant catalog shape is frozen in project-owned docs and already wired through the current runtime surfaces
- merchant entries now refer to owned item templates by stable `vnum`
- the preview string format remains deterministic for QA/debug even though live session handling now opens the merchant window instead of sending only chat preview text
- finite stock is process-local and does not imply live merchant-window refresh or final choreography
