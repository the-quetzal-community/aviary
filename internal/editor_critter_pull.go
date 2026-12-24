package internal

import (
	"fmt"
	"math"
	"time"

	"graphics.gd/classdb/Control"
	"graphics.gd/classdb/GeometryInstance3D"
	"graphics.gd/classdb/ImmediateMesh"
	"graphics.gd/classdb/Input"
	"graphics.gd/classdb/InputEvent"
	"graphics.gd/classdb/InputEventMouseButton"
	"graphics.gd/classdb/Mesh"
	"graphics.gd/classdb/MeshInstance3D"
	"graphics.gd/classdb/Node3D"
	"graphics.gd/classdb/PhysicsRayQueryParameters3D"
	"graphics.gd/classdb/QuadMesh"
	"graphics.gd/classdb/Shader"
	"graphics.gd/classdb/ShaderMaterial"
	"graphics.gd/classdb/Viewport"
	"graphics.gd/variant/Color"
	"graphics.gd/variant/Float"
	"graphics.gd/variant/Object"
	"graphics.gd/variant/Transform3D"
	"graphics.gd/variant/Vector2"
	"graphics.gd/variant/Vector3"

	"the.quetzal.community/aviary/internal/critter"
)

// Pulling the critter into shape, straight from the default view. A dot
// sits on every joint of the spine and on every knee and foot, and a hoop
// goes round the body at the joint nearest the pointer: pull a dot to move
// it, pull the hoop to make the body thicker or thinner there.
//
// Nothing here says so in words, so the handles have to: they come up as
// the pointer nears the body, the one under it swells and puts out arrows
// for the ways it goes, and while one is held the joints it brings along
// stay lit. They go away again when the pointer leaves or rests, when the
// camera moves, and whenever the click would mean something else (placing,
// painting, a part that is selected or under the pointer). They show
// themselves once when the editor opens.
//
// The pad moves the real pointer and presses the real button
// (input_pad.go), so all of it works there as it is.
//
// A drag goes through dragEmit and flushDragEmits like one in the side
// views: local while it lasts, then one committed Sculpt per value and a
// single undo step.

const (
	pullBone = iota // a joint of the spine
	pullLeg         // a knee or a foot
	pullHoop        // the body's thickness at a joint
)

const (
	// Sizes in pixels, on a screen 1080 tall.
	pullDot    = 9.0  // radius of a dot
	pullQuad   = 34.0 // half of what the dot and its arrows are drawn on
	pullPick   = 17.0 // how near a dot the pointer takes hold of it
	pullGrip   = 9.0  // and a hoop
	pullLine   = 3.2  // half the hoop's width
	pullLift   = 4.0  // the hoop's distance from the skin
	pullReach  = 90.0 // how far outside the body the handles come up
	pullNearBy = 170.0

	pullGlimpse = 2.2 // seconds the handles show themselves on opening
	pullRest    = 2500 * time.Millisecond

	hoopSegments = 40
)

// The orange of every "drag me to reshape" handle, hotter in the hand.
var (
	pullColour = Color.RGBA{R: 0.98, G: 0.66, B: 0.14, A: 1}
	pullHeld   = Color.RGBA{R: 1, G: 0.36, B: 0.06, A: 1}
)

// pullTarget says what a handle pulls.
type pullTarget struct {
	kind  int
	index int // bone or leg
	joint critter.LegJoint
	side  int // 0 for the leg as stored, 1 for its reflection
}

type pullHandle struct {
	target pullTarget
	at     Vector3.XYZ // world
	px     Vector2.XY  // screen

	node   MeshInstance3D.Instance
	mat    ShaderMaterial.Instance
	glow   float32 // eased visibility
	swell  float32 // eased hover
	colour Color.RGBA
	shown  bool
}

