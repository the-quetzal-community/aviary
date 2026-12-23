package critter

import (
	"math"
	"testing"
)

func TestSetWeight_Idempotent(t *testing.T) {
	c := New()
	if !c.SetWeight("shape/length", 0.5) {
		t.Fatal("first SetWeight should report a change")
	}
	if c.SetWeight("shape/length", 0.5) {
		t.Error("repeated SetWeight to the same value should report no change")
	}
	if !c.SetWeight("shape/length", 0) {
		t.Error("returning to zero should report a change")
	}
	if len(c.Weights()) != 0 {
		t.Errorf("zero-weight slider should have been removed; weights=%v", c.Weights())
	}
}

func TestComputeShape_AppliesLength(t *testing.T) {
	c := New()
	base, _ := c.ComputeShape()
	c.SetWeight("shape/length", 1) // max stretch ⇒ ×1.5 Z extent
	stretched, _ := c.ComputeShape()
	if !approx(stretched[0].Z, base[0].Z*1.5, 1e-4) {
		t.Errorf("tail Z = %v, want %v", stretched[0].Z, base[0].Z*1.5)
	}
	if !approx(stretched[4].Z, base[4].Z*1.5, 1e-4) {
		t.Errorf("head Z = %v, want %v", stretched[4].Z, base[4].Z*1.5)
	}
}

func TestComputeShape_AppliesRadiusScalers(t *testing.T) {
	c := New()
	_, base := c.ComputeShape()
	c.SetWeight("shape/head_size", 1)
	c.SetWeight("shape/tail_size", -1)
	_, scaled := c.ComputeShape()
	if !approx(scaled[4], base[4]*1.5, 1e-4) {
		t.Errorf("head radius = %v, want %v (×1.5)", scaled[4], base[4]*1.5)
	}
	if !approx(scaled[0], base[0]*0.5, 1e-4) {
		t.Errorf("tail radius = %v, want %v (×0.5)", scaled[0], base[0]*0.5)
	}
}

func TestBuildMesh_HasExpectedTopology(t *testing.T) {
	c := New()
	const along, around = 8, 6
	m := c.BuildMesh(along, around)
	// Body rings, then per end one dome ring (around/4, at least 2,
	// counting the body's own end ring) and a pole.
	wantVerts := along*around + 2*(around+1)
	if len(m.Verts) != wantVerts {
		t.Errorf("Verts = %d, want %d", len(m.Verts), wantVerts)
	}
	// (along-1+2) rows of quads ⇒ 2 tris each, + 2 pole fans.
	wantIndices := ((along+1)*around*2 + around*2) * 3
	if len(m.Indices) != wantIndices {
		t.Errorf("Indices = %d, want %d", len(m.Indices), wantIndices)
	}
}

func TestBuildMesh_AllIndicesInRange(t *testing.T) {
	c := New()
	c.SetWeight("shape/length", 1)
	c.SetWeight("shape/arch", 1)
	m := c.BuildMesh(16, 12)
	for i, idx := range m.Indices {
		if int(idx) < 0 || int(idx) >= len(m.Verts) {
			t.Fatalf("index[%d] = %d out of range [0, %d)", i, idx, len(m.Verts))
		}
	}
}

func TestBuildMesh_CapsConnectToRings(t *testing.T) {
	// Sanity: each end's pole stands one cap height out from its last
	// control, along the spine.
	c := New()
	const along, around = 12, 8
	m := c.BuildMesh(along, around)
	controls, radii := c.ComputeShape()
	tail := m.Verts[along*around+around]
	head := m.Verts[len(m.Verts)-1]
	n := len(controls)
	if d := length(sub(tail, controls[0])); !approx(d, capHeight*radii[0], 1e-4) {
		t.Errorf("tail pole stands %v out, want %v", d, capHeight*radii[0])
	}
	if d := length(sub(head, controls[n-1])); !approx(d, capHeight*radii[n-1], 1e-4) {
		t.Errorf("head pole stands %v out, want %v", d, capHeight*radii[n-1])
	}
}

func length(v Vec3) float32 { return float32(math.Sqrt(float64(dotV(v, v)))) }

