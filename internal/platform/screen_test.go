package platform

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/bmp"
)

func TestFrame(t *testing.T) {
	f := &Frame{Width: 3, Height: 2, Pix: make([]byte, 3*2*4)}
	set := func(x, y int, r, g, b byte) { copy(f.Pix[(y*3+x)*4:], []byte{b, g, r, 0}) }
	set(0, 0, 255, 0, 0)
	set(2, 0, 0, 255, 0)
	set(2, 1, 10, 20, 30)
	f.opaque()

	img := f.Crop(image.Rect(1, 0, 9, 9))
	if img.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("超出画面的部分应该去掉：%v", img.Bounds())
	}
	if got := img.NRGBAAt(1, 1); got != (color.NRGBA{10, 20, 30, 255}) {
		t.Errorf("颜色不对：%v", got)
	}
	if f.Crop(image.Rect(5, 5, 9, 9)) != nil {
		t.Error("完全在画面外面应该什么也没有")
	}

	// 拼成的 BMP 别的程序也能读，上下没有颠倒
	dec, err := bmp.Decode(bytes.NewReader(append(f.BMPHeader(), f.Pix...)))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := dec.At(2, 1).RGBA()
	if dec.Bounds().Dx() != 3 || r>>8 != 10 || g>>8 != 20 || b>>8 != 30 {
		t.Errorf("BMP 读回来不对：%v %v %v %v", dec.Bounds(), r>>8, g>>8, b>>8)
	}
	if r, _, _, _ := dec.At(0, 0).RGBA(); r>>8 != 255 {
		t.Error("BMP 上下颠倒了")
	}
}