// bodyPull is the state of the body's handles.
type bodyPull struct {
	container Node3D.Instance
	quad      QuadMesh.Instance
	handles   []*pullHandle // the first count are in use
	count     int
	grip      *pullHandle // the arrows on the hoop
	hoop      MeshInstance3D.Instance
	hoopLine  ImmediateMesh.Instance
	hoopMat   ShaderMaterial.Instance
	hoopGlow  float32
	hoopBone  int

	glimpse float32 // seconds left of the opening show
	still   float32 // eased: how far the critter has stopped looking about
	camera  Transform3D.BasisOrigin
	mouse   Vector2.XY // and when it last moved
	mouseAt time.Time
	// scripted stands in for the pointer in the devshot scenarios, whose
	// hidden screen is smaller than the window (or not there at all).
	scripted *Vector2.XY

	hover     pullTarget
	hovering  bool
	drag      pullTarget
	dragging  bool
	moved     bool // out of the dead zone
	startPx   Vector2.XY
	startHit  Vector3.XYZ
	normal    Vector3.XYZ // of the plane the pointer moves in
	startBone []critter.Vec3
	startAt   critter.Vec3 // leg joint
	startSize float32
}

// screenView projects between the world and the screen, without asking the
// engine for every point.
type screenView struct {
	eye       Transform3D.BasisOrigin
	size      Vector2.XY
	focal     Float.X // pixels per unit at distance one
	unit      Float.X // pixels to one pixel of a 1080 screen
	mouse     Vector2.XY
	direction Vector3.XYZ // of the pointer's ray
}

func (v *screenView) project(p Vector3.XYZ) (px Vector2.XY, depth Float.X) {
	d := Vector3.Sub(p, v.eye.Origin)
	depth = -Vector3.Dot(d, v.eye.Basis.Z)
	if depth < 1e-3 {
		return Vector2.New(-1e6, -1e6), depth
	}
	return Vector2.New(
		v.size.X/2+Vector3.Dot(d, v.eye.Basis.X)*v.focal/depth,
		v.size.Y/2-Vector3.Dot(d, v.eye.Basis.Y)*v.focal/depth,
	), depth
}

// perPixel is the size of a pixel at a point.
func (v *screenView) perPixel(p Vector3.XYZ) Float.X {
	_, depth := v.project(p)
	return max(depth, 0.01) / v.focal
}

func (ce *CritterEditor) screenView() (v screenView) {
	view := Viewport.Get(ce.AsNode())
	cam := ce.rig.viewportCamera()
	v.eye = cam.AsNode3D().GlobalTransform()
	v.size = view.GetVisibleRect().Size
	v.mouse = view.GetMousePosition()
	if ce.pull.scripted != nil {
		v.mouse = *ce.pull.scripted
		if v.size.Y < 200 { // no window: any fair-sized screen will do
			v.size = Vector2.New(1920, 1080)
		}
	}
	v.focal = v.size.Y / 2 / Float.X(math.Tan(float64(cam.Fov())/2*math.Pi/180))
	v.unit = v.size.Y / 1080
	v.direction = Vector3.Normalized(Vector3.Add(Vector3.Add(
		Vector3.MulX(v.eye.Basis.X, (v.mouse.X-v.size.X/2)/v.focal),
		Vector3.MulX(v.eye.Basis.Y, (v.size.Y/2-v.mouse.Y)/v.focal)),
		Vector3.Neg(v.eye.Basis.Z)))
	return v
}

// pullable reports whether a click on the body would be a pull: the
// default view, shaping rather than painting or dressing, and nothing else
// in hand.
func (ce *CritterEditor) pullable() bool {
	if ce.rig == nil || ce.workbench == nil || ce.recorder == nil || !ce.AsNode3D().Visible() ||
		ce.body.critter == nil || ce.body.mesh == MeshInstance3D.Nil {
		return false
	}
	if ce.workbench.editing() != Editing.Critter || ce.workbench.uiMode() != ModeGeometry || !ce.GizmoManipulable() ||
		ce.placingLeg != "" || ce.Preview.Design() != "" || ce.shape.drag != shapeHandleNone {
		return false
	}
	if _, xr := ce.rig.xrPointer(); xr {
		return false // there is no pointer on the screen to come near
	}
	_, selected := ce.workbench.selectedNode()
	return !selected // a selected part has handles of its own
}

// hidePull drops the handles at once.
func (ce *CritterEditor) hidePull() {
	p := &ce.pull
	p.dragging, p.hovering, p.hoopGlow, p.still = false, false, 0, 0
	for _, h := range p.handles {
		h.glow, h.swell = 0, 0
	}
	if p.container != Node3D.Nil {
		p.container.SetVisible(false)
	}
}

