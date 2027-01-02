<div align="center">

# go-metin2-server

**Rebuilding the Metin2 server experience in Go — one playable milestone at a time.**

[![CI](https://github.com/MikelCalvo/go-metin2-server/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/MikelCalvo/go-metin2-server/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![Stage](https://img.shields.io/badge/stage-pre--alpha-orange)](#the-road-to-a-playable-server)
[![Approach](https://img.shields.io/badge/approach-clean--room-6366f1)](docs/clean-room-policy.md)

[Roadmap](docs/roadmap.md) · [PvE smoke run](docs/qa/smoke.md) · [What's working](#whats-working-today) · [How we build](docs/agent-workflow.md) · [Get involved](#follow-or-contribute)

</div>

---

## A familiar world, a new foundation

An independent, clean-room Metin2 server emulator written in Go, targeting **TMP4-era client compatibility**. The goal is to rebuild the server step by step, with readable code, documented behavior, and tests behind each new piece of gameplay.

**The next destination:** a small, coherent PvE experience — enter the world, fight mobs, collect rewards, use your gear, visit NPCs, and come back without losing progress.

> **Pre-alpha, not a ready-to-host game server.** Parts of that loop already exist in code and automated tests, but full client compatibility, broad content, and production readiness are still ahead. This repository does not distribute a game client or proprietary game assets.

## The road to a playable server

```text
  ✅ Connect       🟡 Build the loop      ◇ Grow the world      ◇ Go live
  ────────────────●───────────────────────────────────────────────────→
  Login & entry    WE ARE HERE            Richer gameplay       Production
```

| Milestone | Status | What it means |
| :--- | :--- | :--- |
| **01 · Open the gates** | ✅ Foundation in place | Secure connection, login, character selection, and world entry. |
| **02 · Share the world** | 🟡 Integrated, still growing | Supported visibility, movement, chat, and map flows have automated coverage; client validation remains pending. |
| **03 · Complete the PvE loop** | 🟡 Current focus | The authored journey has automated coverage in-process and over loopback TCP with the secure handshake; a potion-use variant and failure cases are in-process. Broader cases and real-client validation are still ahead. |
| **04 · Expand the adventure** | ◇ Ahead | Richer quests, skills, social systems, and broader gameplay compatibility. |
| **05 · Make it ready to host** | ◇ Ahead | Production data storage, operations, releases, and wider compatibility testing. |

*Milestones overlap: persistence and tooling are being developed alongside gameplay. These are direction markers, not release dates or completion percentages.*

## What's working today

These are **limited pre-alpha implementations**, not claims of complete legacy parity.

| | In the current `main` branch |
| :--- | :--- |
| 🌍 **Shared world** | Player visibility, movement, chat, map transfers, and reconnect handling; optional radius visibility spans sector edges, and shout is scoped to the same effective map, local channel, and non-zero empire. |
| ⚔️ **First PvE encounters** | Authored practice mobs, basic aggro/chase/return behavior, attacks, death, respawn, and rewards. |
| 🎒 **Items & economy** | Inventory, equipment, potions, loot pickup, NPC buying/selling, and early trade, storage, refining, and player-shop paths. |
| 🏘️ **NPCs & content** | Importable content bundles, dialogue, travel, shops, warehouse services, crafting, and early quest-state behavior. Optional finite merchant stock and restocking are process-local. |
| 💾 **Recovery & tooling** | File-backed progress, tested restart scenarios, backup/restore tools, and SQL migration/import tooling. |
| 🧭 **First connected journey** | One authored path — login ticket, world entry, mob kill with EXP/gold and loot pickup, NPC quest turn-in, equipment, merchant buy/sell, then reconnect and reload from the same files — is covered by an [in-process automated test](docs/qa/automated-pve-journey.md) that drives decoded frames through the production handlers and file stores. A [loopback TCP characterization](internal/minimal/pve_journey_tcp_test.go) repeats the path through the auth and game listeners, including the secure handshake, with a project-written test client. Neither is a real client. |

**Still ahead:** a full quest scripting system, skills and broader combat rules, complete party/guild systems, production database-backed gameplay, and large-scale server operation.

Automated tests cover supported components, the authored journey (in-process and over loopback TCP), and one variant. A separate in-process test also checks an injected quest turn-in save failure and successful retry without a duplicate reward. Other component tests exercise selected flows over plain TCP; the variant and failure cases stay in-process. The TCP journey uses controlled combat time, clean disconnects, and a new runtime in the same test process over the same files. This does not establish full client compatibility, crash or power-loss durability, a real daemon restart, or broader PvE parity. Real-client QA remains pending and is deferred during development.

### What we're working toward next

- **Widen the connected loop:** supported variants and failure/restart cases beyond the single authored path, each with tests.
- **Keep progress safe:** item integrity, rewards, death/restart, and reconnect recovery.
- **Separate implementation from acceptance:** retain automated evidence now and prepare real-client validation for a later phase.

Start with the short [roadmap](docs/roadmap.md), the [automated PvE journey](docs/qa/automated-pve-journey.md), and the [real-client PvE smoke run](docs/qa/smoke.md) template.

## Built in the open, with AI agents

We use **Hermes Agent** to coordinate five development lanes: world, combat, items, content, and persistence. Each works in its own Git worktree; a separate integrator checks and brings completed changes into `main`.

**Agents write code and tests. Maintainers set direction and validate the player experience.** Automated integration is not a claim that every commit has had human review, and passing tests is not the same as a finished game.

→ **[Read how our agent workflow works](docs/agent-workflow.md)** — roles, checks, automation, and human oversight.

## Follow or contribute

- ⭐ **Star the repository** to bookmark the project; use **Watch** for GitHub notifications.
- 🧭 **Follow progress:** [milestones above](#the-road-to-a-playable-server), [development history](https://github.com/MikelCalvo/go-metin2-server/commits/main/), and [CI runs](https://github.com/MikelCalvo/go-metin2-server/actions).
- 🐛 **Share useful findings:** reproducible client behavior, focused bug reports, and clear expected vs. actual results help more than broad parity requests. [Open an issue](https://github.com/MikelCalvo/go-metin2-server/issues).
- 🛠️ **Contribute a small improvement:** start with the [development guide](docs/development.md), [workflow](docs/workflow.md), and [clean-room policy](docs/clean-room-policy.md). Keep changes focused and include tests where applicable.

<details>
<summary><strong>Developer corner · setup, tests, and technical references</strong></summary>

Requires **Go 1.26**. Start with the [development guide](docs/development.md) for configuration and local daemon setup; this is not a turnkey server installation.

```bash
git clone https://github.com/MikelCalvo/go-metin2-server.git
cd go-metin2-server
make test
go vet ./...
```

- [Development & configuration](docs/development.md)
- [Testing strategy](docs/testing-strategy.md) · [Manual client QA](docs/qa/manual-client-checklist.md)
- Detailed technical plans: [playable PvE roadmap](docs/plans/2026-08-08-playable-vertical-roadmap.md) · [master legacy-parity roadmap](docs/plans/2026-05-24-master-legacy-parity-roadmap.md)
- [Protocol reference](spec/protocol/README.md)
- [Debugging & profiling](docs/debugging-and-profiling.md)
- [Lab deployment](docs/workflow/lab-deployment-topology.md) · [Release/versioning notes](docs/workflow/release-versioning.md)

Operator/debug endpoints must remain loopback-only; do not expose them publicly.

</details>

---

**Clean-room commitment:** project-owned code, specs, fixtures, and tests only. Legacy behavior may inform independent implementations; legacy server/client source must not be copied into this repository. See the [full policy](docs/clean-room-policy.md).
