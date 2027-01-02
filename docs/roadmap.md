# Roadmap

## Direction

Build a clean-room Go implementation that reaches useful legacy-client parity through observable, tested player journeys—not copied legacy code or feature-count claims.

## Immediate target: a complete small PvE loop

A real client can reliably log in, select a character, enter a shared map, encounter and defeat supported mobs, receive and use loot, interact with an NPC, and retain the resulting progress across reconnect or restart. Automated coverage and a recorded real-client run must support that claim.

Supported shared-world, combat, reward, inventory, NPC, and file-backed recovery components exist with focused automated coverage. One automated characterization, `TestPVEJourney`, now follows a single authored character through login ticket, world entry, a mob kill with EXP/gold and loot pickup, quest turn-in, equipment, merchant buy/sell, reconnect, and reload from the same files in a newly constructed runtime ([details](qa/automated-pve-journey.md)). `TestPVEJourneyTCP` ([source](../internal/minimal/pve_journey_tcp_test.go)) then repeats that authored path through loopback auth and game listeners, with the secure handshake and encrypted frames, ending in a same-runtime reconnect and a newly constructed runtime over the same files. Together they guard that one path; it is not combat or content parity, and it is not a real-client result.

A second automated variant uses the dropped potion, verifies the quest refuses a turn-in without it, then buys a replacement and checks a single reward through reconnect and in-process reconstruction ([details](qa/automated-pve-journey.md)). A separate in-process [failure test](../internal/minimal/pve_quest_turnin_save_retry_test.go) checks that an injected account-save failure leaves turn-in state unchanged, then a retry grants one reward and a repeat grants no more. Another in-process characterization checks rewards and loot across two lives of an authored mob, including reconstruction from the same files ([details](qa/automated-pve-journey.md)). Broader variants and failure/restart cases remain ahead. Channel ownership and optional merchant stock are process-local; they do not imply cross-process routing or durable stock.

## What each kind of evidence means

- **Automated and integrated:** component tests plus the journey and variant above. `TestPVEJourney` and the variants send decoded frames to production handlers and file stores with controlled combat time.
- **Transport boundary:** `TestPVEJourneyTCP` runs the authored journey over loopback TCP with the secure handshake, using a project-written test client. Other component tests exercise selected flows over plain TCP, including practice-mob rewards. The variant and failure cases remain in-process; none of this establishes real-client compatibility.
- **Still outside the journey evidence:** daemon crash or power-loss durability, a real daemon restart, and production database-backed gameplay.
- **Real client:** pending and deferred during development. The [smoke run](qa/smoke.md) is the template for a later recorded run. The project remains pre-alpha.

## Deliberately deferred parity

The following are not implied by the current milestone and need separately scoped, evidence-backed work:

- full quest scripting, client quest UI, and event systems;
- skills, classes, combat formulas, and PvP balance beyond the supported loop;
- complete party, guild, social, trade, and player-shop behaviour;
- complete maps, NPC/content catalogues, dungeons, and game events;
- production persistence, security, operations, scaling, and release tooling;
- broad client-version, platform, localization, and load compatibility.

For implementation history and detailed sequencing, see the [playable PvE roadmap](plans/2026-08-08-playable-vertical-roadmap.md) and [master parity roadmap](plans/2026-05-24-master-legacy-parity-roadmap.md).

Progress is demonstrated by focused tickets, tests, and real-client QA—not an automatic stream of micro-slices.
