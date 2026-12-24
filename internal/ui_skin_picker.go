package internal

import (
	"graphics.gd/classdb/Control"
	"graphics.gd/classdb/GridContainer"
	"graphics.gd/classdb/HBoxContainer"
	"graphics.gd/classdb/HSlider"
	"graphics.gd/classdb/Image"
	"graphics.gd/classdb/ImageTexture"
	"graphics.gd/classdb/Input"
	"graphics.gd/classdb/InputEvent"
	"graphics.gd/classdb/InputEventMouse"
	"graphics.gd/classdb/InputEventMouseButton"
	"graphics.gd/classdb/MarginContainer"
	"graphics.gd/classdb/Panel"
	"graphics.gd/classdb/Range"
	"graphics.gd/classdb/StyleBoxEmpty"
	"graphics.gd/classdb/StyleBoxFlat"
	"graphics.gd/classdb/Texture2D"
	"graphics.gd/classdb/TextureRect"
	"graphics.gd/classdb/VBoxContainer"
	"graphics.gd/classdb/Viewport"
	"graphics.gd/variant/Color"
	"graphics.gd/variant/Float"
	"graphics.gd/variant/Object"
	"graphics.gd/variant/Vector2"
)

// SkinPicker is the critter's whole skin on one sheet of the explorer: the
// two skin colours, a chart of swatches to set the chosen one from, its hue,
// saturation and shade to tune it by, and the sliders for everything that is
// not a colour. It holds no state of its own beyond what is in hand: every
// frame it shows what the critter wears, so an undo, a peer's change or
// another selected part turns up by itself.
type SkinPicker struct {
	MarginContainer.Extension[SkinPicker]

	critter *CritterEditor

	wells  [2]StyleBoxFlat.Instance // the two colours; the chosen one is ringed
	chart  Control.Instance
	cells  []StyleBoxFlat.Instance
	ramps  [3]TextureRect.Instance
	tuning [3]HSlider.Instance // hue, saturation, shade of the chosen colour
	others []skinRow

	chosen  int  // which colour the chart and the ramps set
	part    bool // a part is selected, and the first well holds its colour
	knob    Texture2D.Instance
	overrun Float.X     // how far the explorer runs past the screen's edge
	pressed bool        // a press on the chart is being dragged over it
	pending func()      // commits what is in hand once the button is let go
	inHand  *[3]float32 // the chosen colour while it is being set
	shown   skinShown
	drawn   bool
}

// skinRow is one of the sliders that is not a colour.
type skinRow struct {
	skinSlider
	slider HSlider.Instance
}

// skinShown is what the sheet last drew.
type skinShown struct {
	colours [2][3]float32
	chosen  int
}

const (
	swatchHues  = 12
	swatchCols  = swatchHues + 1 // the first column is greys
	swatchRound = 10
	knobSize    = 68
	sheetMargin = 28
)

// swatchTones are the rows of the chart, as saturation and value, from pale
// to dark; swatchGreys is the first column.
var (
	swatchTones = [...][2]float32{{0.3, 1}, {0.85, 0.95}, {0.45, 0.65}, {0.8, 0.55}, {0.75, 0.28}}
	swatchGreys = [len(swatchTones)]float32{1, 0.78, 0.55, 0.32, 0.1}
)

// swatchAt is the hue, saturation and shade of a swatch. A grey keeps the
// hue it is given, so that raising its saturation brings the colour back.
func swatchAt(col, row int, hue float32) [3]float32 {
	if col == 0 {
		return [3]float32{hue, 0, 1 - swatchGreys[row]}
	}
	tone := swatchTones[row]
	return [3]float32{float32(col-1) / swatchHues, tone[0], 1 - tone[1]}
}

// sameSwatch reports whether two colours look the same.
func sameSwatch(a, b [3]float32) bool {
	x, y := hsv(a[0], a[1], 1-a[2]), hsv(b[0], b[1], 1-b[2])
	return max(Float.Abs(x.R-y.R), Float.Abs(x.G-y.G), Float.Abs(x.B-y.B)) < 0.01
}

