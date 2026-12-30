package worldruntime

import (
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"testing"
)

func TestShoutEffectiveMapScope(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(100, 50)
	origin := loginticket.Character{MapIndex: 0, Empire: 1}
	for _, tc := range []struct {
		name string
		peer loginticket.Character
		want bool
	}{
		{"alias far", loginticket.Character{MapIndex: 1, Empire: 1, X: 50000}, true},
		{"same", loginticket.Character{MapIndex: 0, Empire: 1}, true},
		{"other map", loginticket.Character{MapIndex: 2, Empire: 1}, false},
		{"other empire", loginticket.Character{MapIndex: 1, Empire: 2}, false},
		{"zero empire", loginticket.Character{MapIndex: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := topology.SharesShoutScope(origin, tc.peer); got != tc.want {
				t.Errorf("scope = %v, want %v", got, tc.want)
			}
		})
	}
}
