package internal

import (
	"graphics.gd/classdb/ArrayMesh"
	"graphics.gd/classdb/BoxShape3D"
	"graphics.gd/classdb/CollisionShape3D"
	"graphics.gd/classdb/MeshInstance3D"
	"graphics.gd/classdb/Node3D"
	"graphics.gd/classdb/StandardMaterial3D"
	"graphics.gd/classdb/StaticBody3D"
	"graphics.gd/variant/Color"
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
}

// sweptKinds is every parametric part, in tile order. The design strings
// are wire format: never rename one.
var sweptKinds = []sweptKind{
	{"procedural://critter/snout", "muzzles", critter.ProfileSnout, true},
	{"procedural://critter/beak", "muzzles", critter.ProfileBeak, false},
	{"procedural://critter/bill", "muzzles", critter.ProfileBill, false},
	{"procedural://critter/jaws", "muzzles", critter.ProfileJaws, true},
	{"procedural://critter/pincers", "muzzles", critter.ProfilePincers, false},

	{"procedural://critter/ear", "sensory", critter.ProfileEar, true},
	{"procedural://critter/antenna", "sensory", critter.ProfileAntenna, false},
	{"procedural://critter/whiskers", "sensory", critter.ProfileWhiskers, false},

	{BuiltinHornDesign, "antlers", critter.ProfileHorn, false},
	{BuiltinTailDesign, "antlers", critter.ProfileTail, true},
	{"procedural://critter/club", "antlers", critter.ProfileClub, true},
	{"procedural://critter/plate", "antlers", critter.ProfilePlate, false},
	{"procedural://critter/crest", "antlers", critter.ProfileCrest, false},

	{BuiltinFinDesign, "gliders", critter.ProfileFin, false},
	{BuiltinWingDesign, "gliders", critter.ProfileWing, false},
	{"procedural://critter/feather", "gliders", critter.ProfileFeather, false},
	{"procedural://critter/plume", "gliders", critter.ProfilePlume, false},
	{"procedural://critter/flipper", "gliders", critter.ProfileFlipper, true},
	{"procedural://critter/fluke", "gliders", critter.ProfileFluke, true},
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
	material StandardMaterial3D.Instance
	profile  critter.SweptProfile
	shape    critter.PartShape
	tint     Color.RGBA
	tinted   bool
	// bodyColour makes the part wear the skin's first colour, not the
	// second.
	bodyColour bool
}

func newSweptPart(kind sweptKind) *sweptPart {
	profile := kind.profile
	p := &sweptPart{
		bodyColour: kind.bodyColour,
		node:       Node3D.New(),
		mesh:       ArrayMesh.New(),
		box:        BoxShape3D.New(),
		collider:   CollisionShape3D.New(),
		material:   StandardMaterial3D.New(),
		profile:    profile,
	}
	p.material.AsBaseMaterial3D().SetRoughness(0.6)
	mi := MeshInstance3D.New()
	mi.SetMesh(p.mesh.AsMesh())
	// The node holds the material, not the surface: every reshape clears
	// the surface, and a surface holding the engine's only reference
	// would free the material with it (a Go handle is not a refcount).
	mi.AsGeometryInstance3D().SetMaterialOverride(p.material.AsMaterial())
	p.node.AsNode().AddChild(mi.AsNode())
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

// Process: a swept part has no idle animation of its own.
func (p *sweptPart) Process(delta float32) {}

func (p *sweptPart) Shape() critter.PartShape { return p.shape }

// SetShape rebuilds the mesh and its selection box for a new shape.
func (p *sweptPart) SetShape(shape critter.PartShape) {
	p.shape = shape.Clamped()
	// A fan spends its triangles across its blades.
	rings, around := 12, 10
	if p.profile.Fan > 1 {
		rings, around = 8, 8
	}
	m := critter.BuildSweptMesh(p.shape, p.profile, rings, around)
	UploadCritterMesh(p.mesh, m)
	if len(m.Verts) == 0 {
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
	p.material.AsBaseMaterial3D().SetAlbedoColor(secondary)
}

// SetTint implements tintable: the part's own colour, overriding the
// skin's second colour while on.
func (p *sweptPart) SetTint(colour Color.RGBA, on bool) {
	p.tint, p.tinted = Color.RGBA{R: colour.R, G: colour.G, B: colour.B, A: 1}, on
	if on {
		p.material.AsBaseMaterial3D().SetAlbedoColor(p.tint)
	}
}
