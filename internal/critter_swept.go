package internal

import (
	"math/rand/v2"

	"graphics.gd/classdb/ArrayMesh"
	"graphics.gd/classdb/BoxShape3D"
	"graphics.gd/classdb/CollisionShape3D"
	"graphics.gd/classdb/MeshInstance3D"
	"graphics.gd/classdb/Node3D"
	"graphics.gd/classdb/ShaderMaterial"
	"graphics.gd/classdb/StaticBody3D"
	"graphics.gd/variant/Angle"
	"graphics.gd/variant/Color"
	"graphics.gd/variant/Euler"
	"graphics.gd/variant/Vector3"

	"the.quetzal.community/aviary/internal/critter"
)

// Parametric critter parts (sweptKinds below): each a
// section swept along an arc (critter.BuildSweptMesh) that the player sculpts with handles in
// the editor (editor_critter_shape.go). They start as neutral primitives —
// a plain cone, blade, rod, paddle, fan — and take the body's skin
// colours; what they become is the player's doing.
const (
	BuiltinHornDesign = "procedural://critter/horn"
	BuiltinFinDesign  = "procedural://critter/fin"
	BuiltinTailDesign = "procedural://critter/tail"
	BuiltinWingDesign = "procedural://critter/wing"
)

// sweptKind is one parametric part the explorer offers: its design
// sentinel, the tab its tile sits in, the profile it sweeps, and whether
// it wears the body's first skin colour (parts that read as a
// continuation of the body) rather than the second.
type sweptKind struct {
	design     string
	tab        string
	profile    critter.SweptProfile
	bodyColour bool
	// skin is how a bodyColour part wears the body's relief.
	skin partSkin
}

// partSkin says how much of the body's scales and wrinkles a part takes
// and how many times finer they are on it. Every part but the thin ones
// takes them all.
type partSkin struct {
	scales, wrinkles, fineness float64
}

var (
	skinFace  = partSkin{scales: 1, wrinkles: 1, fineness: 1.9}      // as fine as the face it sits on
	skinLimb  = partSkin{scales: 1, wrinkles: 1, fineness: 1.4}      // tails and clubs
	skinBlade = partSkin{scales: 0.5, wrinkles: 0.5, fineness: 1.6}  // flippers and flukes
	skinEar   = partSkin{scales: 0.2, wrinkles: 0.05, fineness: 1.9} // all but bare
)

// sweptKinds is every parametric part, in tile order. The design strings
// are wire format: never rename one.
var sweptKinds = []sweptKind{
	{"procedural://critter/snout", "muzzles", critter.ProfileSnout, true, skinFace},
	{"procedural://critter/beak", "muzzles", critter.ProfileBeak, false, partSkin{}},
	{"procedural://critter/bill", "muzzles", critter.ProfileBill, false, partSkin{}},
	{"procedural://critter/jaws", "muzzles", critter.ProfileJaws, true, skinFace},
	{"procedural://critter/pincers", "muzzles", critter.ProfilePincers, false, partSkin{}},

	{"procedural://critter/ear", "sensory", critter.ProfileEar, true, skinEar},
	{"procedural://critter/antenna", "sensory", critter.ProfileAntenna, false, partSkin{}},
	{"procedural://critter/whiskers", "sensory", critter.ProfileWhiskers, false, partSkin{}},

	{BuiltinHornDesign, "antlers", critter.ProfileHorn, false, partSkin{}},
	{BuiltinTailDesign, "antlers", critter.ProfileTail, true, skinLimb},
	{"procedural://critter/club", "antlers", critter.ProfileClub, true, skinLimb},
	{"procedural://critter/plate", "antlers", critter.ProfilePlate, false, partSkin{}},
	{"procedural://critter/crest", "antlers", critter.ProfileCrest, false, partSkin{}},

	{BuiltinFinDesign, "gliders", critter.ProfileFin, false, partSkin{}},
	{BuiltinWingDesign, "gliders", critter.ProfileWing, false, partSkin{}},
	{"procedural://critter/feather", "gliders", critter.ProfileFeather, false, partSkin{}},
	{"procedural://critter/plume", "gliders", critter.ProfilePlume, false, partSkin{}},
	{"procedural://critter/flipper", "gliders", critter.ProfileFlipper, true, skinBlade},
	{"procedural://critter/fluke", "gliders", critter.ProfileFluke, true, skinBlade},
}