// Parts sit on the surface that is drawn: every dome vertex must map to
// an anchor that leads back to it, facing the way the mesh faces there.
func TestCapAnchorsSitOnTheDome(t *testing.T) {
	c := New()
	const along, around = 24, 12
	m := c.BuildMesh(along, around)
	for i := along * around; i < len(m.Verts); i++ {
		at, theta, off := c.ClosestAnchor(m.Verts[i])
		if at != 0 && at != 1 {
			t.Fatalf("dome vert %d anchored at t=%v, not on a cap", i, at)
		}
		pos, outward, _ := c.AnchorPoint(at, theta, off)
		if d := length(sub(pos, m.Verts[i])); d > 0.004 {
			t.Errorf("dome vert %d comes back %v away", i, d)
		}
		if dot := dotV(outward, m.Normals[i]); dot < 0.98 {
			t.Errorf("dome vert %d: anchor faces %v, mesh %v", i, outward, m.Normals[i])
		}
	}
}

// The body passes through every radius the player set and never swells
// past the two it lies between.
func TestRadiusStaysBetweenBones(t *testing.T) {
	radii := []float32{0.08, 0.3, 0.4, 0.25, 0.3, 0.3, 1.5, 0.02}
	for i := 0; i < len(radii)-1; i++ {
		lo, hi := min(radii[i], radii[i+1]), max(radii[i], radii[i+1])
		if r := monotone(radii, i, 0); !approx(r, radii[i], 1e-6) {
			t.Errorf("bone %d: radius %v, want %v", i, r, radii[i])
		}
		for k := 0; k <= 20; k++ {
			if r := monotone(radii, i, float32(k)/20); r < lo-1e-5 || r > hi+1e-5 {
				t.Errorf("between %d and %d: radius %v outside [%v, %v]", i, i+1, r, lo, hi)
			}
		}
	}
}

func approx(a, b, tol float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= tol
}

func approxVec(a, b Vec3, tol float32) bool {
	return approx(a.X, b.X, tol) && approx(a.Y, b.Y, tol) && approx(a.Z, b.Z, tol)
}

// Suppress "imported and not used" if a test gets stripped during edits.
var _ = math.Pi

// TestRestore_RoundTrip is the snapshot contract: a critter state captured
// via Bones()/Legs()/Weights() and re-installed via Restore() must be
// byte-identical to the original — that fidelity is what lets the load-time
// snapshot skip replaying the thousands of sculpts that built the shape.
func TestRestore_RoundTrip(t *testing.T) {
	// Build a non-trivial state: grow the chain, edit bones, add legs,
	// edit a joint, set some weights — i.e. the kinds of edits the 40k
	// recorded sculpts fold into.
	src := New()
	src.AppendHead()
	src.AppendTail()
	src.MoveBone(2, Vec3{X: 0, Y: 0.35, Z: 0.1})
	src.SetBoneRadius(1, 0.42)
	src.AppendLeg()
	src.AppendLegAt(3)
	src.SetLegJoint(0, LegKnee, Vec3{X: 0.4, Y: -0.2, Z: -0.1})
	src.SetLegJointRadius(1, LegFoot, 0.06)
	src.SetWeight("shape/length", 0.7)
	src.SetWeight("shape/head_size", -0.3)

	bones := src.Bones()
	legs := src.Legs()
	weights := src.Weights()

	// Restore into a fresh critter that started from a DIFFERENT shape, so
	// a partial restore (e.g. forgetting to replace legs) would show up.
	dst := New()
	dst.AppendLeg()
	dst.SetWeight("shape/length", -1)
	dst.Restore(bones, legs, weights)

	if dst.BoneCount() != src.BoneCount() {
		t.Fatalf("bone count = %d, want %d", dst.BoneCount(), src.BoneCount())
	}
	for i, b := range src.BonesView() {
		gb, _ := dst.BoneAt(i)
		if !approxVec(gb.Pos, b.Pos, 0) || gb.Radius != b.Radius {
			t.Errorf("bone %d = %+v, want %+v", i, gb, b)
		}
	}
	if dst.LegCount() != src.LegCount() {
		t.Fatalf("leg count = %d, want %d", dst.LegCount(), src.LegCount())
	}
	for i, l := range src.LegsView() {
		gl := dst.LegsView()[i]
		if gl != l {
			t.Errorf("leg %d = %+v, want %+v", i, gl, l)
		}
	}
	if got, want := dst.Weights(), weights; len(got) != len(want) {
		t.Fatalf("weights len = %d, want %d", len(got), len(want))
	} else {
		for k, v := range want {
			if got[k] != v {
				t.Errorf("weight %q = %v, want %v", k, got[k], v)
			}
		}
	}
}

