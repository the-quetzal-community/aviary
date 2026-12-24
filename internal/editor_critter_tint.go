package internal

import (
	"time"

	"graphics.gd/classdb/Engine"
	"graphics.gd/classdb/Node3D"
	"graphics.gd/variant/Color"
	"graphics.gd/variant/Float"
)

// Painting parts. In the material mode the picker's first colour is the
// BODY's — unless a part is selected, in which case it is that part's, and
// its mirrored twin's with it. The selection outline is the cue for which. Dragging a
// part back to plain white clears its colour, so it returns to the look
// it shipped with (or, for a horn or fin, to following the skin).

// tintTarget is the selected part the colour sliders would paint.
func (ce *CritterEditor) tintTarget() (Node3D.ID, bool) {
	if ce.workbench == nil || ce.spineEdit || ce.control != nil {
		return 0, false
	}
	node, ok := ce.workbench.selectedNode()
	if !ok {
		return 0, false
	}
	id := Node3D.ID(node.ID())
	_, ok = ce.body.partAnchors[id]
	return id, ok
}

// tintComponent maps a colour slider tab to its HSV component.
func tintComponent(tab string) (int, bool) {
	switch tab {
	case "editing/hue":
		return 0, true
	case "editing/sat":
		return 1, true
	case "editing/shade":
		return 2, true
	}
	return 0, false
}

// partHSV is the part's colour as the three slider values (hue,
// saturation, shade). It is remembered per part rather than derived from
// the stored RGB each time, so the hue survives a trip through grey.
func (ce *CritterEditor) partHSV(id Node3D.ID) [3]float32 {
	tint := ce.body.partAnchors[id].Tint
	if v, ok := ce.tintHSV[id]; ok {
		// Unless the part has been recoloured since: an undo, a peer.
		worn := tint
		if worn.A == 0 {
			worn = Color.RGBA{R: 1, G: 1, B: 1, A: 1}
		}
		c := hsv(v[0], v[1], 1-v[2])
		if max(Float.Abs(c.R-worn.R), Float.Abs(c.G-worn.G), Float.Abs(c.B-worn.B)) < 0.01 {
			return v
		}
	}
	if tint.A == 0 {
		return [3]float32{} // uncoloured = white = all sliders at zero
	}
	h, s, v := rgbToHSV(tint)
	return [3]float32{h, s, 1 - v}
}

// tintSliderConfig reports the slider position for a colour tab when a
// part is selected.
func (ce *CritterEditor) tintSliderConfig(tab string) (float64, bool) {
	component, ok := tintComponent(tab)
	if !ok {
		return 0, false
	}
	id, ok := ce.tintTarget()
	if !ok {
		return 0, false
	}
	return float64(ce.partHSV(id)[component]), true
}

// tintSliderHandle paints the selected part from a colour slider. It
// reports false when there is no part to paint, so the slider falls
// through to the body's skin.
func (ce *CritterEditor) tintSliderHandle(tab string, value float64, commit bool) bool {
	component, ok := tintComponent(tab)
	if !ok {
		return false
	}
	id, ok := ce.tintTarget()
	if !ok {
		return false
	}
	state := ce.partHSV(id)
	state[component] = float32(value)
	ce.paintPart(id, state, commit)
	return true
}

// skinColour is one of the two colours the picker shows, as hue, saturation
// and shade (0 light, 1 dark): the body's, or for the first the selected
// part's.
func (ce *CritterEditor) skinColour(which int) (colour [3]float32) {
	if which == 0 {
		if id, ok := ce.tintTarget(); ok {
			return ce.partHSV(id)
		}
	}
	if ce.body.critter == nil {
		return colour
	}
	for i, weight := range skinColourWeights[which] {
		colour[i] = ce.body.critter.Weight(weight)
	}
	colour[2] += skinShadeOffset[which]
	return colour
}

// paintColour sets the colour skinColour reads, as one step to undo.
func (ce *CritterEditor) paintColour(which int, colour [3]float32, commit bool) {
	if !commit && time.Since(ce.last_slider_sculpt) < time.Second/10 {
		return
	}
	ce.last_slider_sculpt = time.Now()
	if which == 0 {
		if id, ok := ce.tintTarget(); ok {
			ce.paintPart(id, colour, commit)
			return
		}
	}
	colour[2] -= skinShadeOffset[which]
	var names []string
	var values []float64
	for i, weight := range skinColourWeights[which] {
		// Leave alone what neither changes nor changed during this drag.
		if _, dragging := ce.sliderFrom[weight]; !dragging && ce.body.critter != nil && ce.body.critter.Weight(weight) == colour[i] {
			continue
		}
		names = append(names, weight)
		values = append(values, float64(colour[i]))
	}
	if ce.recorder == nil {
		for i, name := range names {
			ce.applySlider(name, Float.X(values[i]))
		}
		return
	}
	ce.emitWeights(names, values, commit)
}

// paintPart gives a part, and its mirrored twin with it, a colour.
func (ce *CritterEditor) paintPart(id Node3D.ID, state [3]float32, commit bool) {
	if ce.tintHSV == nil {
		ce.tintHSV = make(map[Node3D.ID][3]float32)
	}
	ce.tintHSV[id] = state
	var colour Color.RGBA // zero: uncoloured
	if state[1] > 0 || state[2] > 0 {
		colour = hsv(state[0], state[1], 1-state[2])
	}
	ids := []Node3D.ID{id}
	if twin, ok := ce.mirrorTwin(id); ok {
		ids = append(ids, twin)
		ce.tintHSV[twin] = state
	}
	if ce.tintBefore == nil {
		// First event of this drag: the anchors to undo back to.
		ce.tintBefore = make(map[Node3D.ID]PartAnchor, len(ids))
		for _, id := range ids {
			ce.tintBefore[id] = ce.body.partAnchors[id]
		}
	}
	after := make(map[Node3D.ID]PartAnchor, len(ids))
	for _, id := range ids {
		anchor := ce.body.partAnchors[id]
		anchor.Tint = colour
		after[id] = anchor
		change, recorded := ce.partChange(id, anchor)
		if !recorded {
			ce.body.SetPartAnchor(id, anchor) // single-user dev: apply directly
			continue
		}
		change.Commit = commit
		if err := ce.recorder.publishChange(change); err != nil && commit {
			Engine.Raise(err)
		}
	}
	if commit {
		ce.recordPartEdit(ce.tintBefore, after)
		ce.tintBefore = nil
	}
}
