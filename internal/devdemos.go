package internal

import (
	"fmt"
	"slices"
	"time"

	"graphics.gd/classdb/Input"
	"graphics.gd/classdb/InputEventMouseButton"
	"graphics.gd/classdb/InputEventMouseMotion"
	"graphics.gd/classdb/Material"
	"graphics.gd/classdb/MeshInstance3D"
	"graphics.gd/classdb/Node"
	"graphics.gd/classdb/Node3D"
	"graphics.gd/classdb/RenderingServer"
	"graphics.gd/classdb/Viewport"
	"graphics.gd/variant/Angle"
	"graphics.gd/variant/Euler"
	"graphics.gd/variant/Float"
	"graphics.gd/variant/Object"
	"graphics.gd/variant/Transform3D"
	"graphics.gd/variant/Vector2"
	"graphics.gd/variant/Vector3"

	"the.quetzal.community/aviary/internal/critter"
	"the.quetzal.community/aviary/internal/musical"
)

// Every scripted dev scenario (AVIARY_DEMO) is registered here; see devshot.go
// for the harness and tools/devshot.sh for the runner. Each builds a fresh list
// of steps (so a scenario's closures hold their own state) and runs once the
// world has finished loading, in a scratch profile with an empty world. Adding
// one is a function plus a line in this table, and a line in tools/devshot.sh.
//
// Scenarios drive the same calls the editors make (publishChange + RecordChange,
// commitSculpt, Undo/Redo) and assert on what the world did with them — the
// in-engine counterpart of internal/nettest's record-level mutation gate.
var devDemos = map[string]func() []devStep{
	"boot":     demoBoot,
	"editors":  demoEditors,
	"scenery":  demoScenery,
	"terrain":  demoTerrain,
	"critter":  demoCritter,
	"portrait": demoPortrait,
	"framing":  demoFraming,
	"opening":  demoOpening,
	"skin":     demoSkin,
	"pull":     demoPull,
}

// devDemoDesign is the library model the scenery scenario places: a plain Kenney
// bench, small and without animation, so it measures placement and nothing else.
const devDemoDesign = "res://library/kenney/benches/furniture_bench.glb"

// demoBoot checks a fresh offline world came up whole: every editor wired, the
// shared space recording, and the starting tile revealed.
func demoBoot() []devStep {
	return []devStep{
		do(func(s *devShot, w *Client) {
			s.check(w.finishedLoading, "world not marked loaded")
			s.check(w.recording(), "musical space not connected (offline solo must still record)")
			for name, editor := range w.editors {
				s.check(editor != nil, "editor %s missing", name)
			}
			s.check(w.TerrainEditor.tileRevealedAt(Vector3.Zero), "origin tile not revealed")
			s.logf("world up: editing=%v author=%v", w.Editing, w.id)
		}),
		snap("world"),
	}
}

// demoEditors switches through every editor, as the editor switcher does, and
// checks each one takes over without error.
func demoEditors() []devStep {
	subjects := []struct {
		name    string
		subject Subject
	}{
		{"scenery", Editing.Scenery},
		{"terrain", Editing.Terrain},
		{"foliage", Editing.Foliage},
		{"mineral", Editing.Mineral},
		{"shelter", Editing.Shelter},
		{"vehicle", Editing.Vehicle},
		{"citizen", Editing.Citizen},
		{"critter", Editing.Critter},
		{"coaster", Editing.Coaster},
	}
	var steps []devStep
	for _, e := range subjects {
		steps = append(steps,
			do(func(s *devShot, w *Client) { w.StartEditing(e.subject) }),
			waitFrames(5),
			do(func(s *devShot, w *Client) {
				if s.check(w.Editing == e.subject, "switched to %s but editing=%v", e.name, w.Editing) {
					s.logf("%s editor active", e.name)
				}
			}),
			snap(e.name),
		)
	}
	return append(steps, do(func(s *devShot, w *Client) { w.StartEditing(Editing.Scenery) }))
}

// demoScenery places a library model through the same Change + undo record the
// scenery editor commits, then undoes and redoes it: the entity must appear,
// vanish and come back, at the placed position.
func demoScenery() []devStep {
	var (
		entity musical.Entity
		at     Vector3.XYZ
	)
	placed := func(w *Client) bool {
		_, ok := w.entity_to_object[entity].Instance()
		return ok
	}
	return []devStep{
		do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Scenery)
			at = devDemoGroundAhead(w, 4)
			entity = w.NextEntity()
			placement := musical.Change{
				Author: w.localAuthor(),
				Entity: entity,
				Design: w.MusicalDesign(devDemoDesign),
				Offset: at,
				Commit: true,
			}
			s.check(w.publishChange(placement) == nil, "publishChange failed")
			w.RecordChange(placement, musical.Change{Author: placement.Author, Entity: entity, Remove: true})
		}),
		until("placed", placed),
		do(func(s *devShot, w *Client) {
			node, _ := w.entity_to_object[entity].Instance()
			s.check(node.AsNode().IsInsideTree(), "placed node not in the tree")
			got := node.Position()
			s.check(Vector3.Distance(got, at) < 0.01, "placed at %v, want %v", got, at)
		}),
		snap("placed"),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo") }),
		until("undo removed it", func(w *Client) bool { return !placed(w) }),
		do(func(s *devShot, w *Client) { s.check(w.Redo(), "nothing to redo") }),
		until("redo restored it", placed),
	}
}

// demoTerrain raises the ground with the single-shot raise brush's Sculpt, then
// undoes and redoes it, measuring HeightAt at the brush centre each time.
func demoTerrain() []devStep {
	const amount = 2
	var (
		at     Vector3.XYZ
		before Float.X
	)
	height := func(w *Client) Float.X { return w.TerrainEditor.HeightAt(at) }
	return []devStep{
		do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Terrain)
			at = Vector3.New(-3, 0, -3)
			before = height(w)
			s.check(w.commitSculpt(musical.Sculpt{
				Author: w.localAuthor(),
				Target: Vector3.New(at.X, before, at.Z),
				Radius: 3,
				Amount: amount,
				Commit: true,
			}) == nil, "commitSculpt failed")
		}),
		until("raised", func(w *Client) bool { return height(w) > before+amount/4 }),
		do(func(s *devShot, w *Client) { s.logf("height %.2f -> %.2f", float64(before), float64(height(w))) }),
		snap("raised"),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo") }),
		until("undo flattened it", func(w *Client) bool { return Float.Abs(height(w)-before) < 0.01 }),
		do(func(s *devShot, w *Client) { s.check(w.Redo(), "nothing to redo") }),
		until("redo raised it again", func(w *Client) bool { return height(w) > before+amount/4 }),
	}
}

