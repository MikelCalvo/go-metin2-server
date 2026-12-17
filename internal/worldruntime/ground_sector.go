package worldruntime

import (
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"sort"
)

// SetGroundSector records an authoritative live ground handle. The caller
// serializes this with changes to its live handle registry.
func (r *EntityRegistry) SetGroundSector(vid uint32, position Position) {
	if r == nil || r.maps == nil || vid == 0 {
		return
	}
	m := r.maps
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeSectorPresenceLocked(uint64(vid), sectorGround)
	m.addSectorPresenceLocked(uint64(vid), position, sectorGround)
}

// RemoveGroundSector removes only the ground kind, even if IDs collide.
func (r *EntityRegistry) RemoveGroundSector(vid uint32) {
	if r == nil || r.maps == nil || vid == 0 {
		return
	}
	m := r.maps
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeSectorPresenceLocked(uint64(vid), sectorGround)
}

// SectorGroundVIDs returns a sorted copy of ground handles in a sector.
func (r *EntityRegistry) SectorGroundVIDs(key SectorKey) []uint32 {
	if r == nil || r.maps == nil {
		return nil
	}
	m := r.maps
	m.mu.Lock()
	defer m.mu.Unlock()
	key.MapIndex = m.topology.EffectiveMapIndex(loginticket.Character{MapIndex: key.MapIndex})
	var ids []uint32
	for id, kinds := range m.sectorByKey[key] {
		if kinds&sectorGround != 0 {
			ids = append(ids, uint32(id))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
