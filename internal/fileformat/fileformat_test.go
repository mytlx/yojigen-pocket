package fileformat

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func run(t *testing.T, name string, data []byte) *Report {
	t.Helper()
	rep, err := analyze(bytes.NewReader(data), int64(len(data)), name)
	if err != nil {
		t.Fatalf("%s：%v", name, err)
	}
	return rep
}

func zipOf(files ...string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		name, body, _ := strings.Cut(f, "=")
		w, _ := z.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = z.Close()
	return buf.Bytes()
}

func raw(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

func picture() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	return img
}

func pngBytes() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, picture())
	return b.Bytes()
}

func jpegBytes() []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, picture(), nil)
	return b.Bytes()
}

// 特征库每一行都写对了，每个格式都至少有一条能对上自己的规则。
func TestSignatureTable(t *testing.T) {
	list, err := parseSignatures(signatureText)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 280 {
		t.Errorf("只有 %d 种格式", len(list))
	}
	for _, sig := range list {
		if sig.Kind == "" || sig.Name == "" || len(sig.Exts) == 0 {
			t.Errorf("缺分类、名称或扩展名：%+v", sig.Candidate)
		}
		for _, e := range sig.Exts {
			if e != strings.ToLower(e) || strings.HasPrefix(e, ".") {
				t.Errorf("%s 的扩展名应该是小写、不带点：%s", sig.Name, e)
			}
		}
		for _, rule := range sig.rules {
			// 按规则拼一个文件出来，应该能对上。
			data := bytes.Repeat([]byte{0x11}, headSize)
			for _, term := range rule {
				at := term.off
				if at < 0 {
					at += len(data)
				}
				for i, w := range term.want {
					data[at+i] = w | 0x11&^term.mask[i]
				}
			}
			if len(rule) > 1 && rule[1].within > 0 { // “前面某处有”放在第一条后面，不要盖住它
				copy(data, rule[0].want)
				copy(data[rule[0].off:], rule[0].want)
				copy(data[rule[1].within-len(rule[1].want):], rule[1].want)
			}
			s := &source{r: bytes.NewReader(data), size: int64(len(data)), head: data, tail: data[len(data)-tailSize:]}
			if !slices.ContainsFunc(s.match(), func(h hit) bool { return h.Name == sig.Name }) {
				t.Errorf("%s：按自己的规则拼出来的文件也认不出来", sig.Name)
			}
		}
	}
}