// demoCritter colours the critter through the material sliders, places a
// mirrored pair of parametric horns, a fin, a tail and a pair of wings, sculpts the horns (the twin must
// follow), and removes the fin — every step through the editor's own calls, so
// each one is a recorded, replicated mutation.
func demoCritter() []devStep {
	var horns, fins []Node3D.ID
	swept := func(w *Client, design string) []Node3D.ID {
		var ids []Node3D.ID
		for id, uri := range w.CritterEditor.partURIs {
			if _, ok := w.CritterEditor.animatedParts[id].(*sweptPart); ok && uri == design {
				ids = append(ids, id)
			}
		}
		return ids
	}
	sculpted := critter.PartShape{Length: 0.6, Curl: 1.6, Girth: 0.3}
	var (
		footZ       float32
		head        critter.Bone
		libraryPart Node3D.ID
	)
	return []devStep{
		do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Critter)
			ce := w.CritterEditor
			for tab, value := range map[string]float64{
				"editing/hue": 0.08, "editing/sat": 0.7, "editing/shade": 0.1,
				"editing/pattern": 1, "editing/hue2": 0.6, "editing/sat2": 0.5, "editing/belly": 0.5,
			} {
				ce.SliderHandle(ModeMaterial, tab, value, true)
			}
		}),
		until("skin weights landed", func(w *Client) bool {
			c := w.CritterEditor.body.critter
			return c != nil && c.Weight("skin/pattern") == 1 && c.Weight("skin/belly") == 0.5
		}),
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			primary, _ := skinColours(ce.body.critter)
			s.check(primary.R > primary.B, "skin primary not warm: %v", primary)
			var pair []musical.Change
			for _, x := range []Float.X{0.15, -0.15} {
				placed, ok := ce.place(ce.body.ClosestAnchor(Vector3.New(x, 0.8, 1.15)), BuiltinHornDesign)
				s.check(ok, "horn not placed")
				pair = append(pair, placed)
			}
			ce.recordPlacements(pair...)
			ce.place(ce.body.ClosestAnchor(Vector3.New(0, 0.7, 0)), BuiltinFinDesign)
			ce.place(ce.body.ClosestAnchor(Vector3.New(0, 0.4, -1.3)), BuiltinTailDesign)
			for _, x := range []Float.X{0.5, -0.5} {
				ce.place(ce.body.ClosestAnchor(Vector3.New(x, 0.5, 0.4)), BuiltinWingDesign)
			}
		}),
		until("horns and fin attached", func(w *Client) bool {
			horns, fins = swept(w, BuiltinHornDesign), swept(w, BuiltinFinDesign)
			return len(horns) == 2 && len(fins) == 1
		}),
		until("tail and wings attached", func(w *Client) bool {
			return len(swept(w, BuiltinTailDesign)) == 1 && len(swept(w, BuiltinWingDesign)) == 2
		}),
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			primary, secondary := skinColours(ce.body.critter)
			tail := ce.animatedParts[swept(w, BuiltinTailDesign)[0]].(*sweptPart)
			wing := ce.animatedParts[swept(w, BuiltinWingDesign)[0]].(*sweptPart)
			s.check(tail.colour == primary, "tail does not wear the body colour")
			s.check(wing.colour == secondary, "wing does not wear the second colour")
			_, ok := ce.mirrorTwin(swept(w, BuiltinWingDesign)[0])
			s.check(ok, "wing has no mirror twin")
		}),
		snap("placed"),
		do(func(s *devShot, w *Client) {
			twin, ok := w.CritterEditor.mirrorTwin(horns[0])
			s.check(ok && twin == horns[1], "horn has no mirror twin")
			w.CritterEditor.publishShape(horns[0], sculpted, true)
		}),
		until("both horns took the shape", func(w *Client) bool {
			for _, id := range horns {
				if part := w.CritterEditor.animatedParts[id].(*sweptPart); part.shape != sculpted {
					return false
				}
			}
			return true
		}),
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			s.check(ce.body.partAnchors[horns[1]].Shape == sculpted, "twin anchor lost its shape")
			s.check(w.publishChange(musical.Change{
				Entity: ce.partToEntity[fins[0]], Editor: "critter", Remove: true, Commit: true,
			}) == nil, "publishChange failed")
		}),
		until("fin removed", func(w *Client) bool { return len(swept(w, BuiltinFinDesign)) == 0 }),
		// Reshape the body after colouring it: the skin must survive the
		// surface being rebuilt.
		do(func(s *devShot, w *Client) {
			s.check(w.publishSculpt(musical.Sculpt{Editor: "critter", Slider: "bone/2/r", Amount: 0.55, Commit: true}) == nil, "publishSculpt failed")
		}),
		until("body reshaped", func(w *Client) bool {
			b, _ := w.CritterEditor.body.critter.BoneAt(2)
			return b.Radius > 0.5
		}),
		waitFrames(3),
		snap("sculpted"),

		// Undo/redo, through the editor's own recording paths.
		// A mirrored pair placed by one click is one step.
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (horn pair)") }),
		until("undo removed both horns", func(w *Client) bool { return len(swept(w, BuiltinHornDesign)) == 0 }),
		do(func(s *devShot, w *Client) { s.check(w.Redo(), "nothing to redo (horn pair)") }),
		until("redo restored both horns", func(w *Client) bool { return len(swept(w, BuiltinHornDesign)) == 2 }),
		// A skin slider.
		do(func(s *devShot, w *Client) { w.CritterEditor.SliderHandle(ModeMaterial, "editing/hue", 0.5, true) }),
		until("hue changed", func(w *Client) bool { return w.CritterEditor.body.critter.Weight("skin/hue") == 0.5 }),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (hue)") }),
		until("undo restored the hue", func(w *Client) bool { return w.CritterEditor.body.critter.Weight("skin/hue") == float32(0.08) }),
		// Relief is one more skin weight: it must land, reach the parts
		// made of the body's skin, and undo.
		do(func(s *devShot, w *Client) { w.CritterEditor.SliderHandle(ModeMaterial, "editing/scales", 0.75, true) }),
		until("scales raised", func(w *Client) bool { return w.CritterEditor.body.critter.Weight("skin/scales") == 0.75 }),
		do(func(s *devShot, w *Client) {
			tail := w.CritterEditor.animatedParts[swept(w, BuiltinTailDesign)[0]].(*sweptPart)
			wing := w.CritterEditor.animatedParts[swept(w, BuiltinWingDesign)[0]].(*sweptPart)
			s.check(tail.material.GetShaderParameter("scales") == any(0.75), "tail does not share the body's scales: %v", tail.material.GetShaderParameter("scales"))
			s.check(wing.material.GetShaderParameter("scales") != any(0.75), "wing grew scales")
			s.check(w.Undo(), "nothing to undo (scales)")
		}),
		until("undo smoothed the skin", func(w *Client) bool { return w.CritterEditor.body.critter.Weight("skin/scales") == 0 }),
		// A leg: grow, drag a joint, remove — then unwind all three.
		do(func(s *devShot, w *Client) { w.CritterEditor.emitLegGrow("leg/grow_at", Vector3.New(0.3, 0, 0.4)) }),
		until("leg grown", func(w *Client) bool { return w.CritterEditor.body.critter.LegCount() == 1 }),
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			footZ = ce.body.critter.LegsView()[0].Foot.Z
			ce.dragEmit("leg/0/foot/z", footZ+0.3)
			ce.flushDragEmits()
			ce.emitLegRemove(0)
		}),
		until("leg removed", func(w *Client) bool { return w.CritterEditor.body.critter.LegCount() == 0 }),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (leg removal)") }),
		until("undo regrew the dragged leg", func(w *Client) bool {
			legs := w.CritterEditor.body.critter.LegsView()
			return len(legs) == 1 && Float.Abs(Float.X(legs[0].Foot.Z-footZ-0.3)) < 1e-4
		}),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (joint drag)") }),
		until("undo put the foot back", func(w *Client) bool {
			legs := w.CritterEditor.body.critter.LegsView()
			return len(legs) == 1 && Float.Abs(Float.X(legs[0].Foot.Z-footZ)) < 1e-4
		}),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (leg grow)") }),
		until("undo removed the leg", func(w *Client) bool { return w.CritterEditor.body.critter.LegCount() == 0 }),
		// The spine: shrinking the head drops a bone; undo brings it back as it was.
		do(func(s *devShot, w *Client) {
			c := w.CritterEditor.body.critter
			head, _ = c.BoneAt(c.BoneCount() - 1)
			w.CritterEditor.emitSpineResize("bone/shrink/head")
		}),
		until("head bone dropped", func(w *Client) bool { return w.CritterEditor.body.critter.BoneCount() == 4 }),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (spine shrink)") }),
		until("undo restored the head bone", func(w *Client) bool {
			c := w.CritterEditor.body.critter
			b, ok := c.BoneAt(4)
			return ok && c.BoneCount() == 5 && b == head
		}),
		snap("undone"),
		// Painting parts: with a part selected the colour sliders paint it
		// (and its mirrored twin), not the body. A library model stands in
		// for a muzzle to cover the generic material tint.
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			_, ok := ce.place(ce.body.ClosestAnchor(Vector3.New(0, 0.2, 1.6)), devDemoDesign)
			s.check(ok, "library part not placed")
		}),
		until("library part attached", func(w *Client) bool {
			for id, uri := range w.CritterEditor.partURIs {
				if uri == devDemoDesign {
					libraryPart = id
					return true
				}
			}
			return false
		}),
		do(func(s *devShot, w *Client) {
			horns = swept(w, BuiltinHornDesign)
			w.selection = horns[0]
			w.CritterEditor.SliderHandle(ModeMaterial, "editing/hue", 0.33, true)
			w.CritterEditor.SliderHandle(ModeMaterial, "editing/sat", 0.9, true)
		}),
		until("both horns painted green", func(w *Client) bool {
			for _, id := range horns {
				if t := w.CritterEditor.body.partAnchors[id].Tint; t.A == 0 || t.G <= t.R {
					return false
				}
			}
			return true
		}),
		do(func(s *devShot, w *Client) {
			s.check(w.CritterEditor.body.critter.Weight("skin/hue") == float32(0.08), "painting a part changed the body's hue")
			w.selection = libraryPart
			// Selected the way a click selects it, outline and all.
			if node, ok := libraryPart.Instance(); ok {
				Select(node.AsNode(), true)
			}
			w.CritterEditor.SliderHandle(ModeMaterial, "editing/hue", 0.6, true)
			w.CritterEditor.SliderHandle(ModeMaterial, "editing/sat", 0.9, true)
		}),
		until("library part painted blue", func(w *Client) bool {
			t := w.CritterEditor.body.partAnchors[libraryPart].Tint
			return t.A > 0 && t.B > t.R
		}),
		do(func(s *devShot, w *Client) {
			node, _ := libraryPart.Instance()
			s.check(hasTintOverride(node.AsNode()), "library part has no tinted material")
			// Clicking away must drop the outline, not the colour; and
			// selecting it again must not swap the colour for a plain copy.
			s.check(hasOutline(node.AsNode()), "painting a selected part dropped its outline")
			Select(node.AsNode(), false)
			s.check(hasTintOverride(node.AsNode()), "deselecting a painted part cleared its colour")
			s.check(!hasOutline(node.AsNode()), "deselected part kept its outline")
			Select(node.AsNode(), true)
			Select(node.AsNode(), false)
			s.check(hasTintOverride(node.AsNode()), "reselecting a painted part cleared its colour")
			Select(node.AsNode(), true)
		}),
		snap("painted"),
		do(func(s *devShot, w *Client) { s.check(w.Undo(), "nothing to undo (part colour)") }),
		until("undo cleared the library part's colour", func(w *Client) bool {
			return w.CritterEditor.body.partAnchors[libraryPart].Tint.A == 0
		}),
		do(func(s *devShot, w *Client) {
			node, _ := libraryPart.Instance()
			// Still selected: what is left is only the outline's stand-in.
			Select(node.AsNode(), false)
			s.check(!hasTintOverride(node.AsNode()), "cleared part kept its tinted material")
			w.selection = 0
		}),
		// The explorer's rendered icons: the skin sliders' tabs, then the
		// parametric horn's tile.
		do(func(s *devShot, w *Client) {
			if w.ui == nil {
				return
			}
			// With a bookmark saved, the "my stuff" theme exists in every
			// mode; it must not take the material mode over from the sliders.
			_, err := saveBookmark("devshot", "critter", w.CritterEditor.CaptureCreation())
			s.check(err == nil && hasBookmarks(), "bookmark not saved: %v", err)
			w.ui.SetMode(ModeMaterial)
			tabs := w.ui.Editor.Tabs.AsNode()
			_, ok := Object.As[*SkinPicker](tabs.GetChild(0))
			s.check(ok && tabs.GetChildCount() == 1, "material mode does not open on the skin picker (%d tabs)", tabs.GetChildCount())
		}),
		waitFrames(6),
		snap("material"),
		do(func(s *devShot, w *Client) {
			if w.ui == nil {
				return
			}
			w.ui.SetMode(ModeGeometry)
			showTab(w, "antlers")
		}),
		waitFrames(6),
		snap("antlers"),
		do(func(s *devShot, w *Client) { showTab(w, "gliders") }),
		waitFrames(6),
		snap("gliders"),
		do(func(s *devShot, w *Client) { showTab(w, "sensory") }),
		waitFrames(6),
		snap("sensory"),
		do(func(s *devShot, w *Client) { showTab(w, "muzzles") }),
		waitFrames(6),
		snap("muzzles"),
		// Every parametric kind builds, attaches and survives a sculpt.
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			for i, kind := range sweptKinds {
				at := Vector3.New(0.3, 0.6, Float.X(i)*0.15-0.9)
				_, ok := ce.place(ce.body.ClosestAnchor(at), kind.design)
				s.check(ok, "%s not placed", kind.design)
			}
		}),
		until("every parametric kind attached", func(w *Client) bool {
			for _, kind := range sweptKinds {
				if len(swept(w, kind.design)) == 0 {
					return false
				}
			}
			return true
		}),
		do(func(s *devShot, w *Client) {
			for _, kind := range sweptKinds {
				for _, id := range swept(w, kind.design) {
					w.CritterEditor.publishShape(id, critter.PartShape{Length: 0.4, Curl: 0.9, Girth: 0.2}, true)
				}
			}
		}),
		// Mouths move by themselves: within a simulated minute every one
		// has opened (or sniffed), and is still a whole mesh afterwards.
		do(func(s *devShot, w *Client) {
			for _, kind := range sweptKinds {
				if kind.tab != "muzzles" {
					continue
				}
				part := w.CritterEditor.animatedParts[swept(w, kind.design)[0]].(*sweptPart)
				moved := false
				for i := 0; i < 3000; i++ {
					part.Process(0.02)
					moved = moved || part.gape > 0
				}
				s.check(moved, "%s never moved", kind.design)
				s.check(part.mesh.AsMesh().GetSurfaceCount() == 1, "%s lost its mesh while moving", kind.design)
			}
		}),
		waitFrames(6),
		snap("kinds"),
	}
}

