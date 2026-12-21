package main

// Reads an NTFS drive's master file table (MFT) straight from the volume. The table lists every
// file with its size, so a whole drive is measured in one sequential read instead of opening
// every folder - the way WizTree does it. Read-only.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	mftRoot      = 5  // record number of the drive's top folder
	mftFirstUser = 24 // records below this are NTFS's own files
	attrStandard = 0x10
	attrList     = 0x20
	attrFileName = 0x30
	attrData     = 0x80
	attrReparse  = 0xC0
	refMask      = 1<<48 - 1
)

type run struct{ lcn, clusters int64 } // lcn -1 = a hole

type ntfsVolume struct {
	r           io.ReaderAt
	clusterSize int64
	recordSize  int64
	runs        []run // where the MFT itself is
	records     int64
}

func openNTFS(r io.ReaderAt) (*ntfsVolume, error) {
	b := make([]byte, 4096)
	if _, err := r.ReadAt(b, 0); err != nil {
		return nil, err
	}
	if string(b[3:11]) != "NTFS    " {
		return nil, errors.New("not an NTFS drive")
	}
	sector := int64(binary.LittleEndian.Uint16(b[0x0B:]))
	perCluster := int64(b[0x0D])
	if perCluster > 0x80 { // large clusters are stored as a negative power of two
		perCluster = 1 << (256 - perCluster)
	}
	v := &ntfsVolume{r: r, clusterSize: sector * perCluster}
	if n := int8(b[0x40]); n < 0 {
		if n < -20 {
			return nil, errors.New("odd NTFS record size")
		}
		v.recordSize = 1 << uint(-n)
	} else {
		v.recordSize = int64(n) * v.clusterSize
	}
	if sector < 256 || sector > 4096 || v.clusterSize <= 0 || v.clusterSize > 4<<20 || v.recordSize < 512 || v.recordSize > 64<<10 {
		return nil, errors.New("odd NTFS layout")
	}
	return v, v.findMFT(int64(binary.LittleEndian.Uint64(b[0x30:])) * v.clusterSize)
}

// findMFT reads record 0, which describes the MFT itself. A very fragmented MFT continues in
// further records, named by an attribute list.
func (v *ntfsVolume) findMFT(off int64) error {
	size := max(v.recordSize, 4096) // raw volumes only read whole sectors
	buf := make([]byte, size)
	if _, err := v.r.ReadAt(buf, off); err != nil {
		return err
	}
	rec := buf[:v.recordSize]
	if !fixup(rec) {
		return errors.New("the MFT's first record is damaged")
	}
	var bytes int64
	var list []byte
	var err error
	eachAttr(rec, func(typ uint32, a []byte) {
		switch {
		case typ == attrData && a[9] == 0 && a[8] == 1 && len(a) >= 0x40:
			bytes = int64(binary.LittleEndian.Uint64(a[0x30:]))
			v.runs = append(v.runs, parseRuns(a)...)
		case typ == attrList:
			list, err = v.attrValue(a)
		}
	})
	if err != nil {
		return err
	}
	seen := map[int64]bool{0: true}
	for len(list) >= 0x1A {
		n := int(binary.LittleEndian.Uint16(list[4:]))
		if n < 0x1A || n > len(list) {
			break
		}
		ref := int64(binary.LittleEndian.Uint64(list[0x10:]) & refMask)
		if binary.LittleEndian.Uint32(list) == attrData && list[6] == 0 && !seen[ref] {
			seen[ref] = true
			more, err := v.readRecord(ref)
			if err != nil {
				return err
			}
			eachAttr(more, func(typ uint32, a []byte) {
				if typ == attrData && a[9] == 0 && a[8] == 1 {
					v.runs = append(v.runs, parseRuns(a)...)
				}
			})
		}
		list = list[n:]
	}
	var have int64
	for _, r := range v.runs {
		have += r.clusters * v.clusterSize
	}
	if bytes <= 0 || have < bytes {
		return errors.New("couldn't find the whole MFT")
	}
	v.records = bytes / v.recordSize
	return nil
}