func (ce *CritterEditor) newPullHandle() *pullHandle {
	h := &pullHandle{node: MeshInstance3D.New(), mat: ShaderMaterial.New(), shown: true}
	h.mat.SetShader(LoadSync[Shader.Instance]("res://shader/critter_pull.gdshader"))
	h.node.SetMesh(ce.pull.quad.AsMesh())
	h.node.AsGeometryInstance3D().SetMaterialOverride(h.mat.AsMaterial())
	h.node.AsGeometryInstance3D().SetCastShadow(GeometryInstance3D.ShadowCastingSettingOff)
	h.mat.AsMaterial().SetRenderPriority(11)
	ce.pull.container.AsNode().AddChild(h.node.AsNode())
	return h
}

func (ce *CritterEditor) ensurePull() {
	p := &ce.pull
	if p.container != Node3D.Nil {
		return
	}
	p.container = Node3D.New()
	ce.AsNode3D().AsNode().AddChild(p.container.AsNode())
	p.quad = QuadMesh.New()
	p.quad.AsPlaneMesh().SetSize(Vector2.New(2, 2))
	p.hoop, p.hoopLine, p.hoopMat = MeshInstance3D.New(), ImmediateMesh.New(), ShaderMaterial.New()
	p.hoopMat.SetShader(LoadSync[Shader.Instance]("res://shader/critter_hoop.gdshader"))
	p.hoopMat.AsMaterial().SetRenderPriority(10)
	p.hoop.SetMesh(p.hoopLine.AsMesh())
	p.hoop.AsGeometryInstance3D().SetMaterialOverride(p.hoopMat.AsMaterial())
	p.hoop.AsGeometryInstance3D().SetCastShadow(GeometryInstance3D.ShadowCastingSettingOff)
	p.container.AsNode().AddChild(p.hoop.AsNode())
	p.grip = ce.newPullHandle()
}

// pullPoint is where the handle for a joint sits, in the world.
func (ce *CritterEditor) pullPoint(t pullTarget) (Vector3.XYZ, bool) {
	var at critter.Vec3
	if t.kind == pullLeg {
		legs := ce.body.critter.LegsView()
		if t.index >= len(legs) {
			return Vector3.XYZ{}, false
		}
		at = legs[t.index].Knee
		if t.joint == critter.LegFoot {
			at = legs[t.index].Foot
		}
		if t.side == 1 {
			at.X = -at.X
		}
	} else {
		controls, _ := ce.body.critter.ComputeShape()
		if t.index >= len(controls) {
			return Vector3.XYZ{}, false
		}
		at = controls[t.index]
	}
	return Vector3.Add(ce.body.mesh.AsNode3D().GlobalPosition(), Vector3.New(at.X, at.Y, at.Z)), true
}

// layoutPull matches the handles to the critter's joints.
func (ce *CritterEditor) layoutPull(v *screenView) {
	p := &ce.pull
	p.count = 0
	origin := ce.body.mesh.AsNode3D().GlobalPosition()
	add := func(t pullTarget, at critter.Vec3) {
		if p.count == len(p.handles) {
			p.handles = append(p.handles, ce.newPullHandle())
		}
		h := p.handles[p.count]
		h.target = t
		h.at = Vector3.Add(origin, Vector3.New(at.X, at.Y, at.Z))
		h.px, _ = v.project(h.at)
		p.count++
	}
	controls, _ := ce.body.critter.ComputeShape()
	for i, at := range controls {
		add(pullTarget{kind: pullBone, index: i}, at)
	}
	for i, leg := range ce.body.critter.LegsView() {
		for side := range 2 {
			knee, foot := leg.Knee, leg.Foot
			if side == 1 {
				knee.X, foot.X = -knee.X, -foot.X
			}
			add(pullTarget{kind: pullLeg, index: i, joint: critter.LegKnee, side: side}, knee)
			add(pullTarget{kind: pullLeg, index: i, joint: critter.LegFoot, side: side}, foot)
		}
	}
	for _, h := range p.handles[p.count:] {
		h.glow, h.swell = 0, 0
		ce.drawPull(h, v, 0, 0)
	}
}

