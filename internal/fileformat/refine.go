package fileformat

import (
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"unicode/utf16"
)

// inner 是要打开才能认出来的格式：外面看都是 ZIP、OLE 或者 PE。
var inner = map[string]Candidate{
	"docx":      {Name: "Word 文档", Kind: "文档", Exts: []string{"docx"}, MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	"docm":      {Name: "Word 文档（带宏）", Kind: "文档", Exts: []string{"docm", "dotm"}, MIME: "application/vnd.ms-word.document.macroEnabled.12"},
	"dotx":      {Name: "Word 模板", Kind: "文档", Exts: []string{"dotx"}},
	"xlsx":      {Name: "Excel 表格", Kind: "文档", Exts: []string{"xlsx"}, MIME: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	"xlsm":      {Name: "Excel 表格（带宏）", Kind: "文档", Exts: []string{"xlsm", "xltm"}, MIME: "application/vnd.ms-excel.sheet.macroEnabled.12"},
	"xlsb":      {Name: "Excel 二进制表格", Kind: "文档", Exts: []string{"xlsb"}},
	"xltx":      {Name: "Excel 模板", Kind: "文档", Exts: []string{"xltx"}},
	"pptx":      {Name: "PowerPoint 演示文稿", Kind: "文档", Exts: []string{"pptx"}, MIME: "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
	"pptm":      {Name: "PowerPoint 演示文稿（带宏）", Kind: "文档", Exts: []string{"pptm", "ppsm", "potm"}},
	"ppsx":      {Name: "PowerPoint 放映文件", Kind: "文档", Exts: []string{"ppsx"}},
	"potx":      {Name: "PowerPoint 模板", Kind: "文档", Exts: []string{"potx"}},
	"vsdx":      {Name: "Visio 图表", Kind: "文档", Exts: []string{"vsdx"}},
	"odt":       {Name: "OpenDocument 文档", Kind: "文档", Exts: []string{"odt", "ott"}, MIME: "application/vnd.oasis.opendocument.text"},
	"ods":       {Name: "OpenDocument 表格", Kind: "文档", Exts: []string{"ods", "ots"}, MIME: "application/vnd.oasis.opendocument.spreadsheet"},
	"odp":       {Name: "OpenDocument 演示文稿", Kind: "文档", Exts: []string{"odp", "otp"}, MIME: "application/vnd.oasis.opendocument.presentation"},
	"odg":       {Name: "OpenDocument 绘图", Kind: "文档", Exts: []string{"odg"}},
	"epub":      {Name: "EPUB 电子书", Kind: "文档", Exts: []string{"epub"}, MIME: "application/epub+zip"},
	"ofd":       {Name: "OFD 版式文档（电子发票、公文）", Kind: "文档", Exts: []string{"ofd"}, MIME: "application/ofd"},
	"xps":       {Name: "XPS 文档", Kind: "文档", Exts: []string{"xps", "oxps"}},
	"pages":     {Name: "Pages 文稿", Kind: "文档", Exts: []string{"pages"}},
	"numbers":   {Name: "Numbers 表格", Kind: "文档", Exts: []string{"numbers"}},
	"key":       {Name: "Keynote 讲演", Kind: "文档", Exts: []string{"key"}},
	"iwork":     {Name: "苹果 iWork 文稿", Kind: "文档", Exts: []string{"pages", "numbers", "key"}},
	"xmind":     {Name: "XMind 思维导图", Kind: "文档", Exts: []string{"xmind"}},
	"sketch":    {Name: "Sketch 设计稿", Kind: "图片", Exts: []string{"sketch"}},
	"kra":       {Name: "Krita 画稿", Kind: "图片", Exts: []string{"kra"}},
	"ora":       {Name: "OpenRaster 画稿", Kind: "图片", Exts: []string{"ora"}},
	"procreate": {Name: "Procreate 画稿", Kind: "图片", Exts: []string{"procreate"}},
	"cbz":       {Name: "CBZ 漫画", Kind: "图片", Exts: []string{"cbz"}},
	"jar":       {Name: "Java 程序包", Kind: "程序", Exts: []string{"jar"}, MIME: "application/java-archive"},
	"war":       {Name: "Java 网站包", Kind: "程序", Exts: []string{"war"}},
	"apk":       {Name: "Android 安装包", Kind: "程序", Exts: []string{"apk"}, MIME: "application/vnd.android.package-archive"},
	"aab":       {Name: "Android 应用包", Kind: "程序", Exts: []string{"aab"}},
	"aar":       {Name: "Android 库", Kind: "程序", Exts: []string{"aar"}},
	"xapk":      {Name: "Android 安装包合集", Kind: "程序", Exts: []string{"xapk", "apks", "apkm"}},
	"ipa":       {Name: "iOS 安装包", Kind: "程序", Exts: []string{"ipa"}},
	"hap":       {Name: "鸿蒙安装包", Kind: "程序", Exts: []string{"hap", "hsp"}},
	"msix":      {Name: "Windows 应用商店安装包", Kind: "程序", Exts: []string{"msix", "appx", "msixbundle", "appxbundle"}},
	"vsix":      {Name: "VS Code 或 Visual Studio 扩展", Kind: "程序", Exts: []string{"vsix"}},
	"nupkg":     {Name: "NuGet 包", Kind: "程序", Exts: []string{"nupkg"}},
	"whl":       {Name: "Python 包", Kind: "程序", Exts: []string{"whl"}},
	"xpi":       {Name: "Firefox 扩展", Kind: "程序", Exts: []string{"xpi"}},
	"kmz":       {Name: "Google 地球地标", Kind: "数据", Exts: []string{"kmz"}},
	"3mf":       {Name: "3MF 三维打印模型", Kind: "三维模型", Exts: []string{"3mf"}},
	"usdz":      {Name: "USDZ 三维场景", Kind: "三维模型", Exts: []string{"usdz"}},
	"npz":       {Name: "NumPy 数组包", Kind: "数据", Exts: []string{"npz"}},
	"pt":        {Name: "PyTorch 模型", Kind: "数据", Exts: []string{"pt", "pth", "ckpt", "bin"}},

	"tgz":  {Name: "TAR.GZ 压缩包", Kind: "压缩包", Exts: []string{"tar.gz", "tgz", "gz"}, MIME: "application/gzip"},
	"tbz2": {Name: "TAR.BZ2 压缩包", Kind: "压缩包", Exts: []string{"tar.bz2", "tbz2", "tbz", "bz2"}, MIME: "application/x-bzip2"},
	"svgz": {Name: "压缩的 SVG 矢量图", Kind: "图片", Exts: []string{"svgz"}, MIME: "image/svg+xml"},

	"ole-doc":  {Name: "Word 97-2003 文档", Kind: "文档", Exts: []string{"doc", "dot", "wps"}, MIME: "application/msword"},
	"ole-xls":  {Name: "Excel 97-2003 表格", Kind: "文档", Exts: []string{"xls", "xlt", "et"}, MIME: "application/vnd.ms-excel"},
	"ole-ppt":  {Name: "PowerPoint 97-2003 演示文稿", Kind: "文档", Exts: []string{"ppt", "pps", "pot", "dps"}, MIME: "application/vnd.ms-powerpoint"},
	"ole-vsd":  {Name: "Visio 2003-2010 图表", Kind: "文档", Exts: []string{"vsd"}},
	"ole-msg":  {Name: "Outlook 邮件", Kind: "文档", Exts: []string{"msg"}, MIME: "application/vnd.ms-outlook"},
	"ole-pub":  {Name: "Publisher 出版物", Kind: "文档", Exts: []string{"pub"}},
	"ole-hwp":  {Name: "韩文 HWP 文档", Kind: "文档", Exts: []string{"hwp"}},
	"ole-lock": {Name: "加了密码的 Office 文档", Kind: "文档", Exts: []string{"docx", "xlsx", "pptx", "docm", "xlsm", "pptm"}},
	"ole-msi":  {Name: "Windows 安装包", Kind: "程序", Exts: []string{"msi", "msp", "mst"}, MIME: "application/x-msi"},
	"ole-db":   {Name: "Windows 缩略图缓存", Kind: "数据", Exts: []string{"db"}},

	"dll":  {Name: "Windows 动态库", Kind: "程序", Exts: []string{"dll", "ocx", "cpl", "ax", "node", "pyd", "mui"}, MIME: "application/vnd.microsoft.portable-executable"},
	"exe":  {Name: "Windows 程序", Kind: "程序", Exts: []string{"exe", "scr"}, MIME: "application/vnd.microsoft.portable-executable"},
	"sys":  {Name: "Windows 驱动", Kind: "程序", Exts: []string{"sys"}, MIME: "application/vnd.microsoft.portable-executable"},
	"efi":  {Name: "UEFI 程序", Kind: "程序", Exts: []string{"efi"}, MIME: "application/vnd.microsoft.portable-executable"},
	"dos":  {Name: "DOS 程序", Kind: "程序", Exts: []string{"exe", "com"}},
	"ne":   {Name: "16 位 Windows 程序", Kind: "程序", Exts: []string{"exe", "dll", "fon", "drv"}},
	"so":   {Name: "Linux 动态库", Kind: "程序", Exts: []string{"so"}, MIME: "application/x-sharedlib"},
	"elf":  {Name: "Linux 程序", Kind: "程序", Exts: []string{"", "elf", "bin", "axf", "run", "appimage"}, MIME: "application/x-executable"},
	"o":    {Name: "Linux 目标文件", Kind: "程序", Exts: []string{"o", "ko"}},
	"core": {Name: "Linux 崩溃转储", Kind: "程序", Exts: []string{"core"}},
}

func found(id string, score int, why string) Candidate {
	c := inner[id]
	c.Exts = slices.DeleteFunc(slices.Clone(c.Exts), func(e string) bool { return e == "" })
	c.Score, c.Why = score, why
	return c
}

// refine 打开几种格式共用的文件，分清到底是哪一种，顺便读出关键信息。
func (s *source) refine(list []Candidate) ([]Candidate, []Detail) {
	var details []Detail
	has := func(name string) int { return slices.IndexFunc(list, func(c Candidate) bool { return c.Name == name }) }
	// replace 用认清的格式换掉笼统的；keep 大于 0 时笼统的也留着。
	replace := func(i, keep int, better ...Candidate) {
		if len(better) == 0 {
			return
		}
		if keep > 0 {
			list[i].Score = keep
		} else {
			list = slices.Delete(list, i, i+1)
		}
		list = append(list, better...)
	}

	if i := has("ZIP 压缩包"); i >= 0 {
		better, d := s.zip()
		details = append(details, d...)
		replace(i, 45, better...)
	}
	if i := has("旧版 Office 文档"); i >= 0 {
		better, d := s.ole()
		details = append(details, d...)
		replace(i, 0, better...)
	}
	if i := has("Windows 程序"); i >= 0 {
		better, d := s.pe()
		details = append(details, d...)
		replace(i, 0, better)
	}
	if i := has("Linux 程序"); i >= 0 {
		better, d := s.elf()
		details = append(details, d...)
		replace(i, 0, better...)
	}
	if i := has("GZIP 压缩文件"); i >= 0 {
		better, d := s.gzip()
		details = append(details, d...)
		replace(i, 60, better...)
	}
	if i := has("BZIP2 压缩文件"); i >= 0 {
		if b := unpack(bzip2.NewReader(io.NewSectionReader(s.r, 0, s.size))); isTar(b) {
			replace(i, 60, found("tbz2", 98, "解开以后是 TAR 归档"))
		}
	}
	// Java 字节码和 macOS 通用程序的开头一样，后面一个是版本号（45 以上），一个是有几种芯片（没几个）。
	if len(s.head) > 8 && s.head[0] == 0xCA && s.head[1] == 0xFE {
		drop := "Java 字节码"
		if s.head[7] >= 45 {
			drop = "macOS 通用程序（几种芯片合在一起）"
		}
		list = slices.DeleteFunc(list, func(c Candidate) bool { return c.Name == drop })
	}
	for _, c := range list {
		if c.Score >= 75 {
			details = append(details, s.describe(c)...)
			break
		}
	}
	return list, details
}

// --- ZIP ---

func (s *source) zip() ([]Candidate, []Detail) {
	z, err := zip.NewReader(s.r, s.size)
	if err != nil {
		return nil, []Detail{{"压缩包", "目录读不出来，可能不完整：" + err.Error()}}
	}
	files := map[string]*zip.File{}
	var total uint64
	locked, images := false, 0
	for _, f := range z.File {
		files[f.Name] = f
		total += f.UncompressedSize64
		locked = locked || f.Flags&1 != 0
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif":
			images++
		}
	}
	details := []Detail{{"里面", fmt.Sprintf("%d 个文件，解压后 %s", len(z.File), bytesText(int64(total)))}}
	if locked {
		details = append(details, Detail{"密码", "解压要密码"})
	}
	if z.Comment != "" && printable([]byte(z.Comment)) {
		details = append(details, Detail{"注释", clip(z.Comment, 80)})
	}
	exists := func(name string) bool { return files[name] != nil }
	// any 找名字符合 pattern 的文件，返回它的名字。
	first := func(pattern string) string {
		for _, f := range z.File {
			if ok, _ := path.Match(pattern, f.Name); ok {
				return f.Name
			}
		}
		return ""
	}
	prefix := func(p string) bool {
		return slices.ContainsFunc(z.File, func(f *zip.File) bool { return strings.HasPrefix(f.Name, p) })
	}
	content := func(name string, limit int64) string {
		f := files[name]
		if f == nil || f.Flags&1 != 0 {
			return ""
		}
		r, err := f.Open()
		if err != nil {
			return ""
		}
		defer r.Close()
		b, _ := io.ReadAll(io.LimitReader(r, limit))
		return string(b)
	}
	inside := func(name string) string { return "压缩包里有 " + name }

	// 这几种把自己的类型写在 mimetype 里。
	if mime := strings.TrimSpace(content("mimetype", 200)); mime != "" {
		for prefix, id := range map[string]string{
			"application/epub+zip":                            "epub",
			"application/vnd.oasis.opendocument.text":         "odt",
			"application/vnd.oasis.opendocument.spreadsheet":  "ods",
			"application/vnd.oasis.opendocument.presentation": "odp",
			"application/vnd.oasis.opendocument.graphics":     "odg",
			"application/x-krita":                             "kra",
			"image/openraster":                                "ora",
		} {
			if strings.HasPrefix(mime, prefix) {
				return []Candidate{found(id, 99, "里面写着类型是 "+clip(mime, 60))}, details
			}
		}
	}
	if types := content("[Content_Types].xml", 1<<20); types != "" {
		kinds := []struct{ mark, id string }{
			{"wordprocessingml.template.main", "dotx"}, {"ms-word.document.macroEnabled", "docm"}, {"ms-word.template.macroEnabled", "docm"}, {"wordprocessingml.document.main", "docx"},
			{"spreadsheetml.template.main", "xltx"}, {"ms-excel.sheet.macroEnabled", "xlsm"}, {"ms-excel.template.macroEnabled", "xlsm"}, {"ms-excel.sheet.binary", "xlsb"}, {"spreadsheetml.sheet.main", "xlsx"},
			{"presentationml.template.main", "potx"}, {"presentationml.slideshow.main", "ppsx"}, {"ms-powerpoint.presentation.macroEnabled", "pptm"}, {"ms-powerpoint.slideshow.macroEnabled", "pptm"}, {"presentationml.presentation.main", "pptx"},
			{"ms-visio.drawing", "vsdx"}, {"3dmanufacturing-3dmodel", "3mf"}, {"package.xps-fixeddocument", "xps"},
		}
		for _, k := range kinds {
			if strings.Contains(types, k.mark) {
				return []Candidate{found(k.id, 99, "[Content_Types].xml 里写着 "+k.mark)}, details
			}
		}
	}
	switch {
	case exists("AndroidManifest.xml") && exists("classes.jar"):
		return []Candidate{found("aar", 98, inside("AndroidManifest.xml 和 classes.jar"))}, details
	case exists("AndroidManifest.xml"):
		return []Candidate{found("apk", 99, inside("AndroidManifest.xml"))}, details
	case exists("BundleConfig.pb"):
		return []Candidate{found("aab", 98, inside("BundleConfig.pb"))}, details
	case first("*.apk") != "" && (exists("manifest.json") || exists("toc.pb") || exists("info.json")):
		return []Candidate{found("xapk", 96, inside(first("*.apk")))}, details
	case first("Payload/*.app/Info.plist") != "" || prefix("Payload/") && first("Payload/*.app/") != "":
		return []Candidate{found("ipa", 99, inside("Payload/*.app"))}, details
	case exists("module.json") && (prefix("ets/") || prefix("resources/") || exists("pack.info")):
		return []Candidate{found("hap", 96, inside("module.json"))}, details
	case exists("AppxManifest.xml") || exists("AppxMetadata/AppxBundleManifest.xml"):
		return []Candidate{found("msix", 99, inside("AppxManifest.xml"))}, details
	case exists("extension.vsixmanifest"):
		return []Candidate{found("vsix", 99, inside("extension.vsixmanifest"))}, details
	case first("*.nuspec") != "":
		return []Candidate{found("nupkg", 98, inside(first("*.nuspec")))}, details
	case first("*.dist-info/WHEEL") != "":
		return []Candidate{found("whl", 99, inside(first("*.dist-info/WHEEL")))}, details
	case exists("META-INF/mozilla.rsa") || exists("install.rdf"):
		return []Candidate{found("xpi", 98, inside("Firefox 的签名"))}, details
	case exists("OFD.xml"):
		return []Candidate{found("ofd", 99, inside("OFD.xml"))}, details
	case exists("FixedDocSeq.fdseq") || exists("FixedDocumentSequence.fdseq"):
		return []Candidate{found("xps", 98, inside("FixedDocSeq.fdseq"))}, details
	case exists("Index/Presentation.iwa") || first("Index/Slide*.iwa") != "":
		return []Candidate{found("key", 98, inside("Index 里的幻灯片"))}, details
	case exists("Index/CalculationEngine.iwa") && exists("Index/Document.iwa") && prefix("Index/Tables/"):
		return []Candidate{found("numbers", 85, inside("Index/CalculationEngine.iwa"))}, details
	case exists("Index/Document.iwa"):
		return []Candidate{found("iwork", 97, inside("Index/Document.iwa"))}, details
	case exists("content.json") && exists("metadata.json") || exists("content.xml") && exists("meta.xml") && exists("META-INF/manifest.xml"):
		return []Candidate{found("xmind", 92, inside("XMind 的内容文件"))}, details
	case exists("document.json") && exists("meta.json") && prefix("pages/"):
		return []Candidate{found("sketch", 98, inside("document.json 和 pages"))}, details
	case exists("Document.archive") && exists("QuickLook/Thumbnail.png"):
		return []Candidate{found("procreate", 97, inside("Document.archive"))}, details
	case exists("doc.kml"):
		return []Candidate{found("kmz", 98, inside("doc.kml"))}, details
	case len(z.File) > 0 && (strings.HasSuffix(z.File[0].Name, ".usdc") || strings.HasSuffix(z.File[0].Name, ".usda")):
		return []Candidate{found("usdz", 97, inside(z.File[0].Name))}, details
	case exists("data.pkl") || first("*/data.pkl") != "":
		return []Candidate{found("pt", 96, inside("data.pkl"))}, details
	case len(z.File) > 0 && !slices.ContainsFunc(z.File, func(f *zip.File) bool { return !strings.HasSuffix(f.Name, ".npy") }):
		return []Candidate{found("npz", 97, "压缩包里全是 .npy")}, details
	case prefix("WEB-INF/"):
		return []Candidate{found("war", 97, inside("WEB-INF"))}, details
	case exists("META-INF/MANIFEST.MF"):
		return []Candidate{found("jar", 97, inside("META-INF/MANIFEST.MF"))}, details
	case images >= 3 && images*10 >= len(z.File)*9 && s.ext == "cbz":
		return []Candidate{found("cbz", 90, "压缩包里几乎都是图片")}, details
	}
	return nil, details
}

// --- 旧版 Office（OLE 复合文档） ---

// oleNames 读出复合文档里各个流的名字。只沿着目录走，不读内容。
func (s *source) oleNames() (names []string, rootCLSID []byte) {
	h := s.read(0, 512)
	if len(h) < 512 {
		return nil, nil
	}
	le := binary.LittleEndian
	shift := le.Uint16(h[30:])
	if shift != 9 && shift != 12 {
		return nil, nil
	}
	size := int64(1) << shift
	at := func(sector uint32) int64 { return (int64(sector) + 1) * size }
	next := func(sector uint32) uint32 {
		index := int64(sector) / (size / 4)
		if index >= 109 {
			return 0xFFFFFFFE // 很大的文件，目录一般在前面，够用了
		}
		b := s.read(at(le.Uint32(h[76+index*4:]))+int64(sector)%(size/4)*4, 4)
		if len(b) < 4 {
			return 0xFFFFFFFE
		}
		return le.Uint32(b)
	}
	sector := le.Uint32(h[48:])
	for range 64 {
		if sector >= 0xFFFFFFFA {
			break
		}
		dir := s.read(at(sector), int(size))
		for i := 0; i+128 <= len(dir); i += 128 {
			e := dir[i : i+128]
			n := int(le.Uint16(e[64:]))
			if e[66] == 0 || n < 2 || n > 64 {
				continue
			}
			u := make([]uint16, n/2-1)
			for j := range u {
				u[j] = le.Uint16(e[j*2:])
			}
			names = append(names, string(utf16.Decode(u)))
			if e[66] == 5 {
				rootCLSID = slices.Clone(e[80:96])
			}
		}
		sector = next(sector)
	}
	return names, rootCLSID
}

func (s *source) ole() ([]Candidate, []Detail) {
	names, clsid := s.oleNames()
	has := func(n string) bool { return slices.Contains(names, n) }
	inside := func(n string) string { return "复合文档里有 " + n }
	for _, k := range []struct{ stream, id string }{
		{"EncryptedPackage", "ole-lock"}, {"WordDocument", "ole-doc"}, {"Workbook", "ole-xls"}, {"Book", "ole-xls"},
		{"PowerPoint Document", "ole-ppt"}, {"VisioDocument", "ole-vsd"}, {"__properties_version1.0", "ole-msg"},
		{"Quill", "ole-pub"}, {"HwpSummaryInformation", "ole-hwp"}, {"\x05HwpSummaryInformation", "ole-hwp"}, {"Catalog", "ole-db"},
	} {
		if has(k.stream) {
			return []Candidate{found(k.id, 99, inside(strings.TrimLeft(k.stream, "\x05")))}, nil
		}
	}
	if len(clsid) == 16 && clsid[0]&^6 == 0x80 && clsid[1] == 0x10 && clsid[2] == 0x0C { // 安装包、补丁、转换文件
		return []Candidate{found("ole-msi", 98, "复合文档的类型是 Windows 安装包")}, nil
	}
	if len(names) > 1 {
		return nil, []Detail{{"里面的数据", clip(strings.Join(names[1:min(len(names), 8)], "、"), 160)}}
	}
	return nil, nil
}

// --- 程序 ---

var peMachines = map[uint16]string{
	pe.IMAGE_FILE_MACHINE_I386: "32 位（x86）", pe.IMAGE_FILE_MACHINE_AMD64: "64 位（x64）",
	pe.IMAGE_FILE_MACHINE_ARM64: "ARM64", pe.IMAGE_FILE_MACHINE_ARMNT: "ARM 32 位",
}

func (s *source) pe() (Candidate, []Detail) {
	b := s.read(60, 4)
	if len(b) == 4 {
		off := int64(binary.LittleEndian.Uint32(b))
		switch sig := s.read(off, 4); {
		case len(sig) >= 2 && string(sig[:2]) == "NE":
			return found("ne", 97, "开头是 MZ，后面有 NE 标记"), nil
		case string(sig) != "PE\x00\x00":
			return found("dos", 55, "开头是 MZ，但没有 Windows 程序的 PE 标记"), nil
		}
	}
	f, err := pe.NewFile(io.NewSectionReader(s.r, 0, s.size))
	if err != nil {
		return found("exe", 85, "有 PE 标记，但里面不完整"), []Detail{{"问题", "文件头读不全，可能损坏了"}}
	}
	var details []Detail
	if m := peMachines[f.Machine]; m != "" {
		details = append(details, Detail{"适用的系统", m})
	}
	var subsystem uint16
	var dirs []pe.DataDirectory
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		subsystem, dirs = h.Subsystem, h.DataDirectory[:]
	case *pe.OptionalHeader64:
		subsystem, dirs = h.Subsystem, h.DataDirectory[:]
	}
	dir := func(i int) bool { return i < len(dirs) && dirs[i].VirtualAddress != 0 && dirs[i].Size != 0 }
	if dir(pe.IMAGE_DIRECTORY_ENTRY_COM_DESCRIPTOR) {
		details = append(details, Detail{"开发平台", ".NET"})
	}
	if dir(pe.IMAGE_DIRECTORY_ENTRY_SECURITY) {
		details = append(details, Detail{"数字签名", "有（没有验证是不是有效）"})
	} else {
		details = append(details, Detail{"数字签名", "没有"})
	}
	id, why := "exe", "有 Windows 程序的 PE 标记"
	switch {
	case subsystem == pe.IMAGE_SUBSYSTEM_NATIVE:
		id, why = "sys", "PE 文件，运行在系统内核里"
	case subsystem >= pe.IMAGE_SUBSYSTEM_EFI_APPLICATION && subsystem <= pe.IMAGE_SUBSYSTEM_EFI_ROM:
		id, why = "efi", "PE 文件，在开机时由 UEFI 运行"
	case f.Characteristics&pe.IMAGE_FILE_DLL != 0:
		id, why = "dll", "PE 文件，标着是动态库"
	case subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI:
		details = append(details, Detail{"界面", "命令行"})
	case subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI:
		details = append(details, Detail{"界面", "窗口"})
	}
	// 常见的安装程序会在文件里留下名字。
	for _, k := range []struct{ mark, name string }{{"Nullsoft Inst", "NSIS 安装程序"}, {"Inno Setup", "Inno Setup 安装程序"}, {"7zS.sfx", "7-Zip 自解压"}, {"WinRAR SFX", "WinRAR 自解压"}} {
		if s.contains(k.mark, 2<<20) {
			details = append(details, Detail{"打包方式", k.name})
			break
		}
	}
	return found(id, 99, why), details
}

// contains 在文件的前 limit 个字节里找一段文字。
func (s *source) contains(mark string, limit int) bool {
	return bytes.Contains(s.read(0, limit), []byte(mark))
}

func (s *source) elf() ([]Candidate, []Detail) {
	f, err := elf.NewFile(io.NewSectionReader(s.r, 0, s.size))
	if err != nil {
		return nil, []Detail{{"问题", "文件头读不全，可能损坏了"}}
	}
	bits := map[elf.Class]string{elf.ELFCLASS32: "32 位", elf.ELFCLASS64: "64 位"}[f.Class]
	details := []Detail{{"芯片", strings.TrimSpace(bits + " " + strings.TrimPrefix(f.Machine.String(), "EM_"))}}
	why := "开头是 ELF 标记"
	switch f.Type {
	case elf.ET_REL:
		return []Candidate{found("o", 98, why+"，类型是目标文件")}, details
	case elf.ET_CORE:
		return []Candidate{found("core", 98, why+"，类型是转储")}, details
	case elf.ET_DYN:
		// 现在的程序也编译成可以随意搬动的，看有没有指定加载器来区分。
		if !slices.ContainsFunc(f.Progs, func(p *elf.Prog) bool { return p.Type == elf.PT_INTERP }) {
			return []Candidate{found("so", 97, why+"，类型是动态库")}, details
		}
	}
	return []Candidate{found("elf", 98, why+"，类型是程序")}, details
}

func machoDetails(s *source) []Detail {
	r := io.NewSectionReader(s.r, 0, s.size)
	cpu := func(c macho.Cpu) string {
		switch c {
		case macho.CpuAmd64:
			return "Intel 64 位"
		case macho.CpuArm64:
			return "Apple 芯片（arm64）"
		case macho.Cpu386:
			return "Intel 32 位"
		}
		return strings.TrimPrefix(c.String(), "Cpu")
	}
	kind := func(t macho.Type) string {
		switch t {
		case macho.TypeExec:
			return "程序"
		case macho.TypeDylib:
			return "动态库"
		case macho.TypeBundle:
			return "插件"
		case macho.TypeObj:
			return "目标文件"
		}
		return ""
	}
	var cpus []string
	var typ macho.Type
	if fat, err := macho.NewFatFile(r); err == nil {
		for _, a := range fat.Arches {
			cpus, typ = append(cpus, cpu(a.Cpu)), a.Type
		}
	} else if f, err := macho.NewFile(r); err == nil {
		cpus, typ = append(cpus, cpu(f.Cpu)), f.Type
	}
	if len(cpus) == 0 {
		return nil
	}
	out := []Detail{{"芯片", strings.Join(cpus, "、")}}
	if k := kind(typ); k != "" {
		out = append(out, Detail{"类型", k})
	}
	return out
}

// --- GZIP ---

func unpack(r io.Reader) []byte {
	buf := make([]byte, 4096)
	n, _ := io.ReadFull(r, buf)
	return buf[:n]
}

func isTar(b []byte) bool { return len(b) > 262 && string(b[257:262]) == "ustar" }

func (s *source) gzip() ([]Candidate, []Detail) {
	z, err := gzip.NewReader(io.NewSectionReader(s.r, 0, s.size))
	if err != nil {
		return nil, []Detail{{"问题", "解不开，可能损坏了"}}
	}
	var details []Detail
	if z.Name != "" {
		details = append(details, Detail{"原来的文件名", clip(z.Name, 100)})
	}
	b := unpack(z)
	switch {
	case isTar(b):
		return []Candidate{found("tgz", 98, "解开以后是 TAR 归档")}, details
	case bytes.Contains(b, []byte("<svg")):
		return []Candidate{found("svgz", 96, "解开以后是 SVG")}, details
	}
	if rep, err := analyze(bytes.NewReader(b), int64(len(b)), z.Name); err == nil && len(rep.Candidates) > 0 && rep.Candidates[0].Score >= 75 {
		details = append(details, Detail{"里面", rep.Candidates[0].Name})
	}
	return nil, details
}

func bytesText(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