func TestRecognize(t *testing.T) {
	var gifBuf, tarBuf, gzBuf bytes.Buffer
	_ = gif.Encode(&gifBuf, image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White}), nil)
	tw := tar.NewWriter(&tarBuf)
	_ = tw.WriteHeader(&tar.Header{Name: "a.txt", Size: 2, Mode: 0o644})
	_, _ = tw.Write([]byte("hi"))
	_ = tw.Close()
	gz := gzip.NewWriter(&gzBuf)
	_, _ = gz.Write(tarBuf.Bytes())
	_ = gz.Close()
	office := func(kind string) []byte {
		return zipOf("[Content_Types].xml=<Types><Override ContentType=\"application/vnd.openxmlformats-officedocument."+kind+"+xml\"/></Types>", "_rels/.rels=x")
	}
	pad := func(b []byte) []byte { return append(b, bytes.Repeat([]byte{0x5A, 3, 0x81}, 600)...) }
	gbk, _ := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("第一章 山边小村\r\n二愣子睁大着双眼，直直望着茅草和烂泥糊成的黑屋顶。\r\n"))

	for _, c := range []struct {
		label string
		data  []byte
		ext   string // 最可能的格式的扩展名
	}{
		{"PNG", pngBytes(), "png"},
		{"JPEG", jpegBytes(), "jpg"},
		{"GIF", gifBuf.Bytes(), "gif"},
		{"TAR", tarBuf.Bytes(), "tar"},
		{"TAR.GZ", gzBuf.Bytes(), "tar.gz"},
		{"普通 ZIP", zipOf("a.txt=1", "b.txt=2"), "zip"},
		{"Word", office("wordprocessingml.document.main"), "docx"},
		{"Excel", office("spreadsheetml.sheet.main"), "xlsx"},
		{"PowerPoint", office("presentationml.presentation.main"), "pptx"},
		{"EPUB", zipOf("mimetype=application/epub+zip", "META-INF/container.xml=x"), "epub"},
		{"APK", zipOf("AndroidManifest.xml=x", "classes.dex=x", "META-INF/MANIFEST.MF=x"), "apk"},
		{"JAR", zipOf("META-INF/MANIFEST.MF=x", "a/B.class=x"), "jar"},
		{"IPA", zipOf("Payload/X.app/Info.plist=x"), "ipa"},
		{"OFD", zipOf("OFD.xml=x", "Doc_0/Document.xml=x"), "ofd"},
		{"MP4", pad(append(raw("00000018"), "ftypisom\x00\x00\x02\x00isomiso2"...)), "mp4"},
		{"HEIC", pad(append(raw("00000018"), "ftypheic\x00\x00\x00\x00mif1heic"...)), "heic"},
		{"WebP", pad([]byte("RIFF\x10\x00\x00\x00WEBPVP8 ")), "webp"},
		{"MKV", pad(append(raw("1A45DFA3 A3 42868101 4282 88"), "matroska"...)), "mkv"},
		{"WebM", pad(append(raw("1A45DFA3 9F 42868101 4282 84"), "webm"...)), "webm"},
		{"MP3", pad([]byte("ID3\x04\x00\x00\x00\x00\x00\x23")), "mp3"},
		{"RAR", pad(raw("526172211A070100")), "rar"},
		{"7Z", pad(raw("377ABCAF271C0004")), "7z"},
		{"SQLite", pad([]byte("SQLite format 3\x00\x10\x00\x01\x01")), "db"},
		{"Java", pad(raw("CAFEBABE00000041")), "class"},
		{"网易云", pad([]byte("CTENFDAM\x01\x70")), "ncm"},
		{"微信语音", pad([]byte("\x02#!SILK_V3")), "silk"},
		{"PDF", []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n"), "pdf"},
		{"RTF", []byte(`{\rtf1\ansi hello}`), "rtf"},
		{"JSON", []byte(`{"a":[1,2,{"b":null}]}`), "json"},
		{"JSON Lines", []byte("{\"a\":1}\n{\"a\":2}\n"), "jsonl"},
		{"Jupyter", []byte(`{"cells":[],"nbformat":4}`), "ipynb"},
		{"SVG", []byte("<?xml version=\"1.0\"?>\n<!-- x -->\n<svg xmlns=\"http://www.w3.org/2000/svg\"/>"), "svg"},
		{"XML", []byte("<?xml version=\"1.0\"?><root><a/></root>"), "xml"},
		{"网页", []byte("<!DOCTYPE html>\n<html><body>hi</body></html>"), "html"},
		{"Shell", []byte("#!/bin/bash\necho hi\n"), "sh"},
		{"SRT", []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\n你好\r\n"), "srt"},
		{"歌词", []byte("[ti:x]\n[00:01.00]a\n[00:02.00]b\n[00:03.00]c\n"), "lrc"},
		{"网址快捷方式", []byte("[InternetShortcut]\r\nURL=https://example.com\r\n"), "url"},
		{"INI", []byte("[core]\nname = 1\nvalue = 2\n"), "ini"},
		{"CSV", []byte("名字,年龄\n\"张,三\",3\n李四,4\n"), "csv"},
		{"证书", []byte("-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"), "pem"},
		{"中文小说（GBK）", gbk, "txt"},
		{"普通文字", []byte("BM 这一行开头碰巧像位图\n其实只是文字\n"), "txt"},
	} {
		rep := run(t, "没有扩展名", c.data)
		if len(rep.Candidates) == 0 || rep.Candidates[0].Exts[0] != c.ext {
			t.Errorf("%s：认成了 %+v", c.label, rep.Candidates)
			continue
		}
		if rep.Verdict != VerdictMissing || rep.Suggest != c.ext {
			t.Errorf("%s：没有扩展名时应该建议 %s，得到 %s %s", c.label, c.ext, rep.Verdict, rep.Suggest)
		}
		if rep.Candidates[0].Why == "" || rep.Candidates[0].Score > 100 {
			t.Errorf("%s：%+v", c.label, rep.Candidates[0])
		}
		// 扩展名对的时候不该有意见
		if ok := run(t, "x."+rep.Candidates[0].Exts[0], c.data); ok.Verdict != VerdictOK || ok.Suggest != "" {
			t.Errorf("%s：扩展名对的，却说 %s：%s", c.label, ok.Verdict, ok.Summary)
		}
	}
}

func TestVerdict(t *testing.T) {
	noise := make([]byte, 20000)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range noise {
		noise[i] = byte(r.Uint32())
	}
	copy(noise, raw("9E11F3A2C4D8"))
	for _, c := range []struct {
		name             string
		data             []byte
		verdict, suggest string
	}{
		{"a.jpg", pngBytes(), VerdictWrong, "png"},
		{"a.JPEG", jpegBytes(), VerdictOK, ""},
		{"a.png", []byte("<!DOCTYPE html><html>404</html>"), VerdictWrong, "html"}, // 下载到了错误页
		{"a.dat", pngBytes(), VerdictMissing, "png"},
		{"a.qqq", pngBytes(), VerdictMissing, "png"},
		{"a.zip", zipOf("AndroidManifest.xml=x"), VerdictOK, ""}, // apk 当 zip 用没有错
		{"main.go", []byte("package main\n\nfunc main() {}\n"), VerdictOK, ""},
		{"app.ts", []byte("export const a = 1;\n"), VerdictOK, ""}, // 不是 MPEG 的 ts
		{"a.myconf", []byte("some words here\n"), VerdictOK, ""},
		{"a.myproject", []byte(`{"version":1}`), VerdictOK, ""}, // 软件自己的扩展名
		{"a.go", []byte("package a\n\nconst bad = \"\uFFFD\"\n" + strings.Repeat("// 注释\n", 30)), VerdictOK, ""},
		{"a.mp4", noise, VerdictUnknown, ""},
		{"a", noise, VerdictUnknown, ""},
		{"tool", append(raw("CFFAEDFE0C000001"), noise...), VerdictOK, ""}, // macOS、Linux 的程序本来就没有扩展名
		{"a.mp4", nil, VerdictEmpty, ""},
		{"a.mp4", make([]byte, 5000), VerdictEmpty, ""},
		{"a.mp4", bytes.Repeat([]byte{0xFF}, 5000), VerdictEmpty, ""},
	} {
		rep := run(t, c.name, c.data)
		if rep.Verdict != c.verdict || rep.Suggest != c.suggest {
			t.Errorf("%s：%s，建议 %q（%s）；应为 %s %q；%+v", c.name, rep.Verdict, rep.Suggest, rep.Summary, c.verdict, c.suggest, rep.Candidates)
		}
	}
}

func detail(rep *Report, label string) string {
	for _, d := range rep.Details {
		if d.Label == label {
			return d.Value
		}
	}
	return ""
}

func TestDetails(t *testing.T) {
	if v := detail(run(t, "a.png", pngBytes()), "尺寸"); v != "40 × 30 像素" {
		t.Errorf("PNG 尺寸：%q", v)
	}
	hidden := zipOf("secret.txt=x")
	for name, data := range map[string][]byte{"a.png": pngBytes(), "a.jpg": jpegBytes()} {
		if v := detail(run(t, name, data), "图片后面还有数据"); v != "" {
			t.Errorf("%s 后面没有东西：%q", name, v)
		}
		if v := detail(run(t, name, append(slices.Clone(data), hidden...)), "图片后面还有数据"); !strings.Contains(v, "ZIP") {
			t.Errorf("%s 后面接了压缩包：%q", name, v)
		}
	}
	// 一秒的 16 位单声道
	wav := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	wav = binary.LittleEndian.AppendUint32(wav, 8000)
	wav = binary.LittleEndian.AppendUint32(wav, 16000)
	wav = append(wav, 2, 0, 16, 0)
	wav = append(wav, "data"...)
	wav = binary.LittleEndian.AppendUint32(wav, 32000)
	wav = append(wav, bytes.Repeat([]byte{1, 2}, 16000)...)
	rep := run(t, "a.wav", wav)
	if detail(rep, "时长") != "0:02" || detail(rep, "音质") != "8 kHz，单声道，16 位" {
		t.Errorf("WAV：%+v", rep.Details)
	}
	if len(rep.Marks) == 0 || !slices.Equal(rep.Marks[0], []int{0, 4}) {
		t.Errorf("应该标出对上的字节：%v", rep.Marks)
	}
}

// 残缺的、乱写的文件不能让程序崩溃。
func TestBrokenFiles(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	seeds := [][]byte{pngBytes(), jpegBytes(), zipOf("AndroidManifest.xml=x"), append(raw("D0CF11E0A1B11AE1"), bytes.Repeat([]byte{9, 0}, 2000)...),
		append([]byte("MZ"), bytes.Repeat([]byte{0x40, 0, 0, 0}, 500)...), append(raw("7F454C46020101"), make([]byte, 300)...), append(raw("CAFEBABE00000002"), make([]byte, 60)...),
		append(raw("00000018"), "ftypisom\x00\x00\x02\x00\x00\x00\x00\x01moov\x00\x00\x00\x00\x00\x00\x00\x00"...), raw("1F8B08000000"), []byte("fLaC"), raw("00000100FF00"), []byte("8BPS\x00\x01"), []byte("SQLite format 3\x00"), []byte("NES\x1a"), []byte("AC10"), raw("CAFEBABE")}
	for _, sig := range signatures() {
		for _, rule := range sig.rules {
			if rule[0].off == 0 && rule[0].within == 0 {
				seeds = append(seeds, rule[0].want)
			}
		}
	}
	for _, seed := range seeds {
		run(t, "x", seed)
		for range 60 {
			b := slices.Clone(seed[:r.IntN(len(seed))+1])
			for range r.IntN(8) {
				b[r.IntN(len(b))] = byte(r.Uint32())
			}
			run(t, "x.bin", b)
		}
	}
}

func TestAnalyzePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "照片.jpg")
	if err := os.WriteFile(p, pngBytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := Analyze(p)
	if err != nil || rep.Verdict != VerdictWrong || rep.Name != "照片.jpg" || rep.Dir != dir || len(rep.Head) != 2*min(showSize, int(rep.Size)) {
		t.Errorf("%+v %v", rep, err)
	}
	if _, err := Analyze(dir); err == nil {
		t.Error("文件夹应该说明白")
	}
}