// hoopPoint is a point of the hoop round bone i, a little off the skin,
// and the way the skin faces there.
func (ce *CritterEditor) hoopPoints(i int, v *screenView) (points, outward [hoopSegments + 1]Vector3.XYZ) {
	centre, n, b, radius := ce.body.critter.Section(i)
	origin := Vector3.Add(ce.body.mesh.AsNode3D().GlobalPosition(), Vector3.New(centre.X, centre.Y, centre.Z))
	r := Float.X(radius) + pullLift*v.unit*v.perPixel(origin)
	for k := range points {
		sin, cos := math.Sincos(2 * math.Pi * float64(k) / hoopSegments)
		out := Vector3.Add(Vector3.MulX(Vector3.New(n.X, n.Y, n.Z), Float.X(cos)), Vector3.MulX(Vector3.New(b.X, b.Y, b.Z), Float.X(sin)))
		points[k], outward[k] = Vector3.Add(origin, Vector3.MulX(out, r)), out
	}
	return points, outward
}

// hoopNear finds where the part of bone i's hoop that faces the eye comes
// nearest the pointer.
func (ce *CritterEditor) hoopNear(i int, v *screenView) (at Vector3.XYZ, dist Float.X) {
	points, outward := ce.hoopPoints(i, v)
	dist = 1e6
	for k := range hoopSegments {
		if Vector3.Dot(outward[k], Vector3.Sub(v.eye.Origin, points[k])) < -0.02*Vector3.Length(Vector3.Sub(v.eye.Origin, points[k])) {
			continue // round the back
		}
		a, da := v.project(points[k])
		b, db := v.project(points[k+1])
		if da < 1e-3 || db < 1e-3 {
			continue
		}
		ab := Vector2.Sub(b, a)
		f := Float.X(0)
		if l := Vector2.Dot(ab, ab); l > 0 {
			f = min(max(Vector2.Dot(Vector2.Sub(v.mouse, a), ab)/l, 0), 1)
		}
		if d := Vector2.Distance(v.mouse, Vector2.Add(a, Vector2.MulX(ab, f))); d < dist {
			dist, at = d, Vector3.Add(points[k], Vector3.MulX(Vector3.Sub(points[k+1], points[k]), f))
		}
	}
	return at, dist
}

// pointerOnPart reports whether the pointer is on a placed part, which a
// click selects.
func (ce *CritterEditor) pointerOnPart(v *screenView) bool {
	if len(ce.partToEntity) == 0 {
		return false
	}
	to := Vector3.Add(v.eye.Origin, Vector3.MulX(v.direction, 1000))
	hit := ce.AsNode3D().GetWorld3d().DirectSpaceState().IntersectRay(
		PhysicsRayQueryParameters3D.CreateOptions(v.eye.Origin, to, int(^uint32(1<<1)), nil))
	node, ok := Object.As[Node3D.Instance](hit.Collider)
	if !ok {
		return false
	}
	_, _, part := ce.EntityForNode(node)
	return part
}

// findPull works out what the pointer is over, and how far it is from the
// body (negative inside).
func (ce *CritterEditor) findPull(v *screenView) (outside Float.X) {
	p := &ce.pull
	p.hovering = false
	best := pullPick * v.unit
	outside = 1e6
	for _, h := range p.handles[:p.count] {
		d := Vector2.Distance(h.px, v.mouse)
		if d < best {
			best, p.hover, p.hovering = d, h.target, true
		}
		if h.target.kind == pullBone {
			_, _, _, r := ce.body.critter.Section(h.target.index)
			d -= Float.X(r) / v.perPixel(h.at)
		}
		outside = min(outside, d)
	}
	if outside > pullReach*v.unit {
		return outside // nowhere near a hoop either
	}
	// The hoop that shows is the one nearest the pointer; the one showing
	// keeps its place against a near tie.
	showing, nearest, reach := p.hoopBone, Float.X(1e6), Float.X(1e6)
	for i := range ce.body.critter.BoneCount() {
		at, d := ce.hoopNear(i, v)
		score := d
		if i != showing {
			score += 6 * v.unit
		}
		if score < nearest {
			nearest, reach, p.hoopBone, p.grip.at = score, d, i, at
		}
	}
	if !p.hovering && reach < pullGrip*v.unit {
		p.hover, p.hovering = pullTarget{kind: pullHoop, index: p.hoopBone}, true
	}
	if p.hovering && ce.pointerOnPart(v) {
		p.hovering = false
	}
	return outside
}