// TestRestore_NoAliasing guards against the restored critter sharing
// backing storage with the caller's snapshot slices/map — a later edit to
// one must not bleed into the other (the snapshot is a frozen baseline).
func TestRestore_NoAliasing(t *testing.T) {
	src := New()
	src.AppendLeg()
	src.SetWeight("shape/length", 0.5)
	bones, legs, weights := src.Bones(), src.Legs(), src.Weights()

	dst := New()
	dst.Restore(bones, legs, weights)

	// Mutate the snapshot inputs after restore; dst must be unaffected.
	bones[0].Radius = 99
	if len(legs) > 0 {
		legs[0].HipRadius = 99
	}
	weights["shape/length"] = 99

	if gb, _ := dst.BoneAt(0); gb.Radius == 99 {
		t.Error("bone radius aliased the caller's slice")
	}
	if dst.LegCount() > 0 && dst.LegsView()[0].HipRadius == 99 {
		t.Error("leg radius aliased the caller's slice")
	}
	if dst.Weight("shape/length") == 99 {
		t.Error("weight aliased the caller's map")
	}
}

func TestAnchorPoint_OnSurface(t *testing.T) {
	c := New()
	// Pick an arbitrary point part-way along the body. The anchor
	// position should lie on the radial surface at that t — i.e.
	// distance from the spine equals the radius there.
	const tt, theta = float32(0.3), float32(0.7)
	pos, outward, along := c.AnchorPoint(tt, theta, 0)
	// outward should be a unit vector.
	mag := outward.X*outward.X + outward.Y*outward.Y + outward.Z*outward.Z
	if !approx(mag, 1, 1e-4) {
		t.Errorf("|outward| = %v, want 1", mag)
	}
	// along should also be unit-length.
	mag = along.X*along.X + along.Y*along.Y + along.Z*along.Z
	if !approx(mag, 1, 1e-4) {
		t.Errorf("|along| = %v, want 1", mag)
	}
	// Distance from the spine sample to pos must equal radius at t.
	s := c.sampleSpineAt(tt)
	dx, dy, dz := pos.X-s.pos.X, pos.Y-s.pos.Y, pos.Z-s.pos.Z
	d := float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
	if !approx(d, s.radius, 1e-4) {
		t.Errorf("surface offset = %v, want radius %v", d, s.radius)
	}
}

func TestClosestAnchor_Roundtrip(t *testing.T) {
	c := New()
	for _, tc := range []struct{ T, Theta float32 }{
		{0.25, 0.5},
		{0.5, -1.2},
		{0.75, 2.5},
	} {
		pos, _, _ := c.AnchorPoint(tc.T, tc.Theta, 0)
		gotT, gotTheta, _ := c.ClosestAnchor(pos)
		// Coarse scan precision: t is correct to ~1/63, theta is
		// exact once t is locked in.
		if approx(gotT, tc.T, 0.05) == false {
			t.Errorf("T: got %v want %v", gotT, tc.T)
		}
		// Wrap theta into [-π, π] for comparison.
		dt := gotTheta - tc.Theta
		for dt > math.Pi {
			dt -= 2 * math.Pi
		}
		for dt < -math.Pi {
			dt += 2 * math.Pi
		}
		if approx(dt, 0, 0.2) == false {
			t.Errorf("Theta: got %v want %v (diff %v)", gotTheta, tc.Theta, dt)
		}
	}
}

func TestAnchorPoint_CapAcceptsLateralOffset(t *testing.T) {
	c := New()
	// At the head cap with a non-zero radial offset, the anchor
	// should land that far from the axis, up on the dome, facing mostly
	// forward but leaning the way the dome does.
	const theta = float32(1.1)
	const off = float32(0.15)
	pos, outward, _ := c.AnchorPoint(1, theta, off)
	s := c.sampleSpineAt(1)
	from := sub(pos, s.pos)
	rise := dotV(from, s.tan)
	if want := capHeight * float32(math.Sqrt(float64(s.radius*s.radius-off*off))); !approx(rise, want, 1e-4) {
		t.Errorf("cap anchor stands %v out, want %v", rise, want)
	}
	if dist := float32(math.Sqrt(float64(dotV(from, from) - rise*rise))); !approx(dist, off, 1e-4) {
		t.Errorf("cap anchor is %v from the axis, want %v", dist, off)
	}
	if lean := dotV(outward, s.tan); lean < 0.7 || lean > 0.99 {
		t.Errorf("cap outward %v leans %v along the snout", outward, lean)
	}
	// Dead centre still points straight ahead.
	if _, outward, _ := c.AnchorPoint(1, theta, 0); !approxVec(outward, s.tan, 1e-4) {
		t.Errorf("cap centre faces %v, want %v", outward, s.tan)
	}
}

