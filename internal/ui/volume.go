package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// volumeSettings is the Volume card in Settings: the level of everything,
// and of the timer's chimes, the music and the ambient sounds within it.
// A change is heard as the slider moves and saved when it is let go.
type volumeSettings struct {
	u    *UI
	rows []volumeRow
	obj  fyne.CanvasObject
}

type volumeRow struct {
	name   string
	field  func(*model.Settings) *int
	slider *widget.Slider
	value  *widget.Label
}

func newVolumeSettings(u *UI) *volumeSettings {
	v := &volumeSettings{u: u}
	v.rows = []volumeRow{
		{name: "Master", field: func(st *model.Settings) *int { return &st.VolumeMaster }},
		{name: "Timer chimes", field: func(st *model.Settings) *int { return &st.VolumeChimes }},
		{name: "Music", field: func(st *model.Settings) *int { return &st.VolumeMusic }},
		{name: "Sounds", field: func(st *model.Settings) *int { return &st.VolumeSounds }},
	}
	var items []*widget.FormItem
	for i := range v.rows {
		r := &v.rows[i]
		r.slider = widget.NewSlider(0, 100)
		r.slider.Step = 5
		r.value = widget.NewLabel("")
		r.slider.OnChanged = func(x float64) {
			r.value.SetText(percent(int(x)))
			st := u.svc.Settings()
			*r.field(&st) = int(x)
			u.applyVolume(st) // heard at once
		}
		r.slider.OnChangeEnded = func(x float64) {
			st := u.svc.Settings()
			if *r.field(&st) == int(x) {
				return
			}
			*r.field(&st) = int(x)
			showErr(u.w, u.svc.SaveSettings(st, ""))
		}
		items = append(items, widget.NewFormItem(r.name,
			container.NewBorder(nil, nil, nil, container.NewGridWrap(fyne.NewSize(56, 36), r.value), r.slider)))
	}
	help := widget.NewLabel("Master sets how loud No-Game is; the others are within it. The music player's own " +
		"volume and each sound's on Home are within these too.")
	help.Wrapping = fyne.TextWrapWord
	help.Importance = widget.LowImportance
	items = append(items, widget.NewFormItem("", help))
	v.obj = widget.NewForm(items...)
	v.refresh()
	return v
}

// refresh shows the saved levels.
func (v *volumeSettings) refresh() {
	st := v.u.svc.Settings()
	for _, r := range v.rows {
		n := *r.field(&st)
		r.slider.Value = float64(n)
		r.slider.Refresh()
		r.value.SetText(percent(n))
	}
}

func percent(n int) string { return fmt.Sprintf("%d%%", n) }

// applyVolume sets the player's levels from st.
func (u *UI) applyVolume(st model.Settings) {
	if u.sound == nil {
		return
	}
	pct := func(n int) float64 { return float64(n) / 100 }
	u.sound.SetLevels(pct(st.VolumeMaster), pct(st.VolumeChimes), pct(st.VolumeMusic), pct(st.VolumeSounds))
}