// showTab brings one of the explorer's tabs to the front (windowed runs only).
func showTab(w *Client, name string) {
	if w.ui == nil {
		return
	}
	for i, tab := range w.ui.Editor.Tabs.AsNode().GetChildren() {
		if tab.Name() == name {
			w.ui.Editor.Tabs.SetCurrentTab(i)
		}
	}
}

// devDemoGroundAhead is the ground point dist metres in front of the camera, so
// whatever a scenario puts there is in its screenshot.
func devDemoGroundAhead(w *Client, dist Float.X) Vector3.XYZ {
	cam := w.FocalPoint.Lens.Camera.AsNode3D().GlobalTransform()
	forward := Vector3.Neg(cam.Basis.Z)
	forward.Y = 0
	if Vector3.Length(forward) < 0.01 {
		forward = Vector3.New(0, 0, -1)
	}
	at := Vector3.Add(cam.Origin, Vector3.MulX(Vector3.Normalized(forward), dist))
	at.Y = w.TerrainEditor.HeightAt(at)
	return at
}

// hasOutline reports whether any mesh under node wears the selection outline.
func hasOutline(node Node.Instance) bool {
	if mi, ok := Object.As[MeshInstance3D.Instance](node); ok {
		for i := 0; i < mi.GetSurfaceOverrideMaterialCount(); i++ {
			if m := mi.GetSurfaceOverrideMaterial(i); m != Material.Nil && m.NextPass() != Material.Nil {
				return true
			}
		}
	}
	for _, child := range node.GetChildren() {
		if hasOutline(child) {
			return true
		}
	}
	return false
}