func sweptKindFor(design string) (sweptKind, bool) {
	for _, kind := range sweptKinds {
		if kind.design == design {
			return kind, true
		}
	}
	return sweptKind{}, false
}

// sweptTiles is the explorer tiles for the parametric parts of one tab,
// each a render of its neutral primitive.
func sweptTiles(tab string) []BuiltinDesign {
	var tiles []BuiltinDesign
	for _, kind := range sweptKinds {
		if kind.tab == tab {
			tiles = append(tiles, BuiltinDesign{
				Resource: kind.design,
				Render:   func() Node3D.Instance { return sweptIconSubject(kind.design) },
			})
		}
	}
	return tiles
}

// shapeToWire / shapeFromWire carry a PartShape in Change.Mirror (a slot
// critter parts never used, zero in every older record — which decodes
// to the neutral shape).
func shapeToWire(s critter.PartShape) Vector3.XYZ {
	return Vector3.New(s.Length, s.Curl, s.Girth)
}

func shapeFromWire(v Vector3.XYZ) critter.PartShape {
	return critter.PartShape{Length: float32(v.X), Curl: float32(v.Y), Girth: float32(v.Z)}.Clamped()
}

// sweptPart is one placed parametric part.
type sweptPart struct {
	node     Node3D.Instance
	mesh     ArrayMesh.Instance
	box      BoxShape3D.Instance
	collider CollisionShape3D.Instance
	material ShaderMaterial.Instance
	profile  critter.SweptProfile
	shape    critter.PartShape
	colour   Color.RGBA // what the material shows now
	tint     Color.RGBA
	tinted   bool
	// bodyColour makes the part wear the skin's first colour, not the
	// second.
	bodyColour bool
	skin       partSkin

	// Mouths move on their own now and then, on the same twitch / chew
	// / yawn schedule as an imported muzzle's jaw (jawState): a hinged
	// pair opens at the root, a snout lifts in a sniff. gape is the
	// openness the mesh currently shows; clock is the part's own idle
	// time.
	view  MeshInstance3D.Instance
	jaw   *jawState
	clock float32
	gape  float32
}

const (
	// sweptJawGape is how far (radians) a hinged mouth's two halves
	// part at full openness, on top of their resting spread.
	sweptJawGape = float32(0.6)
	// sweptSniffLift is how far a snout tips up at full openness.
	sweptSniffLift = float32(0.22)
)

func newSweptPart(kind sweptKind) *sweptPart {
	profile := kind.profile
	p := &sweptPart{
		bodyColour: kind.bodyColour,
		skin:       kind.skin,
		node:       Node3D.New(),
		mesh:       ArrayMesh.New(),
		box:        BoxShape3D.New(),
		collider:   CollisionShape3D.New(),
		material:   newSkinMaterial(),
		profile:    profile,
	}
	// Parts are built at half the size they are worn (CritterBody's
	// partScale); their skin's grain is measured on the critter.
	p.material.SetShaderParameter("rest_scale", 2.0)
	p.material.SetShaderParameter("gloss", 0.45)
	if kind.bodyColour {
		p.material.SetShaderParameter("fineness", kind.skin.fineness)
	}
	p.paint(Color.RGBA{R: 1, G: 1, B: 1, A: 1})
	mi := MeshInstance3D.New()
	mi.SetMesh(p.mesh.AsMesh())
	// The node holds the material, not the surface: every reshape clears
	// the surface, and a surface holding the engine's only reference
	// would free the material with it (a Go handle is not a refcount).
	mi.AsGeometryInstance3D().SetMaterialOverride(p.material.AsMaterial())
	p.node.AsNode().AddChild(mi.AsNode())
	p.view = mi
	if kind.tab == "muzzles" {
		// Its own generator, so a pair of mouths doesn't move in unison.
		rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
		p.jaw = &jawState{rng: rng, nextEventAt: 1 + rng.Float32()*4}
	}
	// A box around the mesh makes the part selectable; it is resized
	// with every reshape.
	body := StaticBody3D.New()
	p.collider.SetShape(p.box.AsShape3D())
	body.AsNode().AddChild(p.collider.AsNode())
	p.node.AsNode().AddChild(body.AsNode())
	p.SetShape(critter.PartShape{})
	return p
}

