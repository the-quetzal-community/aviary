package internal

import (
	"graphics.gd/classdb/GeometryInstance3D"
	"graphics.gd/classdb/Light3D"
	"graphics.gd/classdb/MeshInstance3D"
	"graphics.gd/classdb/Node"
	"graphics.gd/classdb/OmniLight3D"
	"graphics.gd/classdb/StandardMaterial3D"
	"graphics.gd/variant/Color"
	"graphics.gd/variant/Float"
	"graphics.gd/variant/Object"
	"graphics.gd/variant/Vector3"
)

// How the critter editor lights the critter being made: a stage of its own
// on top of the world's sun, so the shape and the skin read from any side.
// It is only how this player sees the editor — nothing here is recorded or
// shared — and it is hidden with the editor's node, so no other view has it.

// stageLight is one small lamp around the plinth.
type stageLight struct {
	at     Vector3.XYZ
	colour Color.RGBA
	energy Float.X
	reach  float64
}

// stageLights: a warm key above the critter's front and a cool rim behind
// it on the other side, which draws its outline against the sky.
var stageLights = []stageLight{
	{at: Vector3.New(1.9, 1.9, 2.4), colour: Color.RGBA{R: 1, G: 0.86, B: 0.68, A: 1}, energy: 1.6, reach: 6},
	{at: Vector3.New(-2.1, 1.7, -2.2), colour: Color.RGBA{R: 0.70, G: 0.84, B: 1, A: 1}, energy: 2.2, reach: 6},
}

// lightStage adds the stage's lamps. They cast no shadows: the sun already
// throws one, and a second would only muddle where the critter stands.
func (ce *CritterEditor) lightStage() {
	for _, l := range stageLights {
		lamp := OmniLight3D.New()
		Light3D.Advanced(lamp.AsLight3D()).SetParam(Light3D.ParamRange, l.reach)
		lamp.AsLight3D().SetLightColor(l.colour).SetLightEnergy(l.energy).SetShadowEnabled(false)
		lamp.AsNode3D().SetPosition(l.at)
		ce.AsNode3D().AsNode().AddChild(lamp.AsNode())
	}
}

// dressPlinth darkens the plate the critter stands on. It ships near white,
// which outshone whatever stood on it. It is the lowest thing in the editor,
// so it casts no shadow either: all it could shade was itself, in bands.
func dressPlinth(node Node.Instance) {
	if mi, ok := Object.As[MeshInstance3D.Instance](node); ok {
		mat := StandardMaterial3D.New()
		mat.AsBaseMaterial3D().SetAlbedoColor(Color.RGBA{R: 0.36, G: 0.35, B: 0.34, A: 1}).SetRoughness(0.95)
		mi.AsGeometryInstance3D().
			SetMaterialOverride(mat.AsMaterial()).
			SetCastShadow(GeometryInstance3D.ShadowCastingSettingOff)
	}
	for _, child := range node.GetChildren() {
		dressPlinth(child)
	}
}
