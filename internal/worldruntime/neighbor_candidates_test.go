package worldruntime

import (
	"math"
	"math/rand"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

type playerCandidateLookup interface {
	PlayerNeighborCandidates(Position, int32, int32) ([]uint64, bool)
}

func candidateLookup(t *testing.T, index *MapIndex) playerCandidateLookup {
	t.Helper()
	lookup, ok := any(index).(playerCandidateLookup)
	if !ok {
		t.Fatal("MapIndex must expose player neighbor candidates")
	}
	return lookup
}

func TestPlayerNeighborCandidates(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	lookup := candidateLookup(t, index)
	positions := []Position{{0, -201, -201}, {1, -200, -200}, {1, 0, 0}, {1, 200, 200}, {1, 399, 0}, {42, 0, 0}}
	for i, p := range positions {
		c := entityRegistryCharacter("Player", uint32(100+i), p.MapIndex, p.X, p.Y)
		if !index.Register(newPlayerEntity(uint64(i+1), c)) {
			t.Fatalf("register %d", i)
		}
	}
	actor := StaticEntity{Entity: Entity{ID: 9999, Kind: EntityKindStaticActor, Name: "Guard"}, Position: NewPosition(1, 0, 0), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("register actor")
	}
	index.addSectorPresenceLocked(3, NewPosition(1, 200, 200), sectorPlayer) // duplicate membership
	index.addSectorPresenceLocked(101, NewPosition(1, 0, 0), sectorGround)
	got, ok := lookup.PlayerNeighborCandidates(NewPosition(0, 0, 0), 200, 17)
	if !ok || !reflect.DeepEqual(got, []uint64{2, 3, 4, 5}) {
		t.Fatalf("square sectors and unique players: %v %v", got, ok)
	}
	got[0] = 999
	again, _ := lookup.PlayerNeighborCandidates(NewPosition(1, 0, 0), 200, 200)
	if !reflect.DeepEqual(again, []uint64{2, 3, 4, 5}) {
		t.Fatalf("result leaked: %v", again)
	}
	if _, ok := index.Remove(3); !ok {
		t.Fatal("remove")
	}
	got, _ = lookup.PlayerNeighborCandidates(NewPosition(1, 0, 0), 200, 200)
	if !reflect.DeepEqual(got, []uint64{2, 4, 5}) {
		t.Fatalf("removal: %v", got)
	}
	got, ok = lookup.PlayerNeighborCandidates(NewPosition(42, 0, 0), 1, 1)
	if !ok || !reflect.DeepEqual(got, []uint64{6}) {
		t.Fatalf("map separation: %v %v", got, ok)
	}
	got, ok = lookup.PlayerNeighborCandidates(NewPosition(99, 0, 0), 1, 1)
	if !ok || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, ok)
	}
	for _, args := range [][2]int32{{0, 1}, {-1, 1}, {1, 0}, {1, -1}} {
		if got, ok := lookup.PlayerNeighborCandidates(NewPosition(1, 0, 0), args[0], args[1]); ok || got != nil {
			t.Fatalf("invalid %v: %v %v", args, got, ok)
		}
	}
	var nilIndex *MapIndex
	if got, ok := candidateLookup(t, nilIndex).PlayerNeighborCandidates(NewPosition(1, 0, 0), 1, 1); ok || got != nil {
		t.Fatalf("nil: %v %v", got, ok)
	}
}

func TestPlayerNeighborCandidatesConservative(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	lookup := candidateLookup(t, index)
	rng := rand.New(rand.NewSource(42))
	chars := make([]loginticket.Character, 0, 200)
	for i := 0; i < 200; i++ {
		x, y := int32(rng.Intn(2401)-1200), int32(rng.Intn(2401)-1200)
		c := entityRegistryCharacter("Player", uint32(1000+i), 1, x, y)
		if !index.Register(newPlayerEntity(uint64(i+1), c)) {
			t.Fatal("register")
		}
		chars = append(chars, c)
	}
	// Exact circle edges and signed-32 coordinate endpoints.
	for _, p := range []Position{{1, 200, 0}, {1, -200, 0}, {1, math.MaxInt32, math.MaxInt32}, {1, math.MinInt32, math.MinInt32}, {1, 0, 0}} {
		c := entityRegistryCharacter("Player", uint32(1000+len(chars)), p.MapIndex, p.X, p.Y)
		if !index.Register(newPlayerEntity(uint64(len(chars)+1), c)) {
			t.Fatal("register edge")
		}
		chars = append(chars, c)
	}
	cases := []struct {
		p    Position
		r, s int32
	}{{NewPosition(1, 0, 0), 200, 1}, {NewPosition(1, -200, -200), 401, 300}, {NewPosition(1, math.MaxInt32, math.MaxInt32), math.MaxInt32, 1}, {NewPosition(1, math.MinInt32, math.MinInt32), math.MaxInt32, math.MaxInt32}, {NewPosition(1, 0, 0), math.MaxInt32, 1}}
	topology := NewBootstrapTopology(0)
	for _, tc := range cases {
		ids, ok := lookup.PlayerNeighborCandidates(tc.p, tc.r, tc.s)
		if !ok {
			t.Fatal("valid lookup")
		}
		seen := make(map[uint64]bool)
		for _, id := range ids {
			if seen[id] {
				t.Fatalf("duplicate %d", id)
			}
			seen[id] = true
		}
		subject := loginticket.Character{MapIndex: tc.p.MapIndex, X: tc.p.X, Y: tc.p.Y}
		policy := RadiusVisibilityPolicy{Radius: tc.r, SectorSize: tc.s}
		for i, c := range chars {
			if policy.CanSee(topology, subject, c) && !seen[uint64(i+1)] {
				t.Fatalf("miss %v for %+v", c, tc)
			}
		}
	}
}
