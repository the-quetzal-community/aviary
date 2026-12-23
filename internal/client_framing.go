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

// frameSubject points the camera at a subject, given as balls in world
// space, from a three-quarter view and at the distance where it fills the
// screen. It only sets the rig's usual parts (the point it orbits, the
// lens's height, the camera's distance), so every camera control carries on
// from there. In XR the headset is the camera, and is left alone.
func (world *Client) frameSubject(balls []critter.Ball) {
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
	world.FocalPoint.Lens.AsNode3D().SetRotation(Euler.Radians{})
	world.FocalPoint.Lens.Camera.AsNode3D().SetPosition(Vector3.MulX(home, max(frameNearest, Float.X(distance))))
}
