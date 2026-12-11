package providers

import (
	"bytes"
	"image"
	_ "image/gif"  // 解码剪贴板里的图片
	_ "image/jpeg" // 同上
	"image/png"
	"os"
	"sync"

	"golang.org/x/image/draw"

	"yojigen-pocket/internal/store"
)

// ClipThumbSize 是缩略图最长的一边（像素）：卡片上两倍大小也清楚。
const ClipThumbSize = 640

var thumbMu sync.Mutex

// ClipThumb 返回剪贴板里一张图片的缩略图，第一次要时生成。图片本来就不大时直接用原图。
// 几十张整屏截图同时按原尺寸显示，页面要解码好几百 MB。
func ClipThumb(src string) (string, error) {
	thumbMu.Lock()
	defer thumbMu.Unlock()
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	dst := ClipThumbPath(src)
	if t, err := os.Stat(dst); err == nil && !t.ModTime().Before(info.ModTime()) {
		return dst, nil
	}
	f, err := os.Open(src)
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	w, h := thumbFit(b.Dx(), b.Dy(), ClipThumbSize)
	if w == b.Dx() && h == b.Dy() {
		return src, nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, out); err != nil {
		return "", err
	}
	if err := store.WriteFileAtomic(dst, buf.Bytes()); err != nil {
		return "", err
	}
	return dst, nil
}

// thumbFit 按比例缩到最长边不超过 limit，不放大。
func thumbFit(w, h, limit int) (int, int) {
	if w <= limit && h <= limit || w <= 0 || h <= 0 {
		return w, h
	}
	if w >= h {
		return limit, max(1, h*limit/w)
	}
	return max(1, w*limit/h), limit
}
