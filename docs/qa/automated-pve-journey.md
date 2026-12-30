# Automated PvE journey

From the repository root, with the module's supported Go toolchain:

```sh
go test -p 2 -run '^TestPVEJourney$' ./internal/minimal -count=1 -timeout=360s -v
```

The factory worker executed this Go command through `factory_test_runner.py` (phase `test`), which sets `GOMAXPROCS=2`, disables module-network access and uses a private temporary directory. This is a characterization of existing behavior, not a claimed RED/GREEN fix.

`TestPVEJourney` is one integration test of existing behavior. It imports the checked-in [PvE authoring bundle](../examples/bootstrap-pve-vertical-authoring-bundle.json) into stores under `t.TempDir()` and seeds one disposable character near the practice mob. There are no external services or live data.

1. Complete the auth handshake and obtain a real file-backed login ticket using the built-in test account. Use that ticket to log in to the game, select the seeded character, and enter the map.
2. Speak to the guide, kill `QAPveVerticalMob` in four attacks, and verify death, exactly **+75 EXP** and **+60 gold**, quest credit, and one owned potion drop. Retrying the attack before respawn must not pay again. Pick up the actual emitted ground VID and verify the same item moves into inventory and leaves the ground store.
3. Turn the potion in to QuestHunter, equip the awarded sword, and buy then sell a potion at the merchant. End with **127 gold**, **155 EXP**, the same sword equipped, no carried items, and consumed kill credit.
4. Close and reconnect to the same runtime, then close and enter a newly constructed runtime using the same files and original ticket. Verify the same character, totals, equipped item identity and appearance, quest flags, and absence of the picked-up drop. Retry the old pickup and turn-in at each reentry and verify no extra reward or item.

`TestPVEJourneyRespawnRewards` characterizes two lives of the same bundle mob: each kill pays once and drops one potion, dead-mob attacks pay nothing, respawn itself pays nothing, and both collected items and totals are checked against file stores after an in-process reconstruction. Run `go test -p 2 -v ./internal/minimal -run '^TestPVEJourneyRespawnRewards$' -count=1 -timeout=450s`. This does not infer a quest-credit rule.

A separate characterization variant uses the single dropped potion through `ITEM_USE` and checks its point change and removal from live and file-backed state. With kill credit still present but no potion, the hunter refuses without changing balances or granting a reward. Buying the bundle's merchant potion permits one turn-in; its consumption, resulting points, currency and quest state remain consistent after reconnect and in-process reconstruction, and another turn-in cannot grant another reward. The original journey remains unchanged.

The test uses production auth/game session handlers, frame codecs, and file stores with controlled combat time. It sends decoded frames to the session handlers; it does not open a TCP socket or exercise encrypted transport. Runtime reconstruction is in-process after a clean session close, not a daemon crash, power-loss, or `fsync` durability test (the package's existing `TestMain` disables sync for several stores). This covers one authored path, not combat or content parity. The project remains pre-alpha; real-client validation is pending and separate: see the [client smoke run](smoke.md).