func (p *SkinPicker) Ready() {
	// The usual knob, small enough for sliders this close together.
	knob := LoadSync[Texture2D.Instance]("res://ui/slider.png").GetImage()
	knob.Resize(knobSize, knobSize)
	p.knob = ImageTexture.CreateFromImage(knob).AsTexture2D()
	for _, side := range []string{"margin_left", "margin_right"} {
		p.AsControl().AddThemeConstantOverride(side, sheetMargin)
	}
	for _, side := range []string{"margin_top", "margin_bottom"} {
		p.AsControl().AddThemeConstantOverride(side, 18)
	}
	sheet := HBoxContainer.New()
	sheet.AsControl().AddThemeConstantOverride("separation", 36)
	p.AsNode().AddChild(sheet.AsNode())

	wells := VBoxContainer.New()
	wells.AsControl().AddThemeConstantOverride("separation", 14)
	wells.AsControl().SetCustomMinimumSize(Vector2.New(100, 0))
	for i := range p.wells {
		// Square and round, as the two colours have always been told apart.
		round := swatchRound
		if i == 1 {
			round = 4096
		}
		well := swatchPanel(&p.wells[i], round)
		well.AsControl().SetMouseFilter(Control.MouseFilterStop)
		well.AsControl().OnGuiInput(func(event InputEvent.Instance) {
			if mb, ok := Object.As[InputEventMouseButton.Instance](event); ok && mb.ButtonIndex() == Input.MouseButtonLeft && mb.AsInputEvent().IsPressed() {
				p.chosen = i
			}
		})
		wells.AsNode().AddChild(well.AsNode())
	}
	sheet.AsNode().AddChild(wells.AsNode())

	chart := GridContainer.New()
	chart.SetColumns(swatchCols)
	chart.AsControl().AddThemeConstantOverride("h_separation", 6)
	chart.AsControl().AddThemeConstantOverride("v_separation", 6)
	chart.AsControl().SetSizeFlagsHorizontal(Control.SizeExpandFill)
	chart.AsControl().SetSizeFlagsStretchRatio(1.5)
	chart.AsControl().SetMouseFilter(Control.MouseFilterStop)
	chart.AsControl().OnGuiInput(p.chartInput)
	p.chart = chart.AsControl()
	p.cells = make([]StyleBoxFlat.Instance, swatchCols*len(swatchTones))
	for i := range p.cells {
		cell := swatchPanel(&p.cells[i], swatchRound)
		c := swatchAt(i%swatchCols, i/swatchCols, 0)
		p.cells[i].SetBgColor(hsv(c[0], c[1], 1-c[2]))
		chart.AsNode().AddChild(cell.AsNode())
	}
	sheet.AsNode().AddChild(chart.AsNode())

	tuning := VBoxContainer.New()
	tuning.AsControl().SetSizeFlagsHorizontal(Control.SizeExpandFill)
	for i := range p.tuning {
		row := Control.New()
		row.SetSizeFlagsVertical(Control.SizeExpandFill)
		ramp := TextureRect.New()
		ramp.SetExpandMode(TextureRect.ExpandIgnoreSize)
		ramp.AsControl().SetMouseFilter(Control.MouseFilterIgnore)
		ramp.AsControl().SetAnchorsPreset(Control.PresetFullRect)
		// The band runs where the middle of the knob does.
		ramp.AsControl().SetOffsetLeft(knobSize / 2).SetOffsetRight(-knobSize / 2).SetOffsetTop(22).SetOffsetBottom(-22)
		row.AsNode().AddChild(ramp.AsNode())
		slider := p.slider(0, 1, 0.005, func(value float64, commit bool) {
			colour := p.colour(p.chosen)
			colour[i] = float32(value)
			p.paint(colour, commit)
		})
		slider.AsControl().SetAnchorsPreset(Control.PresetFullRect)
		slider.AsControl().AddThemeStyleboxOverride("slider", StyleBoxEmpty.New().AsStyleBox())
		row.AsNode().AddChild(slider.AsNode())
		tuning.AsNode().AddChild(row.AsNode())
		p.ramps[i], p.tuning[i] = ramp, slider
	}
	sheet.AsNode().AddChild(tuning.AsNode())

	others := GridContainer.New()
	others.SetColumns(4)
	others.AsControl().AddThemeConstantOverride("h_separation", 20)
	others.AsControl().SetSizeFlagsHorizontal(Control.SizeExpandFill)
	others.AsControl().SetSizeFlagsStretchRatio(2.6)
	for _, s := range skinSliders {
		if s.colour {
			continue
		}
		row := HBoxContainer.New()
		row.AsControl().SetSizeFlagsHorizontal(Control.SizeExpandFill)
		row.AsControl().SetSizeFlagsVertical(Control.SizeExpandFill)
		icon := TextureRect.New()
		icon.SetExpandMode(TextureRect.ExpandIgnoreSize)
		icon.SetStretchMode(TextureRect.StretchKeepAspectCovered)
		icon.AsControl().SetCustomMinimumSize(Vector2.New(90, 0))
		icon.SetTexture(skinTabIcon(p.critter.body.critter, s.tab, icon.AsNode()))
		slider := p.slider(s.min, s.max, s.step, func(value float64, commit bool) {
			p.critter.SliderHandle(ModeMaterial, s.tab, value, commit)
		})
		slider.AsControl().SetSizeFlagsHorizontal(Control.SizeExpandFill)
		slider.AsControl().SetSizeFlagsVertical(Control.SizeFill)
		row.AsNode().AddChild(icon.AsNode())
		row.AsNode().AddChild(slider.AsNode())
		others.AsNode().AddChild(row.AsNode())
		p.others = append(p.others, skinRow{s, slider})
	}
	sheet.AsNode().AddChild(others.AsNode())
	p.sync()
}