// hasTintOverride reports whether any mesh under node carries a per-instance
// surface material — what tintMeshes sets to colour a library part.
func hasTintOverride(node Node.Instance) bool {
	if mi, ok := Object.As[MeshInstance3D.Instance](node); ok {
		for i := 0; i < mi.GetSurfaceOverrideMaterialCount(); i++ {
			if mi.GetSurfaceOverrideMaterial(i) != Material.Nil {
				return true
			}
		}
	}
	for _, child := range node.GetChildren() {
		if hasTintOverride(child) {
			return true
		}
	}
	return false
}

// demoPortrait poses one plain test critter — the default body with eyes, legs
// and a few neutral parts, nothing shipped to players — turns the camera round
// it, and measures what drawing it costs at every graphics tier. It is how a
// change to the critter's look is compared before and after.
func demoPortrait() []devStep {
	aim := func(w *Client, yaw, pitch Angle.Radians, at Vector3.XYZ, distance Float.X) {
		// The height goes on the lens: terrain collision owns the rig's.
		w.FocalPoint.AsNode3D().SetPosition(Vector3.New(at.X, 0, at.Z))
		w.FocalPoint.Lens.AsNode3D().SetPosition(Vector3.New(0, at.Y, 0))
		w.FocalPoint.AsNode3D().SetRotation(Euler.Radians{Y: yaw})
		w.FocalPoint.Lens.AsNode3D().SetRotation(Euler.Radians{X: pitch})
		w.FocalPoint.Lens.Camera.AsNode3D().SetTransform(Transform3D.Identity)
		w.FocalPoint.Lens.Camera.AsNode3D().SetPosition(Vector3.New(0, 0, distance))
	}
	whole := func(s *devShot, w *Client) { aim(w, 0.8, -0.16, Vector3.New(0, 0.4, 0.1), 3.6) }
	skin := func(values map[string]float64) devStep {
		return do(func(s *devShot, w *Client) {
			for tab, value := range values {
				w.CritterEditor.SliderHandle(ModeMaterial, tab, value, true)
			}
		})
	}
	steps := []devStep{
		do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Critter)
			whole(s, w)
		}),
		waitFrames(30),
		snap("plain"),
		skin(map[string]float64{
			"editing/hue": 0.09, "editing/sat": 0.55, "editing/shade": 0.35,
			"editing/hue2": 0.5, "editing/sat2": 0.55, "editing/shade2": 0.1,
			"editing/pattern": 3, "editing/belly": 0.3, "editing/gloss": 0.35,
			"editing/scales": 0.8, "editing/wrinkle": 0.45, "editing/pores": 0.3,
		}),
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			for _, z := range []Float.X{0.55, -0.6} {
				ce.emitLegGrow("leg/grow_at", Vector3.New(0.22, 0, z))
			}
			for _, x := range []Float.X{0.17, -0.17} {
				ce.place(ce.body.ClosestAnchor(Vector3.New(x, 0.52, 1.32)), BuiltinEyesDesign)
				ce.place(ce.body.ClosestAnchor(Vector3.New(x, 0.75, 1.05)), "procedural://critter/ear")
			}
			ce.place(ce.body.ClosestAnchor(Vector3.New(0, 0, -1.6)), BuiltinTailDesign)
		}),
		until("test critter built", func(w *Client) bool {
			b := w.CritterEditor.body
			return b.critter.LegCount() == 2 && len(b.partAnchors) == 5
		}),
		waitFrames(30),
		snap("whole"),
		do(func(s *devShot, w *Client) { aim(w, 0.7, -0.12, Vector3.New(0, 0.68, 1.2), 1.5) }),
		waitFrames(30),
		snap("close"),
		do(func(s *devShot, w *Client) { aim(w, 1.3, -0.15, Vector3.New(0, 0.42, 0.1), 2.2) }),
		waitFrames(30),
		snap("flank"),
		do(func(s *devShot, w *Client) {
			const rounds = 50
			start := time.Now()
			for range rounds {
				w.CritterEditor.body.flushRebuild()
			}
			s.logf("body rebuild %.2f ms", time.Since(start).Seconds()*1000/rounds)
			// Legs are rebuilt for every frame of a walk.
			walk := &gaitState{body: &w.CritterEditor.body}
			walk.setupLegs()
			defer walk.teardownLegs()
			start = time.Now()
			for range rounds {
				walk.update(true, 1, 1.0/60)
				walk.uploadLegs()
			}
			s.logf("walk frame %.2f ms", time.Since(start).Seconds()*1000/rounds)
		}),
	}
	// Frame cost, tier by tier, through the same calls the settings slider
	// makes. The GPU time is the viewport's own timer, so a capped or hidden
	// display does not hide it. Close up, where the skin fills the screen.
	for q := QualityToaster; q <= QualityHighest; q++ {
		var gpu, cpu Float.X
		var n int
		steps = append(steps,
			do(func(s *devShot, w *Client) {
				q.Apply(w.AsNode())
				q.ApplyEnvironmentQuality(w.Environment)
				w.applyCloudQuality(q)
				w.applyWaterQuality(q)
				w.applyShadowQuality(q)
				aim(w, 0.7, -0.12, Vector3.New(0, 0.68, 1.2), 1.5)
				if !s.headless {
					RenderingServer.ViewportSetMeasureRenderTime(Viewport.Get(w.AsNode()).GetViewportRid(), true)
				}
			}),
			waitFrames(60),
			func(s *devShot, w *Client) bool {
				if s.headless {
					return true
				}
				vp := Viewport.Get(w.AsNode()).GetViewportRid()
				gpu += RenderingServer.ViewportGetMeasuredRenderTimeGpu(vp)
				cpu += RenderingServer.ViewportGetMeasuredRenderTimeCpu(vp)
				n++
				if n < 120 {
					return false
				}
				s.logf("tier %d frame: gpu %.2f ms, cpu %.2f ms", int(q), float64(gpu)/float64(n), float64(cpu)/float64(n))
				return true
			},
			snap(fmt.Sprintf("tier%d", int(q))),
		)
	}
	return steps
}

