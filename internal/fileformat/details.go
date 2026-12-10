package fileformat

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"slices"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// describe 读出这种格式的关键信息。读不出来就不给，不影响判断。
func (s *source) describe(c Candidate) []Detail {
	le, be := binary.LittleEndian, binary.BigEndian
	h := s.head
	if len(h) < 128 { // 残缺的文件补上 0，下面就不用处处检查长度
		h = append(slices.Clone(h), make([]byte, 128)...)
	}
	ext := ""
	if len(c.Exts) > 0 {
		ext = c.Exts[0]
	}
	switch ext {
	case "png", "jpg", "gif", "bmp", "tif", "webp":
		cfg, _, err := image.DecodeConfig(io.NewSectionReader(s.r, 0, s.size))
		if err != nil {
			return []Detail{{"问题", "读不出图片的尺寸，可能损坏了"}}
		}
		out := []Detail{size(cfg.Width, cfg.Height)}
		if ext == "png" && bytes.Contains(h, []byte("acTL")) {
			out = append(out, Detail{"动图", "是（APNG）"})
		}
		if ext == "jpg" && bytes.Contains(h[:min(len(h), 4096)], []byte("Exif\x00\x00")) {
			out = append(out, Detail{"拍摄信息", "有（EXIF，可能含时间和地点）"})
		}
		return out
	case "heic", "avif":
		// 尺寸在 ispe 里，有好几份（缩略图、拼图的每一块），最大的是整张图。
		w, hgt := 0, 0
		for rest := h; ; {
			i := bytes.Index(rest, []byte("ispe"))
			if i < 0 || i+16 > len(rest) {
				break
			}
			a, b := int(be.Uint32(rest[i+8:])), int(be.Uint32(rest[i+12:]))
			if a*b > w*hgt && a < 1<<17 && b < 1<<17 {
				w, hgt = a, b
			}
			rest = rest[i+16:]
		}
		if w > 0 {
			return []Detail{size(w, hgt)}
		}
	case "psd", "psb":
		if len(h) >= 26 {
			return []Detail{size(int(be.Uint32(h[18:])), int(be.Uint32(h[14:])))}
		}
	case "ico", "cur":
		if n := int(le.Uint16(h[4:])); n > 0 && len(h) >= 6+n*16 {
			var sizes []string
			for i := range min(n, 12) {
				w, hgt := int(h[6+i*16]), int(h[7+i*16])
				if w == 0 {
					w = 256
				}
				if hgt == 0 {
					hgt = 256
				}
				sizes = append(sizes, fmt.Sprintf("%d×%d", w, hgt))
			}
			return []Detail{{"图标尺寸", strings.Join(slices.Compact(sizes), "、")}}
		}
	case "wav":
		return s.wav()
	case "flac":
		if len(h) >= 26 && h[4]&0x7F == 0 {
			v := be.Uint64(h[18:])
			rate, channels, bits, samples := v>>44, v>>41&7+1, v>>36&31+1, v&(1<<36-1)
			if rate > 0 {
				return []Detail{{"时长", clock(float64(samples) / float64(rate))}, {"音质", sound(int(rate), int(channels), int(bits))}}
			}
		}
	case "mp4", "m4a", "m4b", "m4v", "mov", "3gp", "3g2", "f4v":
		return s.movie()
	case "pdf":
		out := []Detail{}
		if i := bytes.Index(h[:min(len(h), 64)], []byte("%PDF-")); i >= 0 && len(h) >= i+8 {
			out = append(out, Detail{"PDF 版本", string(h[i+5 : i+8])})
		}
		end := s.read(max(0, s.size-4096), 4096)
		if bytes.Contains(end, []byte("/Encrypt")) || bytes.Contains(h, []byte("/Encrypt")) {
			out = append(out, Detail{"加密", "有密码或者限制了权限"})
		}
		if !bytes.Contains(end, []byte("%%EOF")) {
			out = append(out, Detail{"问题", "没有结尾标记，可能没下载完"})
		}
		return out
	case "db":
		if len(h) >= 100 && string(h[:6]) == "SQLite" {
			page := int(be.Uint16(h[16:]))
			if page == 1 {
				page = 65536
			}
			return []Detail{{"数据页", fmt.Sprintf("%d 字节，共 %d 页", page, be.Uint32(h[28:]))},
				{"文字编码", map[uint32]string{1: "UTF-8", 2: "UTF-16", 3: "UTF-16"}[be.Uint32(h[56:])]}}
		}
	case "class":
		if v := int(be.Uint16(h[6:])); v >= 49 {
			return []Detail{{"Java 版本", fmt.Sprintf("Java %d 或更新", v-44)}}
		}
	case "dylib":
		return machoDetails(s)
	case "dwg":
		if v := map[string]string{"AC1015": "2000", "AC1018": "2004", "AC1021": "2007", "AC1024": "2010", "AC1027": "2013", "AC1032": "2018"}[string(h[:6])]; v != "" {
			return []Detail{{"版本", "AutoCAD " + v}}
		}
	case "nes":
		return []Detail{{"容量", fmt.Sprintf("程序 %d KB，图形 %d KB", int(h[4])*16, int(h[5])*8)}, {"卡带类型", fmt.Sprintf("Mapper %d", h[6]>>4|h[7]&0xF0)}}
	case "iso":
		if b := s.read(32808, 32); len(b) == 32 && strings.TrimSpace(string(b)) != "" && printable(b) {
			return []Detail{{"卷标", strings.TrimSpace(string(b))}}
		}
	}
	return nil
}

func size(w, h int) Detail { return Detail{"尺寸", fmt.Sprintf("%d × %d 像素", w, h)} }

