package internal

import (
	"graphics.gd/classdb/BaseMaterial3D"
	"graphics.gd/classdb/Material"
	"graphics.gd/classdb/MeshInstance3D"
	"graphics.gd/classdb/Node"
	"graphics.gd/classdb/Resource"
	"graphics.gd/classdb/Shader"
	"graphics.gd/classdb/ShaderMaterial"
	"graphics.gd/variant/Color"
	"graphics.gd/variant/Object"
)

// selectionMaterialName marks the surface override Select makes for a
// surface that had none: a stand-in that exists only to carry the
// outline, and is removed with it.
const selectionMaterialName = "aviary:selection"

func isSelectionMaterial(m Material.Instance) bool {
	return m.AsResource().ResourceName() == selectionMaterialName
}

// Select creates a highlight around the given node to indicate selection.
func Select(node Node.Instance, selected bool) {
	instance, ok := Object.As[MeshInstance3D.Instance](node)
	if ok {
		mesh := instance.Mesh()
		for i := range mesh.GetSurfaceCount() {
			if selected {
				// Pick the material we'll wrap with the outline pass.
				// Library parts set per-surface materials on the
				// mesh; procedural parts (eyes, …) typically only
				// set a MaterialOverride on the MeshInstance3D. Fall
				// back to the override when the surface itself has
				// no material, and skip the outline entirely when
				// neither exists — Resource.Duplicate on a Nil
				// reference panics ("invalid reference").
				source := mesh.SurfaceGetMaterial(i)
				if source == Material.Nil {
					source = instance.AsGeometryInstance3D().MaterialOverride()
				}
				if source == Material.Nil {
					continue
				}
				outline := LoadSync[Shader.Instance]("res://shader/outline.gdshader")
				shader := ShaderMaterial.New()
				shader.SetShader(outline)
				shader.SetShaderParameter("outline_width", 1.05)
				shader.SetShaderParameter("outline_color", Color.X11.White)
				if mat, ok := Object.As[BaseMaterial3D.Instance](source); ok {
					shader.SetShaderParameter("texture_albedo", mat.AsBaseMaterial3D().AlbedoTexture())
					shader.SetShaderParameter("has_texture", true)
				}
				// A surface that already wears its own per-instance
				// material (a painted critter part, critter_tint.go)
				// keeps it: the outline rides that material instead of
				// replacing it with a copy of the unpainted one.
				if own := instance.GetSurfaceOverrideMaterial(i); own != Material.Nil && !isSelectionMaterial(own) {
					own.SetNextPass(shader.AsMaterial())
					continue
				}
				mat := Resource.Duplicate(source)
				mat.AsResource().SetResourceName(selectionMaterialName)
				mat.SetNextPass(shader.AsMaterial())
				instance.SetSurfaceOverrideMaterial(i, mat)
			} else if own := instance.GetSurfaceOverrideMaterial(i); own != Material.Nil {
				// Only the outline goes; a material the surface had
				// of its own stays.
				if isSelectionMaterial(own) {
					instance.SetSurfaceOverrideMaterial(i, Material.Nil)
				} else {
					own.SetNextPass(Material.Nil)
				}
			}
		}
	}
	for _, child := range node.GetChildren() {
		Select(child, selected)
	}
}