func TestAppendHead_ExtendsForward(t *testing.T) {
	c := New()
	n0 := c.BoneCount()
	last := c.Bones()[n0-1]
	step := Vec3{
		X: last.Pos.X - c.Bones()[n0-2].Pos.X,
		Y: last.Pos.Y - c.Bones()[n0-2].Pos.Y,
		Z: last.Pos.Z - c.Bones()[n0-2].Pos.Z,
	}
	idx := c.AppendHead()
	if idx != n0 {
		t.Errorf("AppendHead idx = %d, want %d", idx, n0)
	}
	if c.BoneCount() != n0+1 {
		t.Errorf("BoneCount = %d, want %d", c.BoneCount(), n0+1)
	}
	got := c.Bones()[n0].Pos
	want := Vec3{X: last.Pos.X + step.X, Y: last.Pos.Y + step.Y, Z: last.Pos.Z + step.Z}
	if !approxVec(got, want, 1e-4) {
		t.Errorf("new head pos = %v, want %v", got, want)
	}
}

func TestAppendTail_ExtendsBackward(t *testing.T) {
	c := New()
	n0 := c.BoneCount()
	first := c.Bones()[0]
	step := Vec3{
		X: first.Pos.X - c.Bones()[1].Pos.X,
		Y: first.Pos.Y - c.Bones()[1].Pos.Y,
		Z: first.Pos.Z - c.Bones()[1].Pos.Z,
	}
	idx := c.AppendTail()
	if idx != 0 {
		t.Errorf("AppendTail idx = %d, want 0", idx)
	}
	if c.BoneCount() != n0+1 {
		t.Errorf("BoneCount = %d, want %d", c.BoneCount(), n0+1)
	}
	got := c.Bones()[0].Pos
	want := Vec3{X: first.Pos.X + step.X, Y: first.Pos.Y + step.Y, Z: first.Pos.Z + step.Z}
	if !approxVec(got, want, 1e-4) {
		t.Errorf("new tail pos = %v, want %v", got, want)
	}
}

func TestRemoveBone_RefusesUnderTwo(t *testing.T) {
	c := New()
	for c.BoneCount() > 2 {
		if !c.RemoveHead() {
			t.Fatal("RemoveHead refused to remove with >2 bones")
		}
	}
	if c.RemoveHead() {
		t.Errorf("RemoveHead succeeded with only 2 bones; expected refusal")
	}
	if c.RemoveTail() {
		t.Errorf("RemoveTail succeeded with only 2 bones; expected refusal")
	}
}

func TestMoveBone_UpdatesShape(t *testing.T) {
	c := New()
	idx := c.BoneCount() - 1
	want := Vec3{X: 0, Y: 2, Z: 3}
	if !c.MoveBone(idx, want) {
		t.Fatal("MoveBone returned false on a real change")
	}
	if c.MoveBone(idx, want) {
		t.Error("MoveBone returned true on no-op")
	}
	controls, _ := c.ComputeShape()
	if controls[idx] != want {
		t.Errorf("controls[%d] = %v, want %v", idx, controls[idx], want)
	}
}