// demoFraming opens the critter editor on critters of very different sizes
// and checks that each is seen whole, at a fair size and from an angle, and
// that orbiting, zooming and the side views still work from there.
func demoFraming() []devStep {
	// seen is the share of the screen (0 to 1 each way) the spine covers,
	// and its middle.
	seen := func(w *Client) (lo, hi Vector2.XY) {
		cam := w.FocalPoint.Lens.Camera.Instance
		size := Viewport.Get(w.AsNode()).GetVisibleRect().Size
		body := w.CritterEditor.body
		origin := body.mesh.AsNode3D().GlobalPosition()
		lo, hi = Vector2.New(9, 9), Vector2.New(-9, -9)
		for _, b := range body.critter.Bones() {
			for i := range 6 {
				p := Vector3.New(b.Pos.X, b.Pos.Y, b.Pos.Z)
				r := Float.X(b.Radius) * Float.X(1-2*(i%2))
				switch i / 2 {
				case 0:
					p.X += r
				case 1:
					p.Y += r
				case 2:
					p.Z += r
				}
				at := cam.UnprojectPosition(Vector3.Add(origin, p))
				at = Vector2.New(at.X/size.X, at.Y/size.Y)
				lo, hi = Vector2.Min(lo, at), Vector2.Max(hi, at)
			}
		}
		return lo, hi
	}
	framed := func(label string) []devStep {
		return []devStep{
			do(func(s *devShot, w *Client) {
				w.StartEditing(Editing.Scenery)
				w.StartEditing(Editing.Critter)
			}),
			waitFrames(30),
			do(func(s *devShot, w *Client) {
				lo, hi := seen(w)
				wide, tall := hi.X-lo.X, hi.Y-lo.Y
				s.logf("%s fills %.2f x %.2f of the screen", label, float64(wide), float64(tall))
				s.check(lo.X > 0.05 && hi.X < 0.95 && lo.Y > 0.04 && hi.Y < 0.86, "%s is not whole on screen: %v to %v", label, lo, hi)
				s.check(Float.Abs((lo.X+hi.X)/2-0.5) < 0.08 && Float.Abs((lo.Y+hi.Y)/2-0.5) < 0.12, "%s is off centre: %v to %v", label, lo, hi)
				s.check(wide > 0.3 || tall > 0.4, "%s is a speck: %.2f x %.2f", label, float64(wide), float64(tall))
				s.check(!w.cameraGrounded(), "%s: the camera is on the ground", label)
			}),
			snap(label),
		}
	}
	resize := func(k float32) devStep {
		return do(func(s *devShot, w *Client) {
			b := &w.CritterEditor.body
			for i, bone := range critter.New().Bones() {
				b.SetBonePos(i, critter.Vec3{X: bone.Pos.X * k, Y: bone.Pos.Y * k, Z: bone.Pos.Z * k})
				b.SetBoneRadius(i, bone.Radius*k)
			}
		})
	}
	button := func(w *Client, index Input.MouseButton, pressed bool) {
		ev := InputEventMouseButton.New()
		ev.SetButtonIndex(index)
		ev.SetPressed(pressed)
		ev.AsInputEventMouse().SetPosition(Vector2.MulX(Viewport.Get(w.AsNode()).GetVisibleRect().Size, 0.5))
		Input.ParseInputEvent(ev.AsInputEvent())
	}
	var (
		yaw, pitch Angle.Radians
		zoom       Float.X
		view       sceneView
		lens       Vector3.XYZ
	)
	remember := do(func(s *devShot, w *Client) {
		view, lens = w.captureSceneView(), w.FocalPoint.Lens.AsNode3D().Position()
		yaw, pitch, zoom = view.FocalAngle.Y, view.LensAngle.X, view.Camera.Z
	})
	returned := func(from string) devStep {
		return do(func(s *devShot, w *Client) {
			now, at := w.captureSceneView(), w.FocalPoint.Lens.AsNode3D().Position()
			s.check(Vector3.Distance(now.Focus, view.Focus) < 0.01 && Vector3.Distance(at, lens) < 0.01 &&
				Vector3.Distance(now.Camera, view.Camera) < 0.01 && Float.Abs(Float.X(now.FocalAngle.Y-view.FocalAngle.Y)) < 0.01,
				"the view did not come back from %s: %+v %v, was %+v %v", from, now, at, view, lens)
		})
	}
	look := func(name string) devStep {
		return do(func(s *devShot, w *Client) { w.CritterEditor.SwitchToView(name) })
	}

	steps := framed("open")
	steps = append(steps,
		do(func(s *devShot, w *Client) {
			lo, hi := seen(w)
			s.check((hi.X-lo.X) > 1.2*(hi.Y-lo.Y)*9/16, "the critter is seen end on")
		}),
		remember,
		do(func(s *devShot, w *Client) { button(w, Input.MouseButtonWheelUp, true) }),
		waitFrames(3),
		do(func(s *devShot, w *Client) {
			now := w.FocalPoint.Lens.Camera.AsNode3D().Position().Z
			s.check(now < zoom, "the wheel did not zoom in (%v to %v)", zoom, now)
			button(w, Input.MouseButtonWheelDown, true)
			button(w, Input.MouseButtonMiddle, true)
			ev := InputEventMouseMotion.New()
			ev.SetRelative(Vector2.New(60, 30))
			ev.AsInputEventMouse().SetPosition(Vector2.MulX(Viewport.Get(w.AsNode()).GetVisibleRect().Size, 0.5))
			Input.ParseInputEvent(ev.AsInputEvent())
		}),
		waitFrames(3),
		do(func(s *devShot, w *Client) { button(w, Input.MouseButtonMiddle, false) }),
		waitFrames(3),
		do(func(s *devShot, w *Client) {
			if s.headless {
				return // with no window there is no pointer to drag
			}
			now := w.captureSceneView()
			s.check(now.FocalAngle.Y < yaw-0.1 && now.LensAngle.X < pitch-0.05, "a middle drag did not orbit: %v %v", now.FocalAngle, now.LensAngle)
			lo, hi := seen(w)
			mid := Vector2.MulX(Vector2.Add(lo, hi), 0.5)
			s.check(mid.X > 0.35 && mid.X < 0.65 && mid.Y > 0.3 && mid.Y < 0.7, "the critter swung off centre while orbiting: %v", mid)
		}),
		snap("orbited"),
		remember,
		look("ribcage"), waitFrames(10), snap("ribcage"), look("explore"), waitFrames(5), returned("ribcage"),
		look("control"), waitFrames(10), snap("control"), look("explore"), waitFrames(5), returned("control"),
		resize(0.3),
	)
	steps = append(steps, framed("small")...)
	steps = append(steps, resize(3))
	steps = append(steps, framed("large")...)
	return append(steps, do(func(s *devShot, w *Client) {
		w.StartEditing(Editing.Scenery)
		s.check(!w.cameraGrounded(), "leaving the critter editor put the camera on the ground")
	}))
}

