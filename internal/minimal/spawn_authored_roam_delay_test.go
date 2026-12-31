package minimal

import (
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
	"testing"
	"time"
)

func TestAuthoredRoamBundleImportSchedulesAndMoves(t *testing.T) {
	const profile = "practice_authored_roam_test"
	defer worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticstore.NewMemoryStore(), interactionstore.NewMemoryStore())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700004800, 0)
	runtime.now = func() time.Time { return now }
	bundle := contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{Ref: "practice.authored_roam_test", Name: "RoamMob", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 101, CombatProfile: profile}}, CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{Profile: profile, MaxHP: 24, AttackValue: 8, DefenseValue: 2, RespawnDelayMs: 1500, RoamDelayMs: 2000, MaxStep: 50}}}
	imported, err := runtime.ImportContentBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported.CombatProfiles) != 1 || imported.CombatProfiles[0].RoamDelayMs != 2000 {
		t.Fatalf("import lost roam: %+v", imported.CombatProfiles)
	}
	actor, ok := runtime.SpawnGroupByRef("practice.authored_roam_test")
	if !ok {
		t.Fatal("spawn missing")
	}
	now = now.Add(2 * time.Second)
	runtime.flushDueSpawnGroupRoamSteps()
	actor, ok = runtime.SpawnGroup(actor.EntityID)
	if !ok || actor.X != 1750 {
		t.Fatalf("roam actor=%+v", actor)
	}
	exported, err := runtime.ExportContentBundle()
	if err != nil || len(exported.CombatProfiles) != 1 || exported.CombatProfiles[0].RoamDelayMs != 2000 {
		t.Fatalf("export=%+v err=%v", exported.CombatProfiles, err)
	}
}