// sameView reports whether the camera has stayed put, give or take the
// rounding of a rig that is set anew every frame.
func sameView(a, b Transform3D.BasisOrigin) bool {
	const still = 1e-3
	return Vector3.Distance(a.Origin, b.Origin) < still &&
		Vector3.Distance(a.Basis.X, b.Basis.X) < still && Vector3.Distance(a.Basis.Z, b.Basis.Z) < still
}

func easeToward(value *float32, target, rate, dt float32) {
	*value += (target - *value) * (1 - float32(math.Exp(float64(-rate*dt))))
	if d := target - *value; d < 0.004 && d > -0.004 {
		*value = target
	}
}

// updatePull runs every frame: it feeds a drag in progress and brings the
// handles up or lets them go.
func (ce *CritterEditor) updatePull(dt float32) {
	p := &ce.pull
	if !ce.pullable() {
		if p.dragging {
			ce.endPull()
		}
		if p.container != Node3D.Nil {
			ce.hidePull()
		}
		return
	}
	dt = min(dt, 0.1)
	v := ce.screenView()
	turning := !sameView(v.eye, p.camera)
	p.camera = v.eye
	if v.mouse != p.mouse {
		p.mouse, p.mouseAt = v.mouse, time.Now()
	}

	ce.ensurePull()
	ce.layoutPull(&v)
	if p.dragging {
		ce.dragPull(&v)
		ce.layoutPull(&v)
		p.hover, p.hovering = p.drag, true
	}

	outside := Float.X(1e6)
	covered := false
	if !p.dragging {
		if over := Viewport.Get(ce.AsNode()).GuiGetHoveredControl(); over != Control.Nil {
			covered = over.MouseFilter() == Control.MouseFilterStop
		}
		if turning || covered || Input.IsMouseButtonPressed(Input.MouseButtonMiddle) {
			p.hovering = false
		} else {
			outside = ce.findPull(&v)
		}
	}

	show := float32(0)
	switch {
	case p.dragging || p.hovering:
		show, p.glimpse = 1, 0
	case p.glimpse > 0:
		show = 1
		p.glimpse -= dt
	case outside < pullReach*v.unit && time.Since(p.mouseAt) < pullRest:
		show = 1
	}
	calm := show
	if p.glimpse > 0 {
		calm = 0
	}
	easeToward(&p.still, calm, 6, dt)

	visible := false
	for _, h := range p.handles[:p.count] {
		on := p.hovering && h.target == p.hover
		glow, swell := float32(0), float32(0)
		if show > 0 {
			switch {
			case on:
				glow, swell = 1, 1
			case p.dragging:
				// What comes along stays lit; the rest steps back.
				glow = 0.12
				if p.drag.kind == pullBone && h.target.kind == pullBone && boneFollows(h.target.index, p.drag.index, len(p.startBone)) {
					glow = 0.85
				}
				if p.drag.kind == pullLeg && h.target.index == p.drag.index && h.target.kind == pullLeg && h.target.joint == p.drag.joint {
					glow = 0.85 // the other side's twin
				}
			case p.glimpse > 0:
				glow = 1
			default:
				d := float32(Vector2.Distance(h.px, v.mouse) / (pullNearBy * v.unit))
				glow = 0.35 + 0.65*min(max(1.5-d, 0), 1)
			}
		}
		easeToward(&h.glow, glow, 12, dt)
		easeToward(&h.swell, swell, 18, dt)
		visible = visible || h.glow > 0
		ce.drawPull(h, &v, pullDot*(0.45+0.55*h.glow+0.4*h.swell), -1)
	}

	// The hoop: faint near a joint, bright when it can be taken.
	hoop := float32(0)
	held := p.hovering && p.hover.kind == pullHoop
	switch {
	case held:
		hoop, p.hoopBone = 1, p.hover.index
	case p.dragging || p.hovering && p.hover.kind == pullLeg || show == 0 || p.glimpse > 0:
	default:
		hoop = 0.4
	}
	easeToward(&p.hoopGlow, hoop, 14, dt)
	visible = visible || p.hoopGlow > 0
	ce.drawHoop(&v, held)

	p.container.SetVisible(visible)
}