func TestAppendLeg_DefaultPose(t *testing.T) {
	c := New()
	idx := c.AppendLeg()
	if idx != 0 {
		t.Fatalf("AppendLeg idx = %d, want 0", idx)
	}
	if c.LegCount() != 1 {
		t.Errorf("LegCount = %d, want 1", c.LegCount())
	}
	leg := c.Legs()[0]
	// Default attach should land somewhere in the chain, not past the
	// ends — defaultLegAttach uses len/4 clamped to ≥1 on the default
	// 5-bone critter.
	if leg.Attach <= 0 || leg.Attach >= c.BoneCount()-1 {
		t.Errorf("Attach = %d, want interior bone in [1,%d)", leg.Attach, c.BoneCount()-1)
	}
	// Joints should be stored on the +X side; foot should sit below
	// the hip (more negative Y) so the rest pose looks plausibly
	// downward.
	if leg.Hip.X < 0 || leg.Knee.X < 0 || leg.Foot.X < 0 {
		t.Errorf("joints must store +X coords; got %+v", leg)
	}
	if !(leg.Foot.Y < leg.Knee.Y && leg.Knee.Y < leg.Hip.Y) {
		t.Errorf("Y ordering broken: hip=%v knee=%v foot=%v", leg.Hip.Y, leg.Knee.Y, leg.Foot.Y)
	}
}

func TestSetLegJoint_NormalisesX(t *testing.T) {
	c := New()
	c.AppendLeg()
	// Passing a negative X should be reflected to positive — legs are
	// mirrored, so the storage convention is +X only.
	if !c.SetLegJoint(0, LegKnee, Vec3{X: -0.4, Y: -0.2, Z: 0.1}) {
		t.Fatal("SetLegJoint returned false on a real change")
	}
	knee := c.Legs()[0].Knee
	if knee.X != 0.4 {
		t.Errorf("X = %v, want 0.4 (positive mirror)", knee.X)
	}
	if knee.Y != -0.2 || knee.Z != 0.1 {
		t.Errorf("Y/Z not stored: got %+v", knee)
	}
}

func TestSetLegJointAxis_Idempotent(t *testing.T) {
	c := New()
	c.AppendLeg()
	if !c.SetLegJointAxis(0, LegKnee, 2, 0.2) {
		t.Fatal("first SetLegJointAxis should report change")
	}
	if c.SetLegJointAxis(0, LegKnee, 2, 0.2) {
		t.Error("repeated SetLegJointAxis to same value should report no change")
	}
}

func TestSetLegJoint_ClampsToGround(t *testing.T) {
	c := New()
	c.AppendLeg()
	c.SetLegJoint(0, LegFoot, Vec3{X: 0.3, Y: -5, Z: 0})
	if got := c.Legs()[0].Foot.Y; got != GroundY {
		t.Errorf("Foot Y after underground set = %v, want %v (GroundY)", got, GroundY)
	}
	c.SetLegJointAxis(0, LegKnee, 1, -10)
	if got := c.Legs()[0].Knee.Y; got != GroundY {
		t.Errorf("Knee Y after underground axis set = %v, want %v", got, GroundY)
	}
}

func TestRemoveLeg_ShiftsIndices(t *testing.T) {
	c := New()
	c.AppendLeg()
	c.AppendLeg()
	c.AppendLeg()
	if !c.RemoveLeg(1) {
		t.Fatal("RemoveLeg refused")
	}
	if c.LegCount() != 2 {
		t.Errorf("LegCount = %d, want 2", c.LegCount())
	}
	if c.RemoveLeg(5) {
		t.Error("RemoveLeg accepted out-of-range index")
	}
}

func TestAppendTail_BumpsLegAttach(t *testing.T) {
	c := New()
	c.AppendLeg()
	before := c.Legs()[0].Attach
	c.AppendTail()
	after := c.Legs()[0].Attach
	if after != before+1 {
		t.Errorf("leg Attach after AppendTail = %d, want %d", after, before+1)
	}
}

func TestRemoveTail_DecrementsLegAttach(t *testing.T) {
	c := New()
	c.AppendLeg()
	before := c.Legs()[0].Attach
	c.RemoveTail()
	after := c.Legs()[0].Attach
	if before > 0 && after != before-1 {
		t.Errorf("leg Attach after RemoveTail = %d, want %d", after, before-1)
	}
}

func TestRemoveHead_ClampsLegAttach(t *testing.T) {
	c := New()
	// Attach a leg explicitly to the head bone so RemoveHead has to
	// clamp it.
	tip := c.BoneCount() - 1
	c.AppendLegAt(tip)
	c.RemoveHead()
	got := c.Legs()[0].Attach
	if got != c.BoneCount()-1 {
		t.Errorf("Attach after RemoveHead = %d, want %d (new tip)", got, c.BoneCount()-1)
	}
}

