package dict

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
)

// 词典数据放在自己的有序表文件里，不为它带一个数据库：
//
//	magic | 压缩的数据块… | 压缩的目录 | 目录位置(8) 目录长度(4) 条目数(4) magic
//
// 条目按键排好序，每块约 64 KB，目录只记每块的第一个键。查一个词只用二分找到那一块、解压、
// 顺着扫过去；目录常驻内存也只有几十 KB，77 万词条的词典不占内存。
const (
	tableMagic = "YPDICT01"
	blockSize  = 64 << 10
	footerSize = 8 + 4 + 4 + len(tableMagic)
)

// Record 是表里的一条：同一个键可以有多条（多音字、大小写不同的词）。
type Record struct {
	Key   string
	Value string
}

// writeTable 把记录排好序写成表文件。先写临时文件再改名，中途退出不会留下半个词典。
func writeTable(path string, records []Record) error {
	sort.SliceStable(records, func(i, j int) bool { return records[i].Key < records[j].Key })
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	if _, err := w.WriteString(tableMagic); err != nil {
		return err
	}
	offset := uint64(len(tableMagic))
	var index, block, packed bytes.Buffer
	first := ""
	flush := func() error {
		if block.Len() == 0 {
			return nil
		}
		packed.Reset()
		if err := deflate(&packed, block.Bytes()); err != nil {
			return err
		}
		putString(&index, first)
		index.Write(binary.AppendUvarint(nil, offset))
		index.Write(binary.AppendUvarint(nil, uint64(packed.Len())))
		offset += uint64(packed.Len())
		block.Reset()
		_, err := w.Write(packed.Bytes())
		return err
	}
	last := ""
	for _, r := range records {
		// 同一个键的几条不拆到两块里，查的时候只用看一块。
		if block.Len() >= blockSize && r.Key != last {
			if err := flush(); err != nil {
				return err
			}
		}
		if block.Len() == 0 {
			first = r.Key
		}
		putString(&block, r.Key)
		putString(&block, r.Value)
		last = r.Key
	}
	if err := flush(); err != nil {
		return err
	}
	packed.Reset()
	if err := deflate(&packed, index.Bytes()); err != nil {
		return err
	}
	footer := binary.LittleEndian.AppendUint64(nil, offset)
	footer = binary.LittleEndian.AppendUint32(footer, uint32(packed.Len()))
	footer = binary.LittleEndian.AppendUint32(footer, uint32(len(records)))
	footer = append(footer, tableMagic...)
	if _, err := w.Write(append(packed.Bytes(), footer...)); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func deflate(dst *bytes.Buffer, src []byte) error {
	z, err := flate.NewWriter(dst, flate.BestCompression)
	if err != nil {
		return err
	}
	if _, err := z.Write(src); err != nil {
		return err
	}
	return z.Close()
}

func putString(b *bytes.Buffer, s string) {
	b.Write(binary.AppendUvarint(nil, uint64(len(s))))
	b.WriteString(s)
}

var errCorrupt = errors.New("词典文件损坏，请在「设置 → 翻译」里删除后重新下载")

// cut 取出一个带长度的字段，返回剩下的部分。
func cut(b []byte) (field, rest []byte, err error) {
	n, w := binary.Uvarint(b)
	if w <= 0 || uint64(len(b)-w) < n {
		return nil, nil, errCorrupt
	}
	return b[w : w+int(n)], b[w+int(n):], nil
}

// cutRecord 取出一条记录。没有转成字符串：一块里有几百条，用得上的往往只有一条。
func cutRecord(b []byte) (key, value, rest []byte, err error) {
	if key, rest, err = cut(b); err == nil {
		value, rest, err = cut(rest)
	}
	return
}

type blockRef struct {
	first  string
	offset int64
	size   int
}

// table 是打开的表文件。
type table struct {
	f      *os.File
	blocks []blockRef
	count  int
}

func openTable(path string) (*table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	t, err := readTable(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return t, nil
}

func readTable(f *os.File) (*table, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < int64(footerSize+len(tableMagic)) {
		return nil, errCorrupt
	}
	footer := make([]byte, footerSize)
	if _, err := f.ReadAt(footer, st.Size()-int64(footerSize)); err != nil {
		return nil, err
	}
	if string(footer[16:]) != tableMagic {
		return nil, errCorrupt
	}
	offset := int64(binary.LittleEndian.Uint64(footer))
	size := int64(binary.LittleEndian.Uint32(footer[8:]))
	if offset < 0 || offset+size+int64(footerSize) != st.Size() {
		return nil, errCorrupt
	}
	raw, err := inflateAt(f, offset, int(size))
	if err != nil {
		return nil, err
	}
	t := &table{f: f, count: int(binary.LittleEndian.Uint32(footer[12:]))}
	for len(raw) > 0 {
		var ref blockRef
		var first []byte
		if first, raw, err = cut(raw); err != nil {
			return nil, err
		}
		ref.first = string(first)
		off, w := binary.Uvarint(raw)
		if w <= 0 {
			return nil, errCorrupt
		}
		raw = raw[w:]
		n, w := binary.Uvarint(raw)
		if w <= 0 || int64(off)+int64(n) > offset {
			return nil, errCorrupt
		}
		raw = raw[w:]
		ref.offset, ref.size = int64(off), int(n)
		t.blocks = append(t.blocks, ref)
	}
	return t, nil
}

// inflaters 留着用过的解压器：纠正拼写一次要解压上百块，每次新建的开销比解压本身还大。
var inflaters = sync.Pool{New: func() any { return flate.NewReader(nil) }}

func inflateAt(f *os.File, offset int64, size int) ([]byte, error) {
	packed := make([]byte, size)
	if _, err := f.ReadAt(packed, offset); err != nil {
		return nil, fmt.Errorf("%w（%v）", errCorrupt, err)
	}
	z := inflaters.Get().(io.ReadCloser)
	defer inflaters.Put(z)
	if err := z.(flate.Resetter).Reset(bytes.NewReader(packed), nil); err != nil {
		return nil, err
	}
	out := bytes.NewBuffer(make([]byte, 0, blockSize+blockSize/4))
	if _, err := out.ReadFrom(z); err != nil {
		return nil, fmt.Errorf("%w（%v）", errCorrupt, err)
	}
	return out.Bytes(), nil
}

func (t *table) close() { _ = t.f.Close() }

// scan 从键 from 开始按顺序给出记录，直到 fn 返回 false。
func (t *table) scan(from string, fn func(Record) bool) error {
	i := sort.Search(len(t.blocks), func(i int) bool { return t.blocks[i].first > from }) - 1
	for i = max(i, 0); i < len(t.blocks); i++ {
		raw, err := inflateAt(t.f, t.blocks[i].offset, t.blocks[i].size)
		if err != nil {
			return err
		}
		for len(raw) > 0 {
			var key, value []byte
			if key, value, raw, err = cutRecord(raw); err != nil {
				return err
			}
			if string(key) >= from && !fn(Record{string(key), string(value)}) {
				return nil
			}
		}
	}
	return nil
}

// get 返回某个键的全部记录。
func (t *table) get(key string) ([]string, error) {
	var out []string
	err := t.scan(key, func(r Record) bool {
		if r.Key != key {
			return false
		}
		out = append(out, r.Value)
		return true
	})
	return out, err
}

// prefix 给出以 p 开头的记录，最多看 limit 条。
func (t *table) prefix(p string, limit int, fn func(Record)) error {
	return t.scan(p, func(r Record) bool {
		if !strings.HasPrefix(r.Key, p) || limit <= 0 {
			return false
		}
		limit--
		fn(r)
		return true
	})
}

// each 查一批键，命中的按键的顺序交给 fn。落在同一块里的只解压一次、顺着走一遍。
func (t *table) each(keys []string, fn func(Record)) error {
	if len(t.blocks) == 0 {
		return nil
	}
	sort.Strings(keys)
	for len(keys) > 0 {
		i := max(sort.Search(len(t.blocks), func(i int) bool { return t.blocks[i].first > keys[0] })-1, 0)
		n := len(keys)
		if i+1 < len(t.blocks) {
			n = max(sort.SearchStrings(keys, t.blocks[i+1].first), 1)
		}
		raw, err := inflateAt(t.f, t.blocks[i].offset, t.blocks[i].size)
		if err != nil {
			return err
		}
		for want := keys[:n]; len(raw) > 0 && len(want) > 0; {
			var key, value []byte
			if key, value, raw, err = cutRecord(raw); err != nil {
				return err
			}
			for len(want) > 0 && want[0] < string(key) {
				want = want[1:]
			}
			if len(want) > 0 && want[0] == string(key) {
				fn(Record{want[0], string(value)})
			}
		}
		keys = keys[n:]
	}
	return nil
}