// demoSkin works the skin picker as a pointer does: swatches for both
// colours, every slider there is, a selected part, an undo and a peer's
// change, all of which it must show.
func demoSkin() []devStep {
	var picker *SkinPicker
	weight := func(w *Client, name string) float32 { return w.CritterEditor.body.critter.Weight(name) }
	press := func(s *devShot, col, row int, down bool) {
		size := picker.chart.Size()
		ev := InputEventMouseButton.New()
		ev.SetButtonIndex(Input.MouseButtonLeft)
		ev.SetPressed(down)
		ev.AsInputEventMouse().SetPosition(Vector2.New(
			(Float.X(col)+0.5)*size.X/swatchCols, (Float.X(row)+0.5)*size.Y/Float.X(len(swatchTones))))
		picker.chartInput(ev.AsInputEvent())
	}
	pick := func(which, col, row int) devStep {
		return do(func(s *devShot, w *Client) {
			picker.chosen = which
			press(s, col, row, true)
			press(s, col, row, false)
		})
	}
	wears := func(which, col, row int) func(w *Client) bool {
		return func(w *Client) bool {
			return sameSwatch(w.CritterEditor.skinColour(which), swatchAt(col, row, 0))
		}
	}
	shows := func(what string, which, col, row int) devStep {
		return do(func(s *devShot, w *Client) {
			s.check(sameSwatch(picker.shown.colours[which], swatchAt(col, row, 0)), "%s: the picker shows %v", what, picker.shown.colours[which])
		})
	}
	var horn Node3D.ID
	steps := []devStep{
		do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Critter)
			w.ui.SetMode(ModeMaterial)
			for _, node := range w.ui.Editor.Tabs.AsNode().GetChildren() {
				if p, ok := Object.As[*SkinPicker](node); ok {
					picker = p
				}
			}
			if picker == nil {
				panic("no skin picker in material mode")
			}
		}),
		waitFrames(20),
		do(func(s *devShot, w *Client) {
			if s.headless {
				return // with no window nothing is laid out
			}
			sheet, screen := picker.AsControl().GetGlobalRect(), uiDisplaySize(w)
			s.logf("the sheet runs %.0f to %.0f of %v", float64(sheet.Position.X), float64(sheet.Position.X+sheet.Size.X), screen)
			for _, row := range picker.others {
				r := row.slider.AsControl().GetGlobalRect()
				s.check(sheet.Position.X >= 0 && r.Position.X+r.Size.X <= Float.X(screen.X) && r.Size.X > 60, "%s is off screen or squeezed: %v", row.weight, r)
			}
		}),
		snap("untouched"),
		pick(0, 2, 3), until("main colour set", wears(0, 2, 3)), waitFrames(3), shows("main", 0, 2, 3),
		pick(1, 3, 0), until("second colour set", wears(1, 3, 0)), waitFrames(3), shows("second", 1, 3, 0),
		do(func(s *devShot, w *Client) {
			s.check(wears(0, 2, 3)(w), "setting the second colour changed the first")
			s.check(w.Undo(), "nothing to undo (second colour)")
		}),
		until("one undo took back the whole second colour", func(w *Client) bool {
			return weight(w, "skin/hue2") == 0 && weight(w, "skin/sat2") == 0 && weight(w, "skin/shade2") == 0
		}),
		do(func(s *devShot, w *Client) { s.check(wears(0, 2, 3)(w), "the undo went past the second colour") }),
		waitFrames(3),
		do(func(s *devShot, w *Client) {
			s.check(picker.shown.colours[1] == w.CritterEditor.skinColour(1), "undone: the picker shows %v", picker.shown.colours[1])
		}),
		do(func(s *devShot, w *Client) { s.check(w.Redo(), "nothing to redo") }),
		until("redo brought it back", wears(1, 3, 0)),
	}
	// Every slider the skin has is on the sheet and lands on its own weight.
	for _, slider := range skinSliders {
		value := slider.min + 0.7*(slider.max-slider.min)
		if slider.step == 1 {
			value = 2
		}
		steps = append(steps,
			do(func(s *devShot, w *Client) {
				if !slider.colour {
					for _, row := range picker.others {
						if row.weight == slider.weight {
							row.slider.AsRange().SetValue(Float.X(value))
							return
						}
					}
				}
				for which, weights := range skinColourWeights {
					for i, name := range weights {
						if name == slider.weight {
							picker.chosen = which
							picker.sync()
							picker.tuning[i].AsRange().SetValue(Float.X(value) + Float.X(skinShadeOffset[which])*Float.X(i/2))
							return
						}
					}
				}
				s.check(false, "%s is not on the sheet", slider.weight)
			}),
			until(slider.weight+" landed", func(w *Client) bool {
				return Float.Abs(Float.X(weight(w, slider.weight))-Float.X(value)) < Float.X(slider.step)
			}),
			waitFrames(2),
		)
	}
	set := func(name string, amount Float.X) devStep {
		return do(func(s *devShot, w *Client) {
			// As a peer's change arrives: not through the picker.
			s.check(w.publishSculpt(musical.Sculpt{Editor: "critter", Slider: name, Amount: amount, Commit: true}) == nil, "publishSculpt failed")
		})
	}
	return append(steps,
		snap("everything"),
		pick(0, 2, 3), until("main colour again", wears(0, 2, 3)),
		pick(1, 3, 0), until("second colour again", wears(1, 3, 0)),
		set("skin/shade", 0.1), set("skin/pattern", 1), set("skin/scale", 0), set("skin/scales", 0), set("skin/wrinkle", 0), set("skin/pores", 0.3),
		until("a peer's changes landed", func(w *Client) bool { return weight(w, "skin/pores") == 0.3 }),
		waitFrames(5),
		do(func(s *devShot, w *Client) {
			s.check(picker.shown.colours[0][2] == 0.1, "the picker missed a peer's colour: %v", picker.shown.colours[0])
			for _, row := range picker.others {
				s.check(Float.Abs(row.slider.AsRange().Value()-Float.X(weight(w, row.weight))) <= Float.X(row.step), "%s: the slider missed a peer's change", row.weight)
			}
		}),
		snap("painted"),
		// A selected part takes the first colour, and leaves the body's be.
		do(func(s *devShot, w *Client) {
			ce := w.CritterEditor
			ce.SelectDesign(ModeGeometry, BuiltinHornDesign)
			id, ok := ce.place(ce.body.ClosestAnchor(Vector3.New(0, 1, 0.8)), BuiltinHornDesign)
			s.check(ok, "horn not placed %v", id)
			ce.Preview.Remove()
		}),
		until("horn on", func(w *Client) bool {
			for id, uri := range w.CritterEditor.partURIs {
				if uri == BuiltinHornDesign {
					horn = id
					return true
				}
			}
			return false
		}),
		do(func(s *devShot, w *Client) {
			w.selection = horn
			if node, ok := horn.Instance(); ok {
				Select(node.AsNode(), true)
			}
		}),
		waitFrames(5),
		do(func(s *devShot, w *Client) {
			s.check(picker.chosen == 0 && picker.shown.colours[0] == [3]float32{}, "a new horn shows as %v", picker.shown.colours[0])
		}),
		pick(0, 8, 1), until("horn painted", func(w *Client) bool { return w.CritterEditor.body.partAnchors[horn].Tint.B > 0.5 }),
		waitFrames(5), shows("horn", 0, 8, 1), snap("part"),
		do(func(s *devShot, w *Client) {
			s.check(weight(w, "skin/shade") == 0.1, "painting the horn changed the body")
			s.check(w.Undo(), "nothing to undo (horn colour)")
		}),
		until("undo cleared the horn", func(w *Client) bool { return w.CritterEditor.body.partAnchors[horn].Tint.A == 0 }),
		waitFrames(3),
		do(func(s *devShot, w *Client) {
			s.check(picker.shown.colours[0][1] == 0 && picker.shown.colours[0][2] == 0, "after the undo the horn shows as %v", picker.shown.colours[0])
			const rounds = 200
			start := time.Now()
			for range rounds {
				picker.sync()
			}
			s.logf("%.3f ms a frame to keep up", time.Since(start).Seconds()*1000/rounds)
		}),
	)
}

