package critter

import "math"

// PartShape is the player-sculpted shape of a parametric part (horn,
// fin, …): a tapered section swept along a circular arc. The three
// values are stored as offsets from a neutral primitive so the zero
// value IS the default part — a short straight cone — and a record
// that predates a parameter decodes to the neutral shape.
//
//	Length — log2 multiplier on the neutral length
//	Curl   — total bend of the arc in radians (0 = straight)
//	Girth  — log2 multiplier on the neutral base radius
//
// The part's local frame matches CritterBody.positionPart: +Z points
// out of the body surface, and the arc bends toward +Y.
type PartShape struct {
	Length, Curl, Girth float32
}

const (
	sweptNeutralLength = float32(0.25)
	sweptNeutralGirth  = float32(0.06)
	sweptMaxExponent   = float32(3)
	sweptMaxCurl       = float32(5.5)
)

func clampf(v, lo, hi float32) float32 {
	if v != v {
		return 0 // NaN from a corrupt record
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Clamped returns s with every parameter inside its supported range,
// so a hostile or corrupt record can't build a degenerate mesh.
func (s PartShape) Clamped() PartShape {
	return PartShape{
		Length: clampf(s.Length, -sweptMaxExponent, sweptMaxExponent),
		Curl:   clampf(s.Curl, -sweptMaxCurl, sweptMaxCurl),
		Girth:  clampf(s.Girth, -sweptMaxExponent, sweptMaxExponent),
	}
}

// Dims resolves the stored offsets into local-space measurements: arc
// length, total bend angle and base radius.
func (s PartShape) Dims() (length, curl, girth float32) {
	return s.DimsFor(SweptProfile{})
}

// DimsFor is Dims for a part of profile p, whose neutral primitive may
// be longer or thicker than the plain cone's.
func (s PartShape) DimsFor(p SweptProfile) (length, curl, girth float32) {
	s = s.Clamped()
	length = sweptNeutralLength * p.lengthScale() * float32(math.Exp2(float64(s.Length)))
	girth = sweptNeutralGirth * p.girthScale() * float32(math.Exp2(float64(s.Girth)))
	return length, s.Curl, girth
}

// arcPoint evaluates the centre line at u ∈ [0,1]: position, plus the
// in-plane normal (perpendicular to the tangent, toward the outside
// of the bend when curl > 0 … the side the section's Y axis rides).
func arcPoint(length, curl, u float32) (pos, normal Vec3) {
	a := float64(curl * u)
	if math.Abs(float64(curl)) < 1e-4 {
		return Vec3{Z: length * u}, Vec3{Y: 1}
	}
	r := float64(length / curl)
	pos = Vec3{Y: float32(r * (1 - math.Cos(a))), Z: float32(r * math.Sin(a))}
	normal = Vec3{Y: float32(math.Cos(a)), Z: float32(-math.Sin(a))}
	return pos, normal
}

// Tip is the local-space end point of the part's centre line — where
// the editor puts the sculpt handle.
func (s PartShape) Tip() Vec3 { return s.TipFor(SweptProfile{}) }

// TipFor is Tip for a part of profile p.
func (s PartShape) TipFor(p SweptProfile) Vec3 {
	length, curl, _ := s.DimsFor(p)
	pos, _ := arcPoint(length, curl, 1)
	return lean(pos, p.handleAngle())
}

// WithTip returns s re-solved so its centre line ends at the local
// point (y, z) in the bend plane: dragging the tip handle sets length
// and curl together. A circular arc leaving the origin along +Z
// reaches a chord at angle α after bending 2α, so curl = 2α and the
// arc length follows from the chord.
func (s PartShape) WithTip(y, z float32) PartShape {
	return s.WithTipFor(SweptProfile{}, y, z)
}

// WithTipFor is WithTip for a part of profile p.
func (s PartShape) WithTipFor(p SweptProfile, y, z float32) PartShape {
	// Solve in the frame of the blade the handle sits on.
	at := lean(Vec3{Y: y, Z: z}, -p.handleAngle())
	y, z = at.Y, at.Z
	chord := math.Hypot(float64(y), float64(z))
	if chord < 1e-5 {
		return s
	}
	alpha := math.Atan2(float64(y), float64(z))
	curl := clampf(float32(2*alpha), -sweptMaxCurl, sweptMaxCurl)
	half := float64(curl) / 2
	length := chord
	if math.Abs(half) > 1e-3 {
		length = chord * half / math.Sin(half)
	}
	s.Curl = curl
	s.Length = float32(math.Log2(length / float64(sweptNeutralLength*p.lengthScale())))
	return s.Clamped()
}

// WithGirth returns s with its base radius set to r (local units).
func (s PartShape) WithGirth(r float32) PartShape {
	return s.WithGirthFor(SweptProfile{}, r)
}

// WithGirthFor is WithGirth for a part of profile p.
func (s PartShape) WithGirthFor(p SweptProfile, r float32) PartShape {
	if r < 1e-5 {
		r = 1e-5
	}
	s.Girth = float32(math.Log2(float64(r / (sweptNeutralGirth * p.girthScale()))))
	return s.Clamped()
}

// SweptProfile is the cross-section a parametric part sweeps along its
// arc. Side scales the section across the bend plane (local X),
// Depth within it; Taper is the exponent of the falloff toward the
// tip (1 = straight cone, <1 = stays broad then closes late).
//
// Length and Girth scale the neutral primitive (zero means 1): a tail
// starts longer and thicker than a horn, while the stored PartShape
// offsets keep meaning "relative to this part's own neutral".
//
// Hang shifts the section off the arc within the bend plane, in units
// of its own half-depth: 0 centres it on the arc (horn, fin), 1 makes
// the arc the section's edge with the rest hanging toward the inside
// of a positive curl — a wing's leading edge with the membrane behind.
//
// Root and Peak give the part a narrow root: the section starts at
// Root × its full size and swells to full by Peak (a fraction of the
// length) before the taper closes it — a paddle, a knobbed rod, a
// diamond plate. Root 0 (or 1) means no narrowing.
//
// Fan repeats the whole blade Fan times from the same root, spread
// evenly over Spread radians within the bend plane: a crest, a plume,
// a fork (Fan 2). Fan 0 or 1 is a single blade. Jaw makes the fan's
// two sides mirror images that bend toward each other (see bladeCurl).
type SweptProfile struct {
	Side, Depth, Taper float32
	Length, Girth      float32
	Hang               float32
	Root, Peak         float32
	Fan                int
	Spread             float32
	Jaw                bool
}

// bladeCurl is the bend of blade i for a part curled by curl. The
// blades of a Jaw on the far side of the middle bend the opposite
// way, so curling the part closes (or opens) them against each other
// like a beak or a pair of pincers, where a plain fan's blades all
// bend alike.
func (p SweptProfile) bladeCurl(i int, curl float32) float32 {
	if p.Jaw && p.bladeAngle(i) < 0 {
		return -curl
	}
	return curl
}

// rooted reports whether the profile narrows toward its root.
func (p SweptProfile) rooted() bool { return p.Root > 0 && p.Root < 1 && p.Peak > 0 }

// width is the section's size at u ∈ [0,1] as a fraction of the base
// radius: the root swell times the taper toward the tip.
func (p SweptProfile) width(u float32) float32 {
	w := float32(math.Pow(float64(1-u), float64(p.Taper)))
	if p.rooted() {
		t := clampf(u/p.Peak, 0, 1)
		// The later the peak, the later the swell begins: a late peak
		// is a knob on a stalk, not a long even widening.
		if late := p.Peak - 0.5; late > 0 {
			t = float32(math.Pow(float64(t), float64(1+4*late)))
		}
		w *= p.Root + (1-p.Root)*t*t*(3-2*t)
	}
	return w
}

// handleU is where along the length the thickness handle rides: the
// base, or the widest point of a part with a narrow root (whose base
// is too small to hold on to).
func (p SweptProfile) handleU() float32 {
	if p.rooted() {
		return min(p.Peak, 0.9)
	}
	return 0
}

// blades is the number of blades in the fan (at least 1).
func (p SweptProfile) blades() int {
	if p.Fan < 2 {
		return 1
	}
	return min(p.Fan, 9)
}

// bladeAngle is blade i's lean within the bend plane.
func (p SweptProfile) bladeAngle(i int) float32 {
	n := p.blades()
	if n < 2 {
		return 0
	}
	return p.Spread * (float32(i)/float32(n-1) - 0.5)
}

// handleAngle is the lean of the blade the sculpt handles sit on: the
// middle one, or for an even fan the one just past the middle.
func (p SweptProfile) handleAngle() float32 { return p.bladeAngle(p.blades() / 2) }

// lean rotates v about X by angle (within the bend plane).
func lean(v Vec3, angle float32) Vec3 {
	if angle == 0 {
		return v
	}
	c, s := float32(math.Cos(float64(angle))), float32(math.Sin(float64(angle)))
	return Vec3{X: v.X, Y: v.Y*c - v.Z*s, Z: v.Y*s + v.Z*c}
}

func (p SweptProfile) lengthScale() float32 {
	if p.Length <= 0 {
		return 1
	}
	return p.Length
}

func (p SweptProfile) girthScale() float32 {
	if p.Girth <= 0 {
		return 1
	}
	return p.Girth
}

// girthReach is the signed local Y, per unit of base radius, of the
// base section's far edge: where the thickness handle sits. A centred
// section puts it on the side away from the curl; a hung one on the
// hanging (trailing) edge.
func (p SweptProfile) girthReach() float32 {
	if p.Hang > 0 {
		return (p.Hang + 1) * p.Depth
	}
	return (p.Hang - 1) * p.Depth
}

// GirthHandle is the local-space position of the thickness handle for
// shape s: on the far edge of the section at handleU.
func (p SweptProfile) GirthHandle(s PartShape) Vec3 {
	length, curl, girth := s.DimsFor(p)
	u := p.handleU()
	pos, normal := arcPoint(length, curl, u)
	r := girth * p.width(u) * p.girthReach()
	return lean(Vec3{Y: pos.Y + normal.Y*r, Z: pos.Z + normal.Z*r}, p.handleAngle())
}

// GirthAt inverts GirthHandle: the base radius that puts the thickness
// handle of shape s at the local point (y, z) in the bend plane (zero
// once it is dragged past the arc).
func (p SweptProfile) GirthAt(s PartShape, y, z float32) float32 {
	length, curl, _ := s.DimsFor(p)
	u := p.handleU()
	pos, normal := arcPoint(length, curl, u)
	at := lean(Vec3{Y: y, Z: z}, -p.handleAngle())
	along := (at.Y-pos.Y)*normal.Y + (at.Z-pos.Z)*normal.Z
	r := along / (p.width(u) * p.girthReach())
	if r < 0 {
		return 0
	}
	return r
}

var (
	// ProfileHorn is a round cone.
	ProfileHorn = SweptProfile{Side: 1, Depth: 1, Taper: 1}
	// ProfileFin is a thin blade lying in the bend plane.
	ProfileFin = SweptProfile{Side: 0.18, Depth: 2.4, Taper: 0.6}
	// ProfileTail is a long round rod that keeps its thickness and
	// closes late.
	ProfileTail = SweptProfile{Side: 1, Depth: 1, Taper: 0.5, Length: 2.4, Girth: 1.5}
	// ProfileWing is a broad membrane hanging behind the arc, which is
	// its leading edge.
	ProfileWing = SweptProfile{Side: 0.07, Depth: 3, Taper: 0.4, Length: 2, Hang: 1}

	// ProfileEar is a thin rounded paddle on a narrower root.
	ProfileEar = SweptProfile{Side: 0.15, Depth: 1.5, Taper: 0.5, Root: 0.5, Peak: 0.45, Girth: 1.3}
	// ProfileAntenna is a thin rod ending in a small knob.
	ProfileAntenna = SweptProfile{Side: 1, Depth: 1, Taper: 0.2, Root: 0.25, Peak: 0.88, Length: 1.8, Girth: 0.5}
	// ProfileWhiskers is three thin rods fanned from one root.
	ProfileWhiskers = SweptProfile{Side: 1, Depth: 1, Taper: 1, Length: 1.4, Girth: 0.12, Fan: 3, Spread: 0.7}
	// ProfileClub is a long rod that swells into a knob near its end.
	ProfileClub = SweptProfile{Side: 1, Depth: 1, Taper: 0.2, Root: 0.22, Peak: 0.85, Length: 2.4, Girth: 2.4}
	// ProfilePlate is a flat diamond standing on a narrow root.
	ProfilePlate = SweptProfile{Side: 0.14, Depth: 2.2, Taper: 1, Root: 0.35, Peak: 0.4, Length: 0.9, Girth: 1.2}
	// ProfileCrest is five spines fanned from one root.
	ProfileCrest = SweptProfile{Side: 0.35, Depth: 1, Taper: 1, Girth: 0.7, Fan: 5, Spread: 1.5}
	// ProfileFeather is a long flat blade on a thin quill.
	ProfileFeather = SweptProfile{Side: 0.05, Depth: 1.3, Taper: 0.5, Root: 0.15, Peak: 0.35, Length: 2}
	// ProfilePlume is five feathers fanned from one root.
	ProfilePlume = SweptProfile{Side: 0.05, Depth: 1.3, Taper: 0.5, Root: 0.15, Peak: 0.35, Length: 2, Fan: 5, Spread: 1.2}
	// ProfileFlipper is a thick rounded paddle.
	ProfileFlipper = SweptProfile{Side: 0.22, Depth: 1.7, Taper: 0.5, Root: 0.55, Peak: 0.5, Length: 1.6, Girth: 1.2}
	// ProfileFluke is two blades forking from one root.
	ProfileFluke = SweptProfile{Side: 0.16, Depth: 2, Taper: 0.6, Length: 1.3, Fan: 2, Spread: 1.5}

	// Mouths. Each is the same neutral idea — one blunt rod, or two
	// blades hinged at the root — in different proportions.

	// ProfileSnout is a short thick rod with a rounded end.
	ProfileSnout = SweptProfile{Side: 1.15, Depth: 0.9, Taper: 0.35, Length: 0.8, Girth: 2}
	// ProfileBeak is two pointed cones, slightly flattened, hinged at
	// the root.
	ProfileBeak = SweptProfile{Side: 1, Depth: 0.55, Taper: 1, Length: 0.9, Girth: 1.3, Fan: 2, Spread: 0.35, Jaw: true}
	// ProfileBill is two broad flat rounded blades hinged at the root.
	ProfileBill = SweptProfile{Side: 1.7, Depth: 0.35, Taper: 0.4, Length: 1, Girth: 1.3, Fan: 2, Spread: 0.25, Jaw: true}
	// ProfileJaws is two long thick blades hinged at the root.
	ProfileJaws = SweptProfile{Side: 1.1, Depth: 0.5, Taper: 0.6, Length: 1.5, Girth: 1.6, Fan: 2, Spread: 0.5, Jaw: true}
	// ProfilePincers is two thin round spikes set wide apart.
	ProfilePincers = SweptProfile{Side: 1, Depth: 1, Taper: 1, Length: 0.9, Girth: 0.5, Fan: 2, Spread: 1.2, Jaw: true}
)

// Profiles lists every swept profile (for tests and tools).
var Profiles = []SweptProfile{
	ProfileHorn, ProfileFin, ProfileTail, ProfileWing,
	ProfileEar, ProfileAntenna, ProfileWhiskers, ProfileClub, ProfilePlate,
	ProfileCrest, ProfileFeather, ProfilePlume, ProfileFlipper, ProfileFluke,
	ProfileSnout, ProfileBeak, ProfileBill, ProfileJaws, ProfilePincers,
}

// sweptBaseRings is how many rings round off a part's buried base.
const sweptBaseRings = 3

// BuildSweptMesh builds the part: for each blade of the fan, `rings`
// cross-sections of `segmentsAround` vertices each along the arc,
// closed by a single tip vertex. The base is sunk a little below the
// origin so it stays buried in a curved body surface, and rounded off, so
// that where the body is slimmer than the part it reads as a joint.
func BuildSweptMesh(s PartShape, p SweptProfile, rings, segmentsAround int) Mesh {
	if rings < 2 {
		rings = 2
	}
	if segmentsAround < 3 {
		segmentsAround = 3
	}
	length, curl, girth := s.DimsFor(p)
	blades := p.blades()
	perBlade := (rings+1+sweptBaseRings)*segmentsAround + 2
	verts := make([]Vec3, 0, blades*perBlade)
	normals := make([]Vec3, 0, cap(verts))
	indices := make([]int32, 0, blades*((rings+sweptBaseRings)*segmentsAround*6+segmentsAround*6))
	for blade := 0; blade < blades; blade++ {
		angle := p.bladeAngle(blade)
		bladeCurl := p.bladeCurl(blade, curl)
		first := int32(len(verts))
		ring := func(pos, normal Vec3, radius float32) {
			for j := 0; j < segmentsAround; j++ {
				a := 2 * math.Pi * float64(j) / float64(segmentsAround)
				cs, sn := float32(math.Cos(a)), float32(math.Sin(a))
				sx, sy := radius*p.Side*cs, radius*p.Depth*(sn+p.Hang)
				verts = append(verts, lean(Vec3{
					X: pos.X + sx,
					Y: pos.Y + normal.Y*sy,
					Z: pos.Z + normal.Z*sy,
				}, angle))
				// Ellipse normal: the gradient of the implicit section.
				nx, ny := cs/p.Side, sn/p.Depth
				normals = append(normals, lean(normalise(Vec3{X: nx, Y: normal.Y * ny, Z: normal.Z * ny}), angle))
			}
		}
		// Buried skirt ring, then the rings along the arc (the last ring
		// stops short of the tip, which is a single shared vertex).
		ring(Vec3{Z: -girth * p.width(0) * 0.5}, Vec3{Y: 1}, girth*p.width(0))
		for i := 0; i < rings; i++ {
			u := float32(i) / float32(rings)
			pos, normal := arcPoint(length, bladeCurl, u)
			ring(pos, normal, girth*p.width(u))
		}
		tip := int32(len(verts))
		tipPos, tipNormal := arcPoint(length, bladeCurl, 1)
		verts = append(verts, lean(tipPos, angle))
		// Tip normal points along the tangent (perpendicular to the
		// in-plane normal, within the YZ plane).
		normals = append(normals, lean(Vec3{Y: -tipNormal.Z, Z: tipNormal.Y}, angle))

		for i := 0; i < rings; i++ {
			base0 := first + int32(i*segmentsAround)
			base1 := first + int32((i+1)*segmentsAround)
			for j := 0; j < segmentsAround; j++ {
				jn := int32((j + 1) % segmentsAround)
				a, b := base0+int32(j), base0+jn
				c, d := base1+int32(j), base1+jn
				indices = append(indices, a, c, d, a, d, b)
			}
		}
		last := first + int32(rings*segmentsAround)
		for j := 0; j < segmentsAround; j++ {
			jn := int32((j + 1) % segmentsAround)
			indices = append(indices, last+int32(j), tip, last+jn)
		}

		// The rounded base, stepping back and in from the skirt ring.
		skirt := girth * p.width(0)
		prev := first
		for k := 1; k <= sweptBaseRings; k++ {
			a := math.Pi / 2 * float64(k) / float64(sweptBaseRings+1)
			in, back := float32(math.Cos(a)), float32(math.Sin(a))
			next := int32(len(verts))
			ring(Vec3{Z: -skirt * (0.5 + 0.8*back)}, Vec3{Y: 1}, skirt*in)
			for j := int(next); j < len(verts); j++ {
				n := normals[j]
				normals[j] = normalise(add(Vec3{X: n.X * in, Y: n.Y * in, Z: n.Z * in}, lean(Vec3{Z: -back}, angle)))
			}
			appendRingQuads(&indices, next, prev, segmentsAround)
			prev = next
		}
		base := int32(len(verts))
		verts = append(verts, lean(Vec3{Z: -skirt * 1.3}, angle))
		normals = append(normals, lean(Vec3{Z: -1}, angle))
		for j := 0; j < segmentsAround; j++ {
			jn := int32((j + 1) % segmentsAround)
			indices = append(indices, base, prev+int32(j), prev+jn)
		}
	}
	return Mesh{Verts: verts, Normals: normals, Indices: indices}
}