func (p *sweptPart) Node() Node3D.Instance { return p.node }

// Process moves a mouth; every other swept part is still.
func (p *sweptPart) Process(delta float32) {
	if p.jaw == nil {
		return
	}
	p.clock += delta
	open := p.jaw.openness(p.clock)
	if open == p.gape {
		return
	}
	p.gape = open
	if p.profile.Jaw {
		p.build(false) // the halves part at the hinge
		return
	}
	p.view.AsNode3D().SetRotation(Euler.Radians{X: Angle.Radians(-open * sweptSniffLift)})
}

func (p *sweptPart) Shape() critter.PartShape { return p.shape }

// SetShape rebuilds the mesh and its selection box for a new shape.
func (p *sweptPart) SetShape(shape critter.PartShape) {
	p.shape = shape.Clamped()
	p.build(true)
}

// build uploads the mesh for the current shape and gape. The selection
// box follows the shape only (resize), not the passing motion.
func (p *sweptPart) build(resize bool) {
	// A fan spends its triangles across its blades.
	rings, around := 24, 20
	if p.profile.Fan > 1 {
		rings, around = 14, 12
	}
	profile := p.profile
	if profile.Jaw {
		profile.Spread += p.gape * sweptJawGape
	}
	m := critter.BuildSweptMesh(p.shape, profile, rings, around)
	UploadCritterMesh(p.mesh, m)
	if len(m.Verts) == 0 || !resize {
		return
	}
	lo, hi := m.Verts[0], m.Verts[0]
	for _, v := range m.Verts {
		lo = critter.Vec3{X: min(lo.X, v.X), Y: min(lo.Y, v.Y), Z: min(lo.Z, v.Z)}
		hi = critter.Vec3{X: max(hi.X, v.X), Y: max(hi.Y, v.Y), Z: max(hi.Z, v.Z)}
	}
	p.box.SetSize(Vector3.New(hi.X-lo.X, hi.Y-lo.Y, hi.Z-lo.Z))
	p.collider.AsNode3D().SetPosition(Vector3.New((lo.X+hi.X)/2, (lo.Y+hi.Y)/2, (lo.Z+hi.Z)/2))
}

// SetSkinColours implements skinFollower: horns, fins and wings wear
// the body's second colour, a tail the first.
func (p *sweptPart) SetSkinColours(primary, secondary Color.RGBA) {
	if p.bodyColour {
		secondary = primary
	}
	if p.tinted {
		secondary = p.tint
	}
	p.paint(secondary)
}

// paint colours the part.
func (p *sweptPart) paint(colour Color.RGBA) {
	p.colour = colour
	p.material.SetShaderParameter("primary", colour)
}

// SetSkinRelief implements reliefFollower: a part that reads as more of
// the body — a tail, an ear, a snout — has the body's skin. Horns, beaks
// and fins stay smooth.
func (p *sweptPart) SetSkinRelief(c *critter.Critter) {
	if p.bodyColour {
		setSkinRelief(p.material, c, p.skin.scales, p.skin.wrinkles)
	}
}

// SetTint implements tintable: the part's own colour, overriding the
// skin's second colour while on.
func (p *sweptPart) SetTint(colour Color.RGBA, on bool) {
	p.tint, p.tinted = Color.RGBA{R: colour.R, G: colour.G, B: colour.B, A: 1}, on
	if on {
		p.paint(p.tint)
	}
}