// demoOpening opens the foliage and vehicle editors, which frame what they
// are making as the critter editor does: all of it must be on screen, clear
// of the explorer, and leaving must hand back a usable world camera.
func demoOpening() []devStep {
	// whole checks that points all land on screen and fill a fair part of it.
	whole := func(s *devShot, w *Client, label string, points []critter.Ball, least Float.X) {
		cam := w.FocalPoint.Lens.Camera.Instance
		size := Viewport.Get(w.AsNode()).GetVisibleRect().Size
		lo, hi := Vector2.New(9, 9), Vector2.New(-9, -9)
		for _, b := range points {
			at := cam.UnprojectPosition(Vector3.New(b.At.X, b.At.Y, b.At.Z))
			at = Vector2.New(at.X/size.X, at.Y/size.Y)
			lo, hi = Vector2.Min(lo, at), Vector2.Max(hi, at)
		}
		wide, tall := hi.X-lo.X, hi.Y-lo.Y
		s.logf("%s fills %.2f x %.2f of the screen", label, float64(wide), float64(tall))
		s.check(lo.X > 0.05 && hi.X < 0.95 && lo.Y > 0.04 && hi.Y < 0.86, "%s is not whole on screen: %v to %v", label, lo, hi)
		s.check(wide > least || tall > least, "%s is a speck: %.2f x %.2f", label, float64(wide), float64(tall))
		s.check(!w.cameraGrounded(), "%s: the camera is on the ground", label)
	}
	tree := func(w *Client) (points []critter.Ball) {
		for _, v := range slices.Concat(w.FoliageEditor.tree.mesh.verts, w.FoliageEditor.tree.twig.verts) {
			points = append(points, pointBall(v))
		}
		return points
	}
	bench := boxBalls(Vector3.New(-vehicleBench, 0, -vehicleBench), Vector3.New(vehicleBench, vehicleBench, vehicleBench), Vector3.Zero)
	// away leaves for the world and comes back, as the editor switcher does.
	away := func(subject Subject) devStep {
		return do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Scenery)
			s.check(!w.cameraGrounded(), "leaving put the camera on the ground")
			s.check(!w.suitsSceneView(sceneView{Editor: "foliage"}), "a view of the tree would open the world")
			w.StartEditing(subject)
		})
	}
	grow := func(length float64) devStep {
		return do(func(s *devShot, w *Client) {
			w.FoliageEditor.SliderHandle(ModeGeometry, "editing/trunk_length", length, true)
		})
	}
	grown := func(length Float.X) devStep {
		return until("trunk set", func(w *Client) bool { return Float.Abs(w.FoliageEditor.tree.TrunkLength-length) < 1e-3 })
	}
	const partAt = 4
	var (
		view sceneView
		part musical.Entity
	)
	placed := func(w *Client) bool {
		_, ok := w.VehicleEditor.entity_to_object[part].Instance()
		return ok
	}
	return []devStep{
		do(func(s *devShot, w *Client) { w.StartEditing(Editing.Foliage) }),
		waitFrames(30),
		do(func(s *devShot, w *Client) {
			whole(s, w, "tree", tree(w), 0.4)
			view = w.captureSceneView()
			s.check(w.suitsSceneView(view), "the tree's own view does not suit it: %+v", view)
			s.check(!w.suitsSceneView(sceneView{}), "a view of the world would open the tree")
			w.FocalPoint.Lens.AsNode3D().SetPosition(Vector3.Zero)
			w.applySceneView(view)
			s.check(w.captureSceneView() == view, "the saved view did not come back")
		}),
		snap("foliage"),
		grow(9), grown(9), away(Editing.Foliage), waitFrames(30),
		do(func(s *devShot, w *Client) { whole(s, w, "tall tree", tree(w), 0.4) }),
		snap("foliage-tall"),
		grow(0.3), grown(0.3), away(Editing.Foliage), waitFrames(30),
		do(func(s *devShot, w *Client) { whole(s, w, "low tree", tree(w), 0.4) }),
		snap("foliage-low"),

		away(Editing.Vehicle), waitFrames(30),
		do(func(s *devShot, w *Client) { whole(s, w, "empty plate", bench, 0.4) }),
		snap("vehicle"),
		do(func(s *devShot, w *Client) {
			part = w.NextEntity()
			s.check(w.publishChange(musical.Change{
				Author: w.localAuthor(), Entity: part, Editor: "vehicle",
				Design: w.MusicalDesign(devDemoDesign), Offset: Vector3.New(0, 0, partAt), Commit: true,
			}) == nil, "publishChange failed")
		}),
		until("part placed", placed),
		away(Editing.Vehicle), waitFrames(30),
		do(func(s *devShot, w *Client) {
			whole(s, w, "long vehicle", append(boxBalls(Vector3.New(0, 0, partAt), Vector3.New(0, 0, partAt), Vector3.Zero), bench...), 0.4)
		}),
		snap("vehicle-long"),
		do(func(s *devShot, w *Client) { w.StartEditing(Editing.Scenery) }),
	}
}