func TestBuildLegMesh_HasMirrorAndIndicesInRange(t *testing.T) {
	c := New()
	c.AppendLeg()
	leg := c.Legs()[0]
	const rings, around = 4, 6
	m := c.BuildLegMesh(leg, rings, around, true)
	// Single continuous tube: rings*2 - 1 ring samples (shared knee)
	// times segmentsAround verts per ring, plus one foot cap vert,
	// plus the hip hemisphere (pole + hemiRings-1 latitude rings,
	// hemiRings = max(2, rings/2)). Mirror doubles the total.
	hemiRings := rings / 2
	if hemiRings < 2 {
		hemiRings = 2
	}
	wantPerSide := (rings*2-1)*around + 1 + 1 + (hemiRings-1)*around
	if len(m.Verts) != wantPerSide*2 {
		t.Errorf("Verts = %d, want %d (per-side x 2)", len(m.Verts), wantPerSide*2)
	}
	if len(m.Normals) != len(m.Verts) {
		t.Errorf("Normals=%d, Verts=%d — must match", len(m.Normals), len(m.Verts))
	}
	for i, idx := range m.Indices {
		if int(idx) < 0 || int(idx) >= len(m.Verts) {
			t.Fatalf("index[%d] = %d out of range [0,%d)", i, idx, len(m.Verts))
		}
	}
	// Mirror half should contain a vert with negated X for each
	// vert in the primary half.
	mid := wantPerSide
	for i := 0; i < mid; i++ {
		if !approx(m.Verts[i].X, -m.Verts[mid+i].X, 1e-4) {
			t.Errorf("mirror X mismatch at %d: %v vs %v", i, m.Verts[i].X, m.Verts[mid+i].X)
		}
	}
}

func TestClosestAnchor_CapPreservesRadial(t *testing.T) {
	c := New()
	// Construct a point ON the head cap disc (perpendicular to the
	// tangent at the head endpoint, offset by some radial distance)
	// and check ClosestAnchor reports t=1 + a matching offset.
	const theta = float32(0.4)
	const off = float32(0.2)
	pos, _, _ := c.AnchorPoint(1, theta, off)
	gotT, _, gotOff := c.ClosestAnchor(pos)
	if gotT != 1 {
		t.Errorf("t: got %v, want 1", gotT)
	}
	if !approx(gotOff, off, 1e-3) {
		t.Errorf("off: got %v, want %v", gotOff, off)
	}
}

func TestLegKind_NameRoundTrip(t *testing.T) {
	for _, kind := range []LegKind{LegKindMammal, LegKindArm, LegKindInsect, LegKindBird} {
		got, ok := LegKindFromName(kind.Name())
		if !ok || got != kind {
			t.Errorf("LegKindFromName(%q) = (%v, %v), want (%v, true)", kind.Name(), got, ok, kind)
		}
	}
	if _, ok := LegKindFromName("centaur"); ok {
		t.Error("unknown kind name should report ok=false")
	}
	if LegKind(99).Name() != "mammal" {
		t.Errorf("out-of-range kind should name as mammal, got %q", LegKind(99).Name())
	}
}

func TestSetLegKind(t *testing.T) {
	c := New()
	i := c.AppendLeg()
	if !c.SetLegKind(i, LegKindInsect) {
		t.Fatal("first SetLegKind should report a change")
	}
	if c.SetLegKind(i, LegKindInsect) {
		t.Error("repeated SetLegKind to the same value should report no change")
	}
	if got := c.LegsView()[i].Kind; got != LegKindInsect {
		t.Errorf("Kind = %v, want %v", got, LegKindInsect)
	}
	// Unknown kinds clamp to mammal rather than storing garbage.
	c.SetLegKind(i, LegKind(42))
	if got := c.LegsView()[i].Kind; got != LegKindMammal {
		t.Errorf("out-of-range kind stored as %v, want mammal", got)
	}
	if c.SetLegKind(99, LegKindBird) {
		t.Error("out-of-range leg index should be a no-op")
	}
}