func sound(rate, channels, bits int) string {
	ch := map[int]string{1: "单声道", 2: "立体声"}[channels]
	if ch == "" {
		ch = fmt.Sprintf("%d 声道", channels)
	}
	out := fmt.Sprintf("%g kHz，%s", float64(rate)/1000, ch)
	if bits > 0 {
		out += fmt.Sprintf("，%d 位", bits)
	}
	return out
}

func clock(seconds float64) string {
	d := time.Duration(seconds * float64(time.Second)).Round(time.Second)
	if h := int(d.Hours()); h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, int(d.Minutes())%60, int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func (s *source) wav() []Detail {
	le := binary.LittleEndian
	var out []Detail
	rate := 0.0
	for off, n := int64(12), 0; n < 64; n++ {
		b := s.read(off, 8)
		if len(b) < 8 {
			break
		}
		length := int64(le.Uint32(b[4:]))
		switch string(b[:4]) {
		case "fmt ":
			if f := s.read(off+8, 16); len(f) == 16 {
				rate = float64(le.Uint32(f[8:]))
				out = append(out, Detail{"音质", sound(int(le.Uint32(f[4:])), int(le.Uint16(f[2:])), int(le.Uint16(f[14:])))})
			}
		case "data":
			if rate > 0 {
				out = append(out, Detail{"时长", clock(float64(min(length, s.size-off)) / rate)})
			}
			return out
		}
		off += 8 + length + length%2
	}
	return out
}

// movie 读 MP4 一类文件的时长：在 moov 里的 mvhd，moov 可能在开头也可能在末尾。
func (s *source) movie() []Detail {
	be := binary.BigEndian
	// box 找到一层里叫 name 的盒子，返回内容的范围。
	box := func(from, to int64, name string) (int64, int64, bool) {
		for n := 0; from+8 <= to && n < 4096; n++ {
			b := s.read(from, 16)
			if len(b) < 8 {
				break
			}
			length, head := int64(be.Uint32(b)), int64(8)
			if length == 1 && len(b) == 16 {
				length, head = int64(be.Uint64(b[8:])), 16
			} else if length == 0 {
				length = to - from
			}
			if length < head {
				break
			}
			if string(b[4:8]) == name {
				return from + head, min(from+length, to), true
			}
			from += length
		}
		return 0, 0, false
	}
	from, to, ok := box(0, s.size, "moov")
	if !ok {
		return []Detail{{"问题", "没有索引（moov），可能没录完或者没下载完"}}
	}
	at, _, ok := box(from, to, "mvhd")
	b := s.read(at, 32)
	if !ok || len(b) < 32 {
		return nil
	}
	scale, length := uint64(be.Uint32(b[12:])), uint64(be.Uint32(b[16:]))
	if b[0] == 1 {
		scale, length = uint64(be.Uint32(b[20:])), be.Uint64(b[24:])
	}
	if scale == 0 || length == 0 {
		return nil
	}
	return []Detail{{"时长", clock(float64(length) / float64(scale))}}
}

// appended 检查图片后面有没有多出来的数据：把压缩包接在图片后面，看起来还是图片，改个扩展名就能解压。
func (s *source) appended(c Candidate) *Detail {
	var end int64
	switch {
	case slices.Contains(c.Exts, "png"):
		end = s.pngEnd()
	case slices.Contains(c.Exts, "jpg"):
		end = s.jpegEnd()
	}
	extra := s.size - end
	if end <= 0 || extra < 16 {
		return nil
	}
	b := s.read(end, 16)
	if filledWith(b, 0) {
		return nil // 有些软件会在后面补 0
	}
	rep, err := analyze(io.NewSectionReader(s.r, end, extra), extra, "")
	what := bytesText(extra)
	if err == nil && len(rep.Candidates) > 0 && rep.Candidates[0].Score >= 80 {
		what += "，是" + spaced(rep.Candidates[0].Name)
		if len(rep.Candidates[0].Exts) > 0 {
			what += "：把扩展名改成 ." + rep.Candidates[0].Exts[0] + " 试试能不能打开"
		}
	}
	return &Detail{"图片后面还有数据", what}
}

func (s *source) pngEnd() int64 {
	off := int64(8)
	for range 1 << 16 {
		b := s.read(off, 8)
		if len(b) < 8 {
			return 0
		}
		off += 12 + int64(binary.BigEndian.Uint32(b))
		if string(b[4:]) == "IEND" {
			return off
		}
	}
	return 0
}

// jpegEnd 沿着 JPEG 的分段走到图像数据，再找结束标记。EXIF 里的缩略图自己也有结束标记，按段跳过去就不会弄混。
func (s *source) jpegEnd() int64 {
	off := int64(2)
	for range 4096 {
		b := s.read(off, 4)
		if len(b) < 4 || b[0] != 0xFF {
			return 0
		}
		switch {
		case b[1] == 0xD9:
			return off + 2
		case b[1] == 0xFF:
			off++
		case b[1] == 0xDA:
			if off = s.scanEnd(off + 2 + int64(binary.BigEndian.Uint16(b[2:]))); off == 0 {
				return 0
			}
		default:
			off += 2 + int64(binary.BigEndian.Uint16(b[2:]))
		}
	}
	return 0
}

// scanEnd 跳过一段图像数据，返回下一个标记的位置。数据里的 FF 后面跟着 00 或者重启标记。
func (s *source) scanEnd(off int64) int64 {
	const step = 256 << 10
	for off < s.size {
		b := s.read(off, step)
		for i := 0; i+1 < len(b); i++ {
			if b[i] == 0xFF && b[i+1] != 0 && b[i+1] != 0xFF && (b[i+1] < 0xD0 || b[i+1] > 0xD7) {
				return off + int64(i)
			}
		}
		if len(b) < 2 {
			break
		}
		off += int64(len(b)) - 1
	}
	return 0
}