// swatchPanel is a rounded block of colour, drawn by the style box it leaves
// in style, which ignores the pointer.
func swatchPanel(style *StyleBoxFlat.Instance, round int) Panel.Instance {
	*style = StyleBoxFlat.New()
	style.SetCornerRadiusAll(round)
	panel := Panel.New()
	panel.AsControl().AddThemeStyleboxOverride("panel", style.AsStyleBox())
	panel.AsControl().SetMouseFilter(Control.MouseFilterIgnore)
	panel.AsControl().SetSizeFlagsHorizontal(Control.SizeExpandFill)
	panel.AsControl().SetSizeFlagsVertical(Control.SizeExpandFill)
	return panel
}

// slider makes a slider that previews through set while it is dragged and
// commits once, when it is let go.
func (p *SkinPicker) slider(from, upto, step float64, set func(value float64, commit bool)) HSlider.Instance {
	slider := HSlider.New()
	for _, state := range []string{"grabber", "grabber_highlight"} {
		slider.AsControl().AddThemeIconOverride(state, p.knob)
	}
	exact := HSlider.Advanced(slider).AsRange()
	exact.SetMin(from)
	exact.SetMax(upto)
	exact.SetStep(step)
	Range.Instance(exact).OnValueChanged(func(Float.X) {
		value := exact.GetValue()
		p.pending = func() { set(value, true) }
		set(value, false)
	})
	return slider
}

func (p *SkinPicker) chartInput(event InputEvent.Instance) {
	if mb, ok := Object.As[InputEventMouseButton.Instance](event); ok {
		if mb.ButtonIndex() != Input.MouseButtonLeft {
			return
		}
		p.pressed = mb.AsInputEvent().IsPressed()
	}
	if !p.pressed {
		return
	}
	mouse, ok := Object.As[InputEventMouse.Instance](event)
	if !ok {
		return
	}
	at, size := mouse.Position(), p.chart.Size()
	col := min(max(int(at.X/size.X*swatchCols), 0), swatchCols-1)
	row := min(max(int(at.Y/size.Y*Float.X(len(swatchTones))), 0), len(swatchTones)-1)
	now := p.colour(p.chosen)
	if colour := swatchAt(col, row, now[0]); colour != now {
		p.paint(colour, false)
		p.pending = func() { p.paint(colour, true) }
	}
}

// colour is one of the two colours as hue, saturation and shade: the one in
// hand, or what the critter wears.
func (p *SkinPicker) colour(which int) [3]float32 {
	if which == p.chosen && p.inHand != nil {
		return *p.inHand
	}
	return p.critter.skinColour(which)
}