// opacity turns visibility into alpha. A handle steps back mostly by
// getting smaller: skin in the light is many times brighter than white, so
// it drowns anything that is at all see-through.
func opacity(glow float32) float32 {
	rest := 1 - glow
	return 1 - rest*rest*rest*rest*rest*rest
}

func (ce *CritterEditor) drawPull(h *pullHandle, v *screenView, radius, axis float32) {
	if h.glow == 0 {
		if h.shown {
			h.node.AsNode3D().SetVisible(false)
			h.shown = false
		}
		return
	}
	if !h.shown {
		h.node.AsNode3D().SetVisible(true)
		h.shown = true
	}
	colour := pullColour
	if ce.pull.dragging && h.swell > 0.5 {
		colour = pullHeld
	}
	if h.colour != colour {
		h.colour = colour
		h.mat.SetShaderParameter("tint", colour)
	}
	h.node.AsNode3D().SetGlobalPosition(h.at)
	h.mat.SetShaderParameter("alpha", opacity(h.glow))
	h.mat.SetShaderParameter("half_px", float32(pullQuad*v.unit))
	h.mat.SetShaderParameter("dot_size", radius/pullQuad)
	h.mat.SetShaderParameter("arrows", h.swell)
	h.mat.SetShaderParameter("axis", axis)
}

func (ce *CritterEditor) drawHoop(v *screenView, held bool) {
	p := &ce.pull
	grip := float32(0)
	if held {
		grip = 1
	}
	p.grip.glow, p.grip.swell = min(p.hoopGlow, grip), min(p.hoopGlow, grip)
	if p.hoopLine.AsMesh().GetSurfaceCount() > 0 {
		p.hoopLine.ClearSurfaces()
	}
	if p.hoopGlow == 0 || p.hoopBone >= ce.body.critter.BoneCount() {
		p.grip.glow = 0
		ce.drawPull(p.grip, v, 0, 0)
		return
	}
	points, _ := ce.hoopPoints(p.hoopBone, v)
	p.hoopLine.SurfaceBegin(Mesh.PrimitiveTriangleStrip)
	for k, at := range points {
		// Across the line and the line of sight, so it faces the eye.
		along := Vector3.Sub(points[min(k+1, hoopSegments)], points[max(k-1, 0)])
		if k == 0 || k == hoopSegments {
			along = Vector3.Sub(points[1], points[hoopSegments-1])
		}
		across := Vector3.Normalized(Vector3.Cross(along, Vector3.Sub(v.eye.Origin, at)))
		across = Vector3.MulX(across, pullLine*v.unit*v.perPixel(at)*Float.X(0.6+0.4*p.hoopGlow))
		p.hoopLine.SurfaceSetUv(Vector2.New(0, 0))
		p.hoopLine.SurfaceAddVertex(Vector3.Add(at, across))
		p.hoopLine.SurfaceSetUv(Vector2.New(0, 1))
		p.hoopLine.SurfaceAddVertex(Vector3.Sub(at, across))
	}
	p.hoopLine.SurfaceEnd()
	colour := pullColour
	if p.dragging {
		colour = pullHeld
	}
	p.hoopMat.SetShaderParameter("tint", colour)
	p.hoopMat.SetShaderParameter("alpha", opacity(p.hoopGlow))

	if held {
		// The arrows ride the hoop where the pointer is, along the way
		// that makes it wider.
		if p.dragging {
			p.grip.at, _ = ce.hoopNear(p.hoopBone, v)
		}
		centre, _ := ce.pullPoint(pullTarget{kind: pullBone, index: p.hoopBone})
		from, _ := v.project(centre)
		to, _ := v.project(p.grip.at)
		angle := math.Atan2(float64(to.Y-from.Y), float64(to.X-from.X))
		if angle < 0 {
			angle += math.Pi // a pair of arrows is the same turned about
		}
		ce.drawPull(p.grip, v, 0, float32(angle))
	} else {
		p.grip.glow = 0
		ce.drawPull(p.grip, v, 0, 0)
	}
}