func (v *ntfsVolume) attrValue(a []byte) ([]byte, error) {
	if a[8] == 0 {
		return resident(a), nil
	}
	if len(a) < 0x40 {
		return nil, errors.New("damaged attribute")
	}
	size := int64(binary.LittleEndian.Uint64(a[0x30:]))
	if size < 0 || size > 16<<20 {
		return nil, errors.New("damaged attribute")
	}
	var out []byte
	for _, r := range parseRuns(a) {
		if r.lcn < 0 || r.clusters*v.clusterSize > 32<<20 {
			return nil, errors.New("damaged attribute")
		}
		b := make([]byte, r.clusters*v.clusterSize)
		if _, err := v.r.ReadAt(b, r.lcn*v.clusterSize); err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	if int64(len(out)) < size {
		return nil, errors.New("damaged attribute")
	}
	return out[:size], nil
}

func (v *ntfsVolume) readRecord(n int64) ([]byte, error) {
	want := n * v.recordSize
	for _, r := range v.runs {
		l := r.clusters * v.clusterSize
		if want >= l {
			want -= l
			continue
		}
		start := r.lcn*v.clusterSize + want
		aligned := start &^ 4095
		b := make([]byte, (start-aligned+v.recordSize+4095)&^4095)
		if _, err := v.r.ReadAt(b, aligned); err != nil {
			return nil, err
		}
		rec := b[start-aligned:][:v.recordSize]
		if !fixup(rec) {
			return nil, errors.New("damaged MFT record")
		}
		return rec, nil
	}
	return nil, errors.New("MFT record out of range")
}

// fixup checks a record and puts back the last two bytes of each sector, which NTFS swaps out to
// detect half-written records.
func fixup(rec []byte) bool {
	if len(rec) < 0x30 || string(rec[:4]) != "FILE" {
		return false
	}
	off, n := int(binary.LittleEndian.Uint16(rec[4:])), int(binary.LittleEndian.Uint16(rec[6:]))
	if n < 2 || off+2*n > len(rec) || (n-1)*512 > len(rec) {
		return false
	}
	for i := 1; i < n; i++ {
		end := i*512 - 2
		if rec[end] != rec[off] || rec[end+1] != rec[off+1] {
			return false
		}
		rec[end], rec[end+1] = rec[off+2*i], rec[off+2*i+1]
	}
	return true
}

func eachAttr(rec []byte, f func(typ uint32, a []byte)) {
	off := int(binary.LittleEndian.Uint16(rec[0x14:]))
	for off+0x18 <= len(rec) {
		typ := binary.LittleEndian.Uint32(rec[off:])
		n := int(binary.LittleEndian.Uint32(rec[off+4:]))
		if typ == 0xFFFFFFFF || n < 0x18 || off+n > len(rec) {
			return
		}
		f(typ, rec[off:off+n])
		off += n
	}
}

func resident(a []byte) []byte {
	n, off := int(binary.LittleEndian.Uint32(a[0x10:])), int(binary.LittleEndian.Uint16(a[0x14:]))
	if n < 0 || off+n > len(a) {
		return nil
	}
	return a[off : off+n]
}

func parseRuns(a []byte) []run {
	if len(a) < 0x40 {
		return nil
	}
	off := int(binary.LittleEndian.Uint16(a[0x20:]))
	var out []run
	var lcn int64
	for off < len(a) && a[off] != 0 {
		ln, on := int(a[off]&15), int(a[off]>>4)
		off++
		if ln == 0 || ln > 8 || on > 8 || off+ln+on > len(a) {
			return out
		}
		n := leInt(a[off:off+ln], false)
		off += ln
		if n <= 0 {
			return out
		}
		if on == 0 {
			out = append(out, run{-1, n})
			continue
		}
		lcn += leInt(a[off:off+on], true)
		off += on
		out = append(out, run{lcn, n})
	}
	return out
}

func leInt(b []byte, signed bool) int64 {
	var v int64
	for i := len(b) - 1; i >= 0; i-- {
		v = v<<8 | int64(b[i])
	}
	if signed && len(b) < 8 && b[len(b)-1]&0x80 != 0 {
		v -= 1 << (8 * uint(len(b)))
	}
	return v
}

// dataBytes is the disk space one data stream uses (each stream counts once, from its first part).
func dataBytes(a []byte) int64 {
	if a[8] == 0 {
		return int64(binary.LittleEndian.Uint32(a[0x10:]))
	}
	if len(a) < 0x40 || binary.LittleEndian.Uint64(a[0x10:]) != 0 {
		return 0
	}
	n := int64(binary.LittleEndian.Uint64(a[0x28:]))
	// Compressed or sparse: the space really used is stored separately.
	if binary.LittleEndian.Uint16(a[0x0C:])&0x80FF != 0 && binary.LittleEndian.Uint16(a[0x20:]) >= 0x48 && len(a) >= 0x48 {
		n = int64(binary.LittleEndian.Uint64(a[0x40:]))
	}
	return max(n, 0)
}

// tree reads the whole table. A file with several names (hard links) is listed under one of them,
// so its size counts once.
func (v *ntfsVolume) tree(ctx context.Context, root string, progress func(n int)) (*diskTree, error) {
	if v.records > 200e6 {
		return nil, errors.New("the MFT is too big")
	}
	t := &diskTree{root: root, nodes: make([]treeNode, v.records)}
	type chunk struct {
		buf   []byte
		first int64
		err   error
	}
	const chunkSize = 4 << 20
	pool := make(chan []byte, 3)
	for i := 0; i < cap(pool); i++ {
		pool <- make([]byte, chunkSize)
	}
	chunks := make(chan chunk, cap(pool))
	stop := make(chan struct{})
	defer close(stop)
	go func() { // read ahead while the previous chunk is being parsed
		defer close(chunks)
		var rec, carry int64
		var held []byte // a record split across two pieces of the MFT (records bigger than a cluster)
		send := func(c chunk) bool {
			select {
			case chunks <- c:
				return true
			case <-stop:
				return false
			}
		}
		for _, r := range v.runs {
			for done, total := int64(0), r.clusters*v.clusterSize; done < total && rec < v.records; {
				var buf []byte
				select {
				case buf = <-pool:
				case <-stop:
					return
				}
				buf = buf[:cap(buf)]
				carry = int64(copy(buf, held))
				n := min(int64(len(buf))-chunkSize/4, total-done) // leaves room for the carried part
				if r.lcn < 0 {
					send(chunk{err: errors.New("hole in the MFT")})
					return
				}
				if _, err := v.r.ReadAt(buf[carry:carry+n], r.lcn*v.clusterSize+done); err != nil {
					send(chunk{err: fmt.Errorf("reading the MFT: %w", err)})
					return
				}
				done += n
				whole := (carry + n) / v.recordSize * v.recordSize
				held = append(held[:0:0], buf[whole:carry+n]...)
				if !send(chunk{buf: buf[:whole], first: rec}) {
					return
				}
				rec += whole / v.recordSize
			}
		}
	}()
	best := make([]uint8, v.records) // how good the name found so far is
	for c := range chunks {
		if c.err != nil {
			return nil, c.err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for i := int64(0); i*v.recordSize < int64(len(c.buf)); i++ {
			if n := c.first + i; n < v.records {
				v.addRecord(t, best, n, c.buf[i*v.recordSize:(i+1)*v.recordSize])
			}
		}
		progress(int(min(c.first+int64(len(c.buf))/v.recordSize, v.records)))
		pool <- c.buf
	}
	if !t.nodes[mftRoot].dir {
		return nil, errors.New("no top folder in the MFT")
	}
	t.link(mftRoot)
	return t, nil
}

func (v *ntfsVolume) addRecord(t *diskTree, best []uint8, n int64, rec []byte) {
	if !fixup(rec) {
		return
	}
	flags := binary.LittleEndian.Uint16(rec[0x16:])
	if flags&1 == 0 { // deleted
		return
	}
	base := int64(binary.LittleEndian.Uint64(rec[0x20:]) & refMask)
	if base == 0 {
		base = n
	} // else: the rest of another record's attributes
	if base >= int64(len(t.nodes)) || (base < mftFirstUser && base != mftRoot) {
		return
	}
	node := &t.nodes[base]
	if base == n {
		node.dir = flags&2 != 0
	}
	eachAttr(rec, func(typ uint32, a []byte) {
		switch typ {
		case attrFileName:
			f := resident(a)
			if a[8] != 0 || len(f) < 0x42 || len(f) < 0x42+2*int(f[0x40]) {
				return
			}
			rank := uint8(2)
			if f[0x41] == 2 { // the short 8.3 name
				rank = 1
			}
			parent := int64(binary.LittleEndian.Uint64(f) & refMask)
			if rank <= best[base] || parent >= int64(len(t.nodes)) || base == mftRoot {
				return
			}
			best[base] = rank
			node.parent = int32(parent)
			t.setName(node, utf16At(f[0x42:], int(f[0x40])))
		case attrStandard:
			if b := resident(a); len(b) >= 16 && !node.dir { // 100 ns steps since 1601
				node.mtime = unixTime(int64(binary.LittleEndian.Uint64(b[8:])/1e7) - 11644473600)
			}
		case attrData:
			node.size += dataBytes(a)
		case attrReparse: // a link or junction: what it points to is counted where it really is
			if b := resident(a); len(b) >= 4 && binary.LittleEndian.Uint32(b)&0x20000000 != 0 {
				node.link = true
			}
		}
	})
}

func utf16At(b []byte, n int) []byte {
	out := make([]byte, 0, n+8)
	for i := 0; i < n; i++ {
		c := rune(binary.LittleEndian.Uint16(b[2*i:]))
		if utf16.IsSurrogate(c) && i+1 < n {
			if d := utf16.DecodeRune(c, rune(binary.LittleEndian.Uint16(b[2*i+2:]))); d != utf8.RuneError {
				c = d
				i++
			}
		}
		out = utf8.AppendRune(out, c)
	}
	return out
}