func (p *SkinPicker) paint(colour [3]float32, commit bool) {
	p.inHand = &colour
	p.critter.paintColour(p.chosen, colour, commit)
}

func (p *SkinPicker) Process(Float.X) {
	if !Input.IsMouseButtonPressed(Input.MouseButtonLeft) {
		p.pressed = false
		if commit := p.pending; commit != nil {
			p.pending = nil
			commit()
			return // what was committed shows from the next frame
		}
		p.inHand = nil
	}
	p.sync()
}

// ExitTree commits what was still in hand when the sheet was taken away.
func (p *SkinPicker) ExitTree() {
	if commit := p.pending; commit != nil {
		p.pending = nil
		commit()
	}
}

// sync brings the sheet up to date with the critter.
func (p *SkinPicker) sync() {
	// The explorer is a little wider than the screen; stay inside it.
	rect := p.AsControl().GetGlobalRect()
	if scale := p.AsCanvasItem().GetGlobalTransform().X.X; scale > 0 {
		over := max((rect.Position.X+rect.Size.X-Viewport.Get(p.AsNode()).GetVisibleRect().Size.X)/scale, 0)
		if Float.Abs(over-p.overrun) > 1 {
			p.overrun = over
			p.AsControl().AddThemeConstantOverride("margin_right", sheetMargin+int(over))
		}
	}
	if _, part := p.critter.tintTarget(); part != p.part && p.inHand == nil {
		p.part = part
		if part {
			p.chosen = 0 // a part has the one colour
		}
	}
	if p.pending == nil {
		for _, row := range p.others {
			value, _, _, _ := p.critter.SliderConfig(ModeMaterial, row.tab)
			if Float.Abs(row.slider.AsRange().Value()-Float.X(value)) > Float.X(row.step) {
				row.slider.AsRange().SetValueNoSignal(Float.X(value))
			}
		}
	}
	now := skinShown{chosen: p.chosen}
	for i := range now.colours {
		now.colours[i] = p.colour(i)
	}
	if p.drawn && now == p.shown {
		return
	}
	p.shown, p.drawn = now, true
	ring, rim := Color.RGBA{R: 1, G: 0.62, B: 0.1, A: 1}, Color.RGBA{A: 0.18}
	outline := func(style StyleBoxFlat.Instance, on bool, width int) {
		if on {
			style.SetBorderColor(ring).SetBorderWidthAll(width)
		} else {
			style.SetBorderColor(rim).SetBorderWidthAll(2)
		}
	}
	for i, well := range p.wells {
		c := now.colours[i]
		well.SetBgColor(hsv(c[0], c[1], 1-c[2]))
		outline(well, i == now.chosen, 12)
	}
	c := now.colours[now.chosen]
	for i, cell := range p.cells {
		outline(cell, sameSwatch(c, swatchAt(i%swatchCols, i/swatchCols, c[0])), 7)
	}
	hues := make([]Color.RGBA, 13)
	for i := range hues {
		hues[i] = hsv(float32(i)/12, 1, 1)
	}
	for i, colours := range [3][]Color.RGBA{
		hues,
		{hsv(c[0], 0, 1-c[2]), hsv(c[0], 1, 1-c[2])},
		{hsv(c[0], c[1], 1), hsv(c[0], c[1], 0)},
	} {
		p.ramps[i].SetTexture(rampTexture(colours))
		p.tuning[i].AsRange().SetValueNoSignal(Float.X(c[i]))
	}
}

// rampTexture is a strip sweeping through colours from left to right.
func rampTexture(colours []Color.RGBA) Texture2D.Instance {
	const width = 128
	data := make([]byte, 0, width*4)
	for x := range width {
		c := sampleRamp(colours, float32(x)/(width-1))
		data = append(data, byte(c.R*255), byte(c.G*255), byte(c.B*255), 255)
	}
	return ImageTexture.CreateFromImage(Image.CreateFromData(width, 1, false, Image.FormatRgba8, data)).AsTexture2D()
}