func TestLegRestPoseAtPosKind_Silhouettes(t *testing.T) {
	c := New()
	hip := Vec3{X: 0.3, Y: 0.2, Z: 0.1}

	mammal, ok := c.LegRestPoseAtPosKind(hip, LegKindMammal)
	if !ok {
		t.Fatal("mammal pose not ok")
	}
	legacy, _ := c.LegRestPoseAtPos(hip)
	legacy.Kind = LegKindMammal // only the Kind tag may differ
	if mammal != legacy {
		t.Errorf("mammal kind pose %+v != legacy pose %+v", mammal, legacy)
	}
	if mammal.Foot.Y != GroundY {
		t.Errorf("mammal foot Y = %v, want ground %v", mammal.Foot.Y, GroundY)
	}

	insect, _ := c.LegRestPoseAtPosKind(hip, LegKindInsect)
	if insect.Knee.Y <= insect.Hip.Y {
		t.Errorf("insect knee (Y=%v) should peak above the hip (Y=%v)", insect.Knee.Y, insect.Hip.Y)
	}
	if insect.Foot.Y != GroundY {
		t.Errorf("insect foot Y = %v, want ground %v", insect.Foot.Y, GroundY)
	}
	if insect.Foot.X <= mammal.Foot.X {
		t.Errorf("insect foot should splay wider (X=%v) than mammal (X=%v)", insect.Foot.X, mammal.Foot.X)
	}

	bird, _ := c.LegRestPoseAtPosKind(hip, LegKindBird)
	if bird.Knee.Z >= bird.Hip.Z {
		t.Errorf("bird ankle (Z=%v) should trail behind the hip (Z=%v)", bird.Knee.Z, bird.Hip.Z)
	}
	if bird.Foot.Y != GroundY {
		t.Errorf("bird foot Y = %v, want ground %v", bird.Foot.Y, GroundY)
	}

	arm, _ := c.LegRestPoseAtPosKind(hip, LegKindArm)
	if arm.Foot.Y <= GroundY {
		t.Errorf("arm hand (Y=%v) should hang above the ground %v", arm.Foot.Y, GroundY)
	}
	if arm.Knee.Z >= arm.Hip.Z {
		t.Errorf("arm elbow (Z=%v) should trail behind the shoulder (Z=%v)", arm.Knee.Z, arm.Hip.Z)
	}
}

func TestAppendLegAtPosKind_StoresKind(t *testing.T) {
	c := New()
	i := c.AppendLegAtPosKind(Vec3{X: 0.2, Y: 0.1, Z: 0}, LegKindBird)
	if i < 0 {
		t.Fatal("append failed")
	}
	if got := c.LegsView()[i].Kind; got != LegKindBird {
		t.Errorf("Kind = %v, want bird", got)
	}
}

func TestRestore_PreservesLegKind(t *testing.T) {
	c := New()
	c.AppendLegAtPosKind(Vec3{X: 0.2, Y: 0.1, Z: 0}, LegKindInsect)
	d := New()
	d.Restore(c.Bones(), c.Legs(), c.Weights())
	if got := d.LegsView()[0].Kind; got != LegKindInsect {
		t.Errorf("restored Kind = %v, want insect", got)
	}
}

func TestBuildLegMesh_HipCapIsSpherical(t *testing.T) {
	c := New()
	c.AppendLeg()
	leg := c.Legs()[0]
	const rings, around = 4, 6
	m := c.BuildLegMesh(leg, rings, around, false)
	// The hip hemisphere's verts trail the tube + foot cap; every one
	// must sit exactly hipR from the hip (it's a sphere section), and
	// on the far side of the hip from the knee (the dome points away
	// from the femur, closing the tube's previously-open top).
	tubeAndFoot := (rings*2-1)*around + 1
	if len(m.Verts) <= tubeAndFoot {
		t.Fatalf("no hip-cap verts: %d total, tube+foot %d", len(m.Verts), tubeAndFoot)
	}
	femur := Vec3{
		X: leg.Knee.X - leg.Hip.X,
		Y: leg.Knee.Y - leg.Hip.Y,
		Z: leg.Knee.Z - leg.Hip.Z,
	}
	for i := tubeAndFoot; i < len(m.Verts); i++ {
		v := m.Verts[i]
		d := Vec3{X: v.X - leg.Hip.X, Y: v.Y - leg.Hip.Y, Z: v.Z - leg.Hip.Z}
		r := float32(math.Sqrt(float64(d.X*d.X + d.Y*d.Y + d.Z*d.Z)))
		if !approx(r, leg.HipRadius, 1e-4) {
			t.Errorf("cap vert %d at radius %v, want %v", i, r, leg.HipRadius)
		}
		if dot := d.X*femur.X + d.Y*femur.Y + d.Z*femur.Z; dot > 1e-6 {
			t.Errorf("cap vert %d leans toward the knee (dot %v > 0)", i, dot)
		}
	}
}

