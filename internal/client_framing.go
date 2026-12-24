package internal

import (
	"math"

	"graphics.gd/classdb/Viewport"
	"graphics.gd/variant/Angle"
	"graphics.gd/variant/Euler"
	"graphics.gd/variant/Float"
	"graphics.gd/variant/Vector3"

	"the.quetzal.community/aviary/internal/critter"
)

const (
	// frameYaw turns the opening view a little off the front, so a face, a
	// flank and the length of the thing all show.
	frameYaw = Angle.Radians(0.9)
	// frameWide and frameTall are the share of the view the subject may
	// fill, clear of the toolbar at the side and the explorer along the
	// bottom.
	frameWide = 0.74
	frameTall = 0.62
	// frameNearest keeps the eye off a very small subject, and above the
	// height at which the camera counts as standing on the ground.
	frameNearest = Float.X(0.4)
)

// framedEditor is an editor that opens the view on what it is making.
type framedEditor interface {
	Editor
	frame()
}

// framedEditor is the editor of a subject, if it is one that frames what it
// is making.
func (world *Client) framedEditor(subject Subject) (framedEditor, bool) {
	switch subject {
	case Editing.Critter:
		return world.CritterEditor, world.CritterEditor != nil
	case Editing.Foliage:
		return world.FoliageEditor, world.FoliageEditor != nil
	case Editing.Vehicle:
		return world.VehicleEditor, world.VehicleEditor != nil
	}
	return nil, false
}

// boxBalls stands in for a box in a frameSubject call: a point at each of
// its corners, moved by origin.
func boxBalls(lo, hi, origin Vector3.XYZ) []critter.Ball {
	balls := make([]critter.Ball, 0, 8)
	for i := range 8 {
		corner := lo
		if i&1 != 0 {
			corner.X = hi.X
		}
		if i&2 != 0 {
			corner.Y = hi.Y
		}
		if i&4 != 0 {
			corner.Z = hi.Z
		}
		balls = append(balls, pointBall(Vector3.Add(corner, origin)))
	}
	return balls
}

func pointBall(p Vector3.XYZ) critter.Ball {
	return critter.Ball{At: critter.Vec3{X: float32(p.X), Y: float32(p.Y), Z: float32(p.Z)}}
}

// frameSubject points the camera at a subject, given as balls in world
// space, from a three-quarter view and at the distance where it fills the
// screen. tilt is how much further than usual to look down on it. It only sets the rig's usual parts (the point it orbits, the
// lens's height, the camera's distance), so every camera control carries on
// from there. In XR the headset is the camera, and is left alone.
func (world *Client) frameSubject(balls []critter.Ball, tilt Angle.Radians) {
	if world.xr || len(balls) == 0 {
		return
	}
	size := Viewport.Get(world.AsNode()).GetVisibleRect().Size
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	// The camera sits up and back from the lens and looks at it; keep that
	// line and slide along it.
	home := Vector3.Normalized(Vector3.New(0, 1, cameraDefaultZoom))
	sin, cos := math.Sincos(float64(frameYaw))
	turn := func(v Vector3.XYZ) critter.Vec3 {
		v = Vector3.Rotated(v, Vector3.New(1, 0, 0), -tilt)
		return critter.Vec3{
			X: float32(float64(v.X)*cos + float64(v.Z)*sin),
			Y: float32(v.Y),
			Z: float32(float64(v.Z)*cos - float64(v.X)*sin),
		}
	}
	across := Vector3.New(1, 0, 0)
	tall := math.Tan(float64(world.FocalPoint.Lens.Camera.Fov()) / 2 * math.Pi / 180)
	wide := tall * float64(size.X/size.Y)
	centre, distance := critter.Frame(balls,
		turn(across), turn(Vector3.Cross(home, across)), turn(home),
		float32(wide*frameWide), float32(tall*frameTall))

	// The height goes on the lens: terrain collision owns the focal point's.
	world.FocalPoint.AsNode3D().SetPosition(Vector3.New(centre.X, 0, centre.Z))
	world.FocalPoint.AsNode3D().SetRotation(Euler.Radians{Y: frameYaw})
	world.FocalPoint.Lens.AsNode3D().SetPosition(Vector3.New(0, centre.Y, 0))
	world.FocalPoint.Lens.AsNode3D().SetRotation(Euler.Radians{X: -tilt})
	world.FocalPoint.Lens.Camera.AsNode3D().SetPosition(Vector3.MulX(home, max(frameNearest, Float.X(distance))))
}
