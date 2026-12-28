package main

import (
	"slices"
	"testing"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

func TestApplyPinAppliesSavedConfig(t *testing.T) {
	if !platform.PinSupported() {
		t.Skip("window pinning is not supported on this platform")
	}
	prevStyle, prevExclude := platform.PinOptions()
	t.Cleanup(func() {
		platform.SetPinOptions(prevStyle, prevExclude)
	})

	a := &App{}
	cfg := store.DefaultConfig()
	cfg.Pin = store.PinConfig{
		Hotkey:    "Ctrl+Win+T",
		Border:    true,
		Color:     "#ff8800",
		Thickness: 1,
		Opacity:   75,
		Rounded:   false,
		Sound:     false,
		Exclude:   []string{"game.exe"},
	}

	a.applyPin(cfg)

	gotStyle, gotExclude := platform.PinOptions()
	wantStyle := platform.PinStyle{
		Border:    cfg.Pin.Border,
		Color:     cfg.Pin.Color,
		Thickness: cfg.Pin.Thickness,
		Opacity:   cfg.Pin.Opacity,
		Rounded:   cfg.Pin.Rounded,
		Sound:     cfg.Pin.Sound,
	}
	if gotStyle != wantStyle {
		t.Errorf("PinStyle = %+v, want %+v", gotStyle, wantStyle)
	}
	if !slices.Equal(gotExclude, cfg.Pin.Exclude) {
		t.Errorf("exclude = %v, want %v", gotExclude, cfg.Pin.Exclude)
	}
}
