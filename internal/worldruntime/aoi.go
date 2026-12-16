package worldruntime

import "github.com/MikelCalvo/go-metin2-server/internal/loginticket"

type SectorKey struct {
	MapIndex uint32
	SX       int32
	SY       int32
}

type RadiusVisibilityPolicy struct {
	Radius     int32
	SectorSize int32
}

// SectorVisibilityPolicy admits only viewers in the subject's local map/sector
// bucket. It shares the existing visible-world fanout, not a remote dispatcher.
type SectorVisibilityPolicy struct {
	SectorSize int32
}

func (p SectorVisibilityPolicy) CanSee(topology BootstrapTopology, subject loginticket.Character, peer loginticket.Character) bool {
	if p.SectorSize <= 0 || topology.EffectiveChannelID(subject) != topology.EffectiveChannelID(peer) {
		return false
	}
	subjectKey := SectorKeyForPosition(NewPosition(topology.EffectiveMapIndex(subject), subject.X, subject.Y), p.SectorSize)
	peerKey := SectorKeyForPosition(NewPosition(topology.EffectiveMapIndex(peer), peer.X, peer.Y), p.SectorSize)
	return subjectKey == peerKey
}

func SectorKeyForPosition(position Position, sectorSize int32) SectorKey {
	if !position.Valid() {
		return SectorKey{}
	}
	if sectorSize <= 0 {
		sectorSize = 1
	}
	return SectorKey{
		MapIndex: position.MapIndex,
		SX:       floorDiv(position.X, sectorSize),
		SY:       floorDiv(position.Y, sectorSize),
	}
}

func floorDiv(value int32, divisor int32) int32 {
	quotient := value / divisor
	remainder := value % divisor
	if remainder != 0 && value < 0 {
		quotient--
	}
	return quotient
}

func (p RadiusVisibilityPolicy) CanSee(topology BootstrapTopology, subject loginticket.Character, peer loginticket.Character) bool {
	if topology.EffectiveChannelID(subject) != topology.EffectiveChannelID(peer) {
		return false
	}

	subjectPosition := NewPosition(topology.EffectiveMapIndex(subject), subject.X, subject.Y)
	peerPosition := NewPosition(topology.EffectiveMapIndex(peer), peer.X, peer.Y)
	if !subjectPosition.SameMap(peerPosition) {
		return false
	}
	if p.Radius <= 0 {
		return false
	}

	dx := int64(subjectPosition.X) - int64(peerPosition.X)
	dy := int64(subjectPosition.Y) - int64(peerPosition.Y)
	radius := int64(p.Radius)
	// Reject oversized axes before squaring: int32 endpoints can differ by
	// more than MaxInt32, and squaring that difference can overflow int64.
	if dx < -radius || dx > radius || dy < -radius || dy > radius {
		return false
	}
	radiusSquared := radius * radius
	return dx*dx+dy*dy <= radiusSquared
}