// pullUnhandledInput takes hold of a handle and lets it go. It reports
// whether the click was its own.
func (ce *CritterEditor) pullUnhandledInput(event InputEvent.Instance) bool {
	mev, ok := Object.As[InputEventMouseButton.Instance](event)
	if !ok || mev.ButtonIndex() != Input.MouseButtonLeft {
		return false
	}
	p := &ce.pull
	if !mev.AsInputEvent().IsPressed() {
		if !p.dragging {
			return false
		}
		ce.endPull()
		Viewport.Get(ce.AsNode()).SetInputAsHandled()
		return true
	}
	if p.dragging || !ce.pullable() {
		return false
	}
	// Looked up afresh: a finger comes down without having hovered.
	v := ce.screenView()
	ce.ensurePull()
	ce.layoutPull(&v)
	ce.findPull(&v)
	if !p.hovering || !ce.startPull(&v) {
		return false
	}
	Viewport.Get(ce.AsNode()).SetInputAsHandled()
	return true
}

func (ce *CritterEditor) startPull(v *screenView) bool {
	p := &ce.pull
	at, ok := ce.pullPoint(p.hover)
	if !ok {
		return false
	}
	c := ce.body.critter
	p.startBone = p.startBone[:0]
	switch p.hover.kind {
	case pullBone:
		for _, b := range c.BonesView() {
			p.startBone = append(p.startBone, b.Pos)
		}
	case pullHoop:
		b, _ := c.BoneAt(p.hover.index)
		p.startSize = b.Radius
	case pullLeg:
		p.startAt = c.LegsView()[p.hover.index].Knee
		if p.hover.joint == critter.LegFoot {
			p.startAt = c.LegsView()[p.hover.index].Foot
		}
	}
	// Seen from the side a joint moves in the critter's plane of symmetry.
	// From the front, or from above, that plane is edge on, so it follows
	// the pointer across the screen instead.
	p.normal = Vector3.New(1, 0, 0)
	if Float.Abs(v.eye.Basis.Z.X) < 0.35 {
		p.normal = v.eye.Basis.Z
	}
	p.startPx = v.mouse
	if p.startHit, ok = IntersectRayPlane(v.eye.Origin, v.direction, at, p.normal); !ok {
		return false
	}
	p.drag, p.dragging, p.moved = p.hover, true, false
	ce.lastEditAt = time.Now()
	return true
}

func (ce *CritterEditor) dragPull(v *screenView) {
	p := &ce.pull
	at, ok := ce.pullPoint(p.drag)
	if !ok {
		ce.endPull() // somebody else took the bone or the leg away
		return
	}
	if !p.moved {
		if Vector2.Distance(v.mouse, p.startPx) < Float.X(dragActivatePixels)*v.unit {
			return
		}
		p.moved = true
		ce.body.SetLiveDeform(true)
	}
	ce.lastEditAt = time.Now()
	if p.drag.kind == pullHoop {
		centre, _ := v.project(at)
		grown := Vector2.Distance(v.mouse, centre) - Vector2.Distance(p.startPx, centre)
		r := max(p.startSize+float32(grown*v.perPixel(at)), 0.02)
		ce.dragEmit(fmt.Sprintf("bone/%d/r", p.drag.index), r)
		return
	}
	hit, ok := IntersectRayPlane(v.eye.Origin, v.direction, p.startHit, p.normal)
	if !ok {
		return
	}
	d := Vector3.Sub(hit, p.startHit)
	if p.drag.kind == pullBone {
		if len(p.startBone) != ce.body.critter.BoneCount() {
			ce.endPull() // the spine grew or shrank under us
			return
		}
		from := p.startBone[p.drag.index]
		ce.dragBoneTo(p.drag.index, p.startBone, from.Y+float32(d.Y), from.Z+float32(d.Z))
		return
	}
	ce.body.PauseRebuild()
	defer ce.body.ResumeRebuild()
	prefix := fmt.Sprintf("leg/%d/%s/", p.drag.index, legJointName(p.drag.joint))
	if p.normal.X != 1 {
		// Only the near side is stored; the other is its reflection.
		x := float32(d.X)
		if p.drag.side == 1 {
			x = -x
		}
		ce.dragEmit(prefix+"x", max(p.startAt.X+x, 0))
	}
	ce.dragEmit(prefix+"y", p.startAt.Y+float32(d.Y))
	ce.dragEmit(prefix+"z", p.startAt.Z+float32(d.Z))
}

func (ce *CritterEditor) endPull() {
	ce.pull.dragging = false
	ce.flushDragEmits()
}
