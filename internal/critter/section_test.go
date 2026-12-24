package critter

import (
	"math"
	"testing"
)

// TestSection checks that a cross-section sits on its bone, as thick as the
// bone says, in a plane across the body. The body tapers its bones' radii by up
// to a sixth. The first and last sections are drawn in a little from their
// bones, off the rounded caps.
func TestSection(t *testing.T) {
	c := New()
	for i, bone := range c.Bones() {
		off, thick := 1e-3, 0.2*float64(bone.Radius)
		if i == 0 || i == c.BoneCount()-1 {
			off, thick = 0.2, 0.06
		}
		centre, normal, binormal, radius := c.Section(i)
		if d := sub(centre, bone.Pos); math.Sqrt(float64(dotV(d, d))) > off {
			t.Errorf("section %d is at %v, its bone at %v", i, centre, bone.Pos)
		}
		if math.Abs(float64(radius-bone.Radius)) > thick {
			t.Errorf("section %d has radius %v, its bone %v", i, radius, bone.Radius)
		}
		for _, v := range []Vec3{normal, binormal} {
			if math.Abs(float64(dotV(v, v))-1) > 1e-3 {
				t.Errorf("section %d: %v is not a unit vector", i, v)
			}
		}
		if math.Abs(float64(dotV(normal, binormal))) > 1e-3 {
			t.Errorf("section %d: its axes are not square to each other", i)
		}
	}
}
