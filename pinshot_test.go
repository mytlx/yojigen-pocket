package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/platform"
)

func TestDecodePNGDataURLAndEnsurePNG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 24, 16))
	img.SetNRGBA(0, 0, color.NRGBA{R: 47, G: 107, B: 255, A: 255})

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	raw, w, h, err := decodePNGDataURL(dataURL)
	if err != nil || w != 24 || h != 16 || len(raw) == 0 {
		t.Fatalf("decodePNGDataURL failed: w=%d h=%d len=%d err=%v", w, h, len(raw), err)
	}

	// 验证 JPEG 输入也能自动转为 PNG 用于贴图
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	converted, cw, ch, err := ensurePNGBytes(jpgBuf.Bytes())
	if err != nil || cw != 24 || ch != 16 {
		t.Fatalf("ensurePNGBytes(jpeg) failed: w=%d h=%d err=%v", cw, ch, err)
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader(converted)); err != nil || format != "png" {
		t.Fatalf("expected converted png, got format=%q err=%v", format, err)
	}
}

func TestShotLogicalBoundsRetina(t *testing.T) {
	v := &shotView{
		display: mygo.Display{
			Bounds: mygo.Rectangle{X: 100, Y: 50, Width: 1440, Height: 900},
		},
		frame: &platform.Frame{Width: 2880, Height: 1800},
	}
	bounds, scale := shotLogicalBounds(v, 400, 200, 600, 400)
	if scale != 2 {
		t.Fatalf("expected scale=2, got %v", scale)
	}
	want := mygo.Rectangle{X: 300, Y: 150, Width: 300, Height: 200}
	if bounds != want {
		t.Fatalf("bounds = %+v, want %+v", bounds, want)
	}
}
