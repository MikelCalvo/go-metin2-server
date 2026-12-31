package worldruntime

import (
	"testing"
	"time"
)

func TestRoamDelayAndPlannerContract(t *testing.T) {
	for _, tc := range []struct {
		ms    int64
		valid bool
	}{{-1, false}, {0, true}, {1, false}, {249, false}, {250, true}, {60000, true}, {60001, false}, {1 << 62, false}} {
		_, ok := StaticActorCombatProfileRoamDelay(tc.ms)
		if ok != tc.valid {
			t.Errorf("delay %d validity=%v, want %v", tc.ms, ok, tc.valid)
		}
	}
	const profile = "practice_roam_contract"
	if !RegisterStaticActorCombatProfile(profile, StaticActorCombatProfileDefaults{MaxHP: 24, AttackValue: 8, DefenseValue: 2, RespawnDelay: time.Second, RoamDelay: 2 * time.Second}) {
		t.Fatal("profile registration")
	}
	t.Cleanup(func() { UnregisterStaticActorCombatProfileForTest(profile) })
	if got := EffectiveStaticActorSpawnRoamDelay(profile); got != 2*time.Second {
		t.Fatalf("delay=%v", got)
	}
	home := NewPosition(42, 1700, 2800)
	actor := StaticEntity{Entity: Entity{ID: 41, Kind: EntityKindStaticActor, Name: "RoamMob"}, Position: home, SpawnHome: home, RaceNum: 20350, CombatProfile: profile, CombatKind: profile, SpawnGroupRef: "practice.roam_contract"}
	plan, ok := PlanStaticActorSpawnLeashRoamStep(actor, 400, 50)
	if !ok || plan.Next != NewPosition(42, 1750, 2800) || actor.Position != home {
		t.Fatalf("plan=%+v ok=%v", plan, ok)
	}
	if _, ok := PlanStaticActorSpawnLeashRoamStep(actor, 40, 50); ok {
		t.Fatal("step must remain within leash")
	}
	actor.Position = NewPosition(42, 1710, 2800)
	if _, ok := PlanStaticActorSpawnLeashRoamStep(actor, 400, 50); ok {
		t.Fatal("displaced actor must not roam")
	}
}
