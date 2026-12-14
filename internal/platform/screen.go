package platform

import (
	"encoding/binary"
	"image"
)

// Frame 是一个显示器的画面：每个像素四个字节，蓝、绿、红、不透明，从上到下。
type Frame struct {
	Width, Height int
	Pix           []byte
}

const bmpHeaderSize = 54

// BMP 返回画面的 BMP 文件头；后面直接接 Pix 就是完整的文件。几十兆的画面不用压缩，页面马上能显示。
func (f *Frame) BMPHeader() []byte {
	h := make([]byte, bmpHeaderSize)
	copy(h, "BM")
	le := binary.LittleEndian
	le.PutUint32(h[2:], uint32(bmpHeaderSize+len(f.Pix)))
	le.PutUint32(h[10:], bmpHeaderSize)
	le.PutUint32(h[14:], 40)
	le.PutUint32(h[18:], uint32(f.Width))
	le.PutUint32(h[22:], uint32(-int32(f.Height))) // 负数：从上到下
	le.PutUint16(h[26:], 1)
	le.PutUint16(h[28:], 32)
	le.PutUint32(h[34:], uint32(len(f.Pix)))
	return h
}

// Crop 裁出一块，超出画面的部分去掉；什么也不剩时返回 nil。
func (f *Frame) Crop(r image.Rectangle) *image.NRGBA {
	r = r.Intersect(image.Rect(0, 0, f.Width, f.Height))
	if r.Empty() {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := range r.Dy() {
		src := f.Pix[((r.Min.Y+y)*f.Width+r.Min.X)*4:]
		dst := out.Pix[y*out.Stride:]
		for x := 0; x < r.Dx()*4; x += 4 {
			dst[x], dst[x+1], dst[x+2], dst[x+3] = src[x+2], src[x+1], src[x], 255
		}
	}
	return out
}

// opaque 把不透明度补满：系统给的画面里这个字节没有意义。
func (f *Frame) opaque() *Frame {
	for i := 3; i < len(f.Pix); i += 4 {
		f.Pix[i] = 255
	}
	return f
}
