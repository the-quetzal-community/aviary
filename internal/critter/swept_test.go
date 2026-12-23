package critter

import (
	"math"
	"testing"
)

// frontFacesOutward reports the fraction of triangles wound the way
// Godot treats as front-facing (clockwise seen from outside), judged
// against the averaged vertex normals.
func frontFacesOutward(m Mesh) float64 {
	good, total := 0, 0
	for i := 0; i+2 < len(m.Indices); i += 3 {
		a, b, c := m.Verts[m.Indices[i]], m.Verts[m.Indices[i+1]], m.Verts[m.Indices[i+2]]
		geo := cross(sub(b, a), sub(c, a))
		if dotV(geo, geo) < 1e-14 {
			continue // degenerate (e.g. closed tip)
		}
		n := add(add(m.Normals[m.Indices[i]], m.Normals[m.Indices[i+1]]), m.Normals[m.Indices[i+2]])
		total++
		if dotV(geo, n) < 0 {
			good++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(good) / float64(total)
}

func TestSweptWindingMatchesBody(t *testing.T) {
	// The body tube is the reference for the engine's winding.
	if f := frontFacesOutward(New().BuildMesh(24, 12)); f < 0.99 {
		t.Fatalf("body tube reference winding: %.2f front-facing", f)
	}
	for _, p := range Profiles {
		for _, s := range []PartShape{{}, {Curl: 2, Girth: -1}, {Curl: -3, Length: 1, Girth: -1}} {
			// A blade wider than its bend radius folds over itself on the
			// inside of a tight curl, so a few faces legitimately invert.
			if f := frontFacesOutward(BuildSweptMesh(s, p, 10, 10)); f < 0.95 {
				t.Errorf("profile %+v shape %+v: %.2f front-facing", p, s, f)
			}
		}
	}
}

func TestSweptZeroShapeIsNeutralCone(t *testing.T) {
	length, curl, girth := PartShape{}.Dims()
	if length != sweptNeutralLength || curl != 0 || girth != sweptNeutralGirth {
		t.Fatalf("zero shape = %v %v %v", length, curl, girth)
	}
	tip := PartShape{}.Tip()
	if tip.X != 0 || tip.Y != 0 || math.Abs(float64(tip.Z-sweptNeutralLength)) > 1e-6 {
		t.Fatalf("neutral tip = %+v", tip)
	}
}

func TestSweptTipRoundTrip(t *testing.T) {
	for _, s := range []PartShape{
		{}, {Length: 1}, {Curl: 1.2}, {Length: -1, Curl: -2.5}, {Length: 2, Curl: 4, Girth: 1},
	} {
		tip := s.Tip()
		got := s.WithTip(tip.Y, tip.Z)
		if math.Abs(float64(got.Length-s.Length)) > 1e-3 || math.Abs(float64(got.Curl-s.Curl)) > 1e-3 || got.Girth != s.Girth {
			t.Errorf("WithTip(Tip(%+v)) = %+v", s, got)
		}
	}
}

func TestSweptGirthRoundTrip(t *testing.T) {
	s := PartShape{Girth: 1.5}
	_, _, g := s.Dims()
	if got := (PartShape{}).WithGirth(g); math.Abs(float64(got.Girth-1.5)) > 1e-4 {
		t.Fatalf("WithGirth = %+v", got)
	}
}

func TestSweptClampsHostileShape(t *testing.T) {
	inf := float32(math.Inf(1))
	m := BuildSweptMesh(PartShape{Length: inf, Curl: -inf, Girth: 99}, ProfileHorn, 8, 8)
	for _, v := range m.Verts {
		if math.IsNaN(float64(v.X+v.Y+v.Z)) || math.IsInf(float64(v.X+v.Y+v.Z), 0) {
			t.Fatalf("non-finite vertex %+v", v)
		}
	}
}

// Every profile's handles must round-trip through its own neutral
// primitive: where a handle sits is where dragging it there leaves it.
func TestSweptProfileHandlesRoundTrip(t *testing.T) {
	for _, p := range Profiles {
		for _, s := range []PartShape{{}, {Length: 1, Curl: 1.2, Girth: 0.5}, {Length: -1, Curl: -2.5, Girth: -1}} {
			tip := s.TipFor(p)
			got := s.WithTipFor(p, tip.Y, tip.Z)
			if math.Abs(float64(got.Length-s.Length)) > 1e-3 || math.Abs(float64(got.Curl-s.Curl)) > 1e-3 {
				t.Errorf("profile %+v: WithTipFor(TipFor(%+v)) = %+v", p, s, got)
			}
			handle := p.GirthHandle(s)
			got = s.WithGirthFor(p, p.GirthAt(s, handle.Y, handle.Z))
			if math.Abs(float64(got.Girth-s.Girth)) > 1e-3 {
				t.Errorf("profile %+v: girth handle round trip %+v = %+v", p, s, got)
			}
		}
	}
}

// A hung section keeps the arc as one edge: no vertex of a straight
// wing falls on the far side of its leading edge.
func TestSweptWingHangsBehindLeadingEdge(t *testing.T) {
	for _, v := range BuildSweptMesh(PartShape{}, ProfileWing, 10, 10).Verts {
		if v.Y < -1e-5 {
			t.Fatalf("vertex %+v ahead of the leading edge", v)
		}
	}
}

// The zero profile scales leave the horn exactly as it was shipped.
func TestSweptHornUnchangedByProfileScales(t *testing.T) {
	a, _, c := (PartShape{Length: 1, Girth: 1}).DimsFor(ProfileHorn)
	x, _, z := (PartShape{Length: 1, Girth: 1}).Dims()
	if a != x || c != z {
		t.Fatalf("horn dims %v %v, want %v %v", a, c, x, z)
	}
}

// A fan is its single blade repeated: same vertex count per blade, and
// the handle blade's tip is a vertex of the mesh.
func TestSweptFanRepeatsTheBlade(t *testing.T) {
	single := ProfileCrest
	single.Fan = 0
	one := BuildSweptMesh(PartShape{}, single, 8, 8)
	for _, p := range []SweptProfile{ProfileCrest, ProfileFluke, ProfileWhiskers, ProfilePlume} {
		m := BuildSweptMesh(PartShape{Curl: 0.8}, p, 8, 8)
		if len(m.Verts) != p.Fan*len(one.Verts) {
			t.Errorf("fan of %d: %d verts, want %d", p.Fan, len(m.Verts), p.Fan*len(one.Verts))
		}
		tip, found := (PartShape{Curl: 0.8}).TipFor(p), false
		for _, v := range m.Verts {
			if math.Abs(float64(v.Y-tip.Y))+math.Abs(float64(v.Z-tip.Z))+math.Abs(float64(v.X)) < 1e-5 {
				found = true
			}
		}
		if !found {
			t.Errorf("fan of %d: handle tip %+v is not on the mesh", p.Fan, tip)
		}
	}
}

// A narrow root really is narrower than the widest point, and profiles
// without one are untouched.
func TestSweptRootNarrows(t *testing.T) {
	if w := ProfileEar.width(0); w >= ProfileEar.width(ProfileEar.Peak) {
		t.Fatalf("ear root %v not narrower than its peak", w)
	}
	if ProfileHorn.width(0) != 1 || ProfileHorn.handleU() != 0 {
		t.Fatalf("horn gained a root")
	}
}

// A jaw's two blades are mirror images: curling the part moves their
// tips toward each other, not off to the same side.
func TestSweptJawBladesMirror(t *testing.T) {
	tips := func(curl float32) (a, b Vec3) {
		m := BuildSweptMesh(PartShape{Curl: curl}, ProfileBeak, 6, 6)
		// A blade's tip follows its skirt ring and its 6 rings of 6.
		const tip = (6 + 1) * 6
		return m.Verts[tip], m.Verts[len(m.Verts)/2+tip]
	}
	a, b := tips(0)
	if math.Abs(float64(a.Y+b.Y)) > 1e-5 || math.Abs(float64(a.Z-b.Z)) > 1e-5 {
		t.Fatalf("straight jaw tips not mirrored: %+v %+v", a, b)
	}
	open := math.Abs(float64(a.Y - b.Y))
	a, b = tips(0.6)
	if math.Abs(float64(a.Y+b.Y)) > 1e-5 {
		t.Fatalf("curled jaw tips not mirrored: %+v %+v", a, b)
	}
	if closed := math.Abs(float64(a.Y - b.Y)); closed >= open {
		t.Fatalf("curling the jaw did not close it: gap %v -> %v", open, closed)
	}
}