// demoPull shapes the critter with the handles on its body, through a real
// pointer: the handles must stay away until it comes near, answer it, and
// leave one undoable edit behind each drag.
func demoPull() []devStep {
	pull := func(w *Client) *bodyPull { return &w.CritterEditor.pull }
	point := func(w *Client, at Vector2.XY) { w.CritterEditor.pull.scripted = &at }
	press := func(w *Client, down bool) {
		ev := InputEventMouseButton.New()
		ev.SetButtonIndex(Input.MouseButtonLeft)
		ev.SetPressed(down)
		at := *pull(w).scripted
		ev.AsInputEventMouse().SetPosition(at)
		ev.AsInputEventMouse().SetGlobalPosition(at)
		Input.ParseInputEvent(ev.AsInputEvent())
	}
	brightest := func(w *Client) (glow float32) {
		for _, h := range pull(w).handles[:pull(w).count] {
			glow = max(glow, h.glow)
		}
		return glow
	}
	handle := func(w *Client, t pullTarget) Vector2.XY {
		for _, h := range pull(w).handles[:pull(w).count] {
			if h.target == t {
				return h.px
			}
		}
		return Vector2.XY{}
	}
	screen := func(w *Client) Vector2.XY { return w.CritterEditor.screenView().size }
	unit := func(w *Client) Float.X { return screen(w).Y / 1080 }
	away := func(w *Client) { point(w, Vector2.MulX(screen(w), 0.2)) }
	bone := func(w *Client, i int) critter.Bone {
		b, _ := w.CritterEditor.body.critter.BoneAt(i)
		return b
	}
	firstLeg := func(w *Client) (leg critter.Leg) {
		if legs := w.CritterEditor.body.critter.LegsView(); len(legs) > 0 {
			leg = legs[0]
		}
		return leg
	}
	var (
		before critter.Bone
		tail   critter.Bone
		leg    critter.Leg
		from   Vector2.XY
	)
	// over puts the pointer on a handle; dragged pulls whatever is under it
	// by a distance given in pixels of a 1080 screen.
	over := func(name string, t pullTarget) []devStep {
		return []devStep{
			do(func(s *devShot, w *Client) { point(w, handle(w, t)) }),
			waitFrames(40),
			do(func(s *devShot, w *Client) {
				s.check(pull(w).hovering && pull(w).hover == t, "%s: pointer on it but hover is %v %+v (pointer %v, handle %v)", name, pull(w).hovering, pull(w).hover, *pull(w).scripted, handle(w, t))
			}),
			snap(name + "-hover"),
		}
	}
	dragged := func(name string, dx, dy Float.X) []devStep {
		return []devStep{
			do(func(s *devShot, w *Client) {
				from = *pull(w).scripted
				press(w, true)
			}),
			waitFrames(3),
			do(func(s *devShot, w *Client) {
				s.check(pull(w).dragging, "%s: a press did not take hold", name)
				point(w, Vector2.Add(from, Vector2.MulX(Vector2.New(dx, dy), 0.2*unit(w))))
			}),
			waitFrames(3),
			do(func(s *devShot, w *Client) {
				point(w, Vector2.Add(from, Vector2.MulX(Vector2.New(dx, dy), unit(w))))
			}),
			waitFrames(20),
			snap(name + "-drag"),
			do(func(s *devShot, w *Client) { press(w, false) }),
			waitFrames(5),
			do(func(s *devShot, w *Client) {
				s.check(!pull(w).dragging, "%s: letting go did not end the drag", name)
				s.check(w.selection == 0, "%s: the drag selected something", name)
			}),
		}
	}
	undone := func(name string, back func(w *Client) bool) []devStep {
		return []devStep{
			do(func(s *devShot, w *Client) { s.check(w.Undo(), "%s: nothing to undo", name) }),
			until("one undo took back the "+name, back),
		}
	}

	head, foot := pullTarget{kind: pullBone, index: 3}, pullTarget{kind: pullLeg, joint: critter.LegFoot}
	steps := []devStep{
		do(func(s *devShot, w *Client) {
			w.StartEditing(Editing.Critter)
			point(w, Vector2.XY{})
			away(w)
		}),
		waitFrames(30),
		do(func(s *devShot, w *Client) {
			s.check(brightest(w) > 0.5, "the handles did not show themselves on opening")
		}),
		snap("opening"),
		until("the handles went away by themselves", func(w *Client) bool { return brightest(w) == 0 }),
		snap("away"),
		do(func(s *devShot, w *Client) {
			point(w, Vector2.Add(handle(w, pullTarget{kind: pullBone, index: 1}), Vector2.MulX(Vector2.New(10, 60), unit(w))))
		}),
		waitFrames(40),
		do(func(s *devShot, w *Client) {
			s.check(brightest(w) > 0.5, "the pointer is on the body but no handle came up")
		}),
		snap("near"),
	}
	steps = append(steps, over("joint", head)...)
	steps = append(steps, do(func(s *devShot, w *Client) { before, tail = bone(w, 3), bone(w, 0) }))
	steps = append(steps, dragged("joint", -40, -150)...)
	steps = append(steps, do(func(s *devShot, w *Client) {
		now := bone(w, 3)
		s.check(now.Pos.Y > before.Pos.Y+0.1, "pulling the joint up left it at %v, was %v", now.Pos, before.Pos)
		s.check(bone(w, 0) == tail, "pulling the neck moved the tail")
		d := Vector2.Distance(handle(w, head), *pull(w).scripted)
		s.check(d < 12*unit(w), "the joint did not stay under the pointer: %v pixels off", d)
	}))
	steps = append(steps, undone("joint", func(w *Client) bool { return bone(w, 3) == before })...)

	// The hoop, from its topmost point.
	steps = append(steps,
		do(func(s *devShot, w *Client) {
			v := w.CritterEditor.screenView()
			points, _ := w.CritterEditor.hoopPoints(2, &v)
			at := Vector2.New(0, 1e6)
			for _, p := range points {
				if px, _ := v.project(p); px.Y < at.Y {
					at = px
				}
			}
			point(w, at)
			before = bone(w, 2)
		}),
		waitFrames(40),
		do(func(s *devShot, w *Client) {
			s.check(pull(w).hovering && pull(w).hover == pullTarget{kind: pullHoop, index: 2}, "pointer on the hoop but hover is %v %+v", pull(w).hovering, pull(w).hover)
		}),
		snap("hoop-hover"),
	)
	steps = append(steps, dragged("hoop", 0, -70)...)
	steps = append(steps, do(func(s *devShot, w *Client) {
		s.check(bone(w, 2).Radius > before.Radius+0.05, "pulling the hoop out left the radius at %v, was %v", bone(w, 2).Radius, before.Radius)
	}))
	steps = append(steps, undone("hoop", func(w *Client) bool { return bone(w, 2) == before })...)

	// A foot, after giving the critter a leg.
	steps = append(steps,
		do(func(s *devShot, w *Client) { w.CritterEditor.emitLegGrow("leg/grow_at", Vector3.New(0.22, 0, 0.55)) }),
		until("leg grown", func(w *Client) bool { return w.CritterEditor.body.critter.LegCount() == 1 }),
		waitFrames(3),
		do(func(s *devShot, w *Client) { leg = firstLeg(w) }),
	)
	steps = append(steps, over("foot", foot)...)
	steps = append(steps, dragged("foot", -120, 0)...)
	steps = append(steps, do(func(s *devShot, w *Client) {
		s.check(firstLeg(w).Foot.Z > leg.Foot.Z+0.1, "pulling the foot forward left it behind")
	}))
	steps = append(steps, undone("foot", func(w *Client) bool { return firstLeg(w) == leg })...)

	// What the handles cost: the same view with them away and with them up,
	// turn about, since a single run drifts more than they weigh.
	var gpu, cpu [2]Float.X
	var frames [2]int
	for round := range 4 {
		up := round % 2
		steps = append(steps,
			do(func(s *devShot, w *Client) {
				away(w)
				if up == 1 {
					point(w, handle(w, head))
				}
				if !s.headless {
					RenderingServer.ViewportSetMeasureRenderTime(Viewport.Get(w.AsNode()).GetViewportRid(), true)
				}
			}),
			waitFrames(45),
			func(s *devShot, w *Client) bool {
				if s.headless {
					return true
				}
				vp := Viewport.Get(w.AsNode()).GetViewportRid()
				gpu[up] += RenderingServer.ViewportGetMeasuredRenderTimeGpu(vp)
				cpu[up] += RenderingServer.ViewportGetMeasuredRenderTimeCpu(vp)
				frames[up]++
				return s.frames >= 60
			})
	}
	steps = append(steps, do(func(s *devShot, w *Client) {
		for up, name := range []string{"away", "up"} {
			if frames[up] > 0 {
				s.logf("handles %s: gpu %.2f ms, cpu %.2f ms", name, float64(gpu[up])/float64(frames[up]), float64(cpu[up])/float64(frames[up]))
			}
			away(w)
			if up == 1 {
				point(w, handle(w, head))
			}
			const rounds = 200
			start := time.Now()
			for range rounds {
				w.CritterEditor.updatePull(0.01)
			}
			s.logf("handles %s: %.3f ms a frame to keep up", name, time.Since(start).Seconds()*1000/rounds)
		}
	}))

	// Out of the way: while a part is being placed, in the other modes, and
	// when the camera is what is moving.
	gone := func(name string) devStep {
		return do(func(s *devShot, w *Client) { s.check(brightest(w) == 0, "the handles are up %s", name) })
	}
	return append(steps,
		do(func(s *devShot, w *Client) { point(w, handle(w, head)) }),
		until("handles back", func(w *Client) bool { return brightest(w) > 0.9 }),
		do(func(s *devShot, w *Client) { w.CritterEditor.SelectDesign(ModeGeometry, BuiltinHornDesign) }),
		waitFrames(5),
		gone("while placing a part"),
		do(func(s *devShot, w *Client) {
			w.CritterEditor.Preview.Remove()
			w.CritterEditor.MirrorPreview.Remove()
			w.CritterEditor.SwitchToView("ribcage")
		}),
		waitFrames(5),
		gone("in the side view"),
		do(func(s *devShot, w *Client) { w.CritterEditor.SwitchToView("explore") }),
		until("handles back again", func(w *Client) bool { return brightest(w) > 0.9 }),
		func(s *devShot, w *Client) bool {
			w.turnYaw(0.01)
			return s.stepT > 1
		},
		gone("while the camera turns"),
		do(func(s *devShot, w *Client) { point(w, handle(w, head)) }),
		until("handles back once more", func(w *Client) bool { return brightest(w) > 0.9 }),
		do(func(s *devShot, w *Client) { Input.WarpMouse(Vector2.New(127, 355)) }), // the toolbar
		waitFrames(40),
		do(func(s *devShot, w *Client) {
			if !s.headless { // with no window nothing is ever under the pointer
				s.check(brightest(w) == 0, "the handles are up while the pointer is on the toolbar")
			}
			pull(w).scripted = nil
		}),
	)
}