// MoveLeg puts a re-grown leg back in the slot it was removed from
// (undo of a leg removal), leaving the other legs in order.
func TestMoveLegRestoresSlot(t *testing.T) {
	c := New()
	for i := 0; i < 4; i++ {
		c.AppendLegAtPos(Vec3{X: 0.2, Y: 0, Z: float32(i) * 0.3})
	}
	want := c.Legs()
	removed := want[1]
	c.RemoveLeg(1)
	idx := c.AppendLegAtPosKind(removed.Hip, removed.Kind)
	if !c.MoveLeg(idx, 1) {
		t.Fatal("MoveLeg refused")
	}
	got := c.Legs()
	if len(got) != len(want) {
		t.Fatalf("leg count %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Hip != want[i].Hip {
			t.Errorf("leg %d hip %+v, want %+v", i, got[i].Hip, want[i].Hip)
		}
	}
	if c.MoveLeg(0, 0) || c.MoveLeg(9, 0) || c.MoveLeg(0, -1) {
		t.Error("MoveLeg accepted a no-op or out-of-range move")
	}
}

// Whatever a critter's size and build, Frame shows all of it, centred, and
// large enough to work on, looking at a point on its midline.
func TestFrame(t *testing.T) {
	// Three-quarters on and a little from above, as the editor opens.
	sn, cs := float32(math.Sin(0.9)), float32(math.Cos(0.9))
	const down, level = 0.31623, 0.94868
	right := Vec3{X: cs, Z: -sn}
	back := Vec3{X: sn * level, Y: down, Z: cs * level}
	up := cross(back, right)
	const wide, tall = 1.0, 0.48 // most of a 16:9 view, 75 degrees tall

	shaped := func(k, thick float32, upright bool) *Critter {
		c := New()
		for i, b := range c.Bones() {
			p := Vec3{X: b.Pos.X * k, Y: b.Pos.Y * k, Z: b.Pos.Z * k}
			if upright {
				p.Y, p.Z = p.Z, p.Y
			}
			c.MoveBone(i, p)
			c.SetBoneRadius(i, b.Radius*k*thick)
		}
		c.AppendLeg()
		return c
	}
	for name, c := range map[string]*Critter{
		"plain": shaped(1, 1, false), "small": shaped(0.2, 1, false), "large": shaped(6, 1, false),
		"thin": shaped(1, 0.3, false), "round": shaped(0.5, 3, false), "upright": shaped(1, 1, true),
	} {
		balls := c.Balls()
		centre, distance := Frame(balls, right, up, back, wide, tall)
		if absF(centre.X) > 1e-4 {
			t.Errorf("%s: looks at %v, off the midline", name, centre)
		}
		box := [4]float32{9, -9, 9, -9}
		for _, b := range balls {
			for i := range 200 { // points all over the ball
				y := 1 - 2*(float64(i)+0.5)/200
				r, a := math.Sqrt(1-y*y), float64(i)*2.39996
				p := sub(add(b.At, Vec3{
					X: b.Radius * float32(r*math.Cos(a)), Y: b.Radius * float32(y), Z: b.Radius * float32(r*math.Sin(a)),
				}), centre)
				depth := distance - dotV(p, back)
				if depth <= 0 {
					t.Fatalf("%s: part of it is behind the camera", name)
				}
				x, y2 := dotV(p, right)/depth/wide, dotV(p, up)/depth/tall
				box = [4]float32{min(box[0], x), max(box[1], x), min(box[2], y2), max(box[3], y2)}
			}
		}
		t.Logf("%s: distance %.2f, fills %.2f x %.2f", name, distance, (box[1]-box[0])/2, (box[3]-box[2])/2)
		for _, v := range box {
			if absF(v) > 1.01 {
				t.Errorf("%s runs out of the view: %v", name, box)
				break
			}
		}
		if absF(box[0]+box[1]) > 0.15 || absF(box[2]+box[3]) > 0.15 {
			t.Errorf("%s is off centre: %v", name, box)
		}
		if max(box[1]-box[0], box[3]-box[2])/2 < 0.45 {
			t.Errorf("%s is small in the view: %v", name, box)
		}
	}
}
