package main

// The disk explorer: a drive is measured once, kept in memory, and every folder is then answered
// from that copy, so opening folders is instant however deep they are.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type diskEntry struct {
	Name  string  `json:"name"`
	Path  string  `json:"path"`
	GB    float64 `json:"gb"`
	Bytes int64   `json:"bytes"`
	Dir   bool    `json:"dir"`
	// Unix seconds; 0 or left out = not known. For a folder, Changed is its newest file.
	Changed  int64 `json:"changed,omitempty"`
	Created  int64 `json:"created,omitempty"`
	Accessed int64 `json:"accessed,omitempty"`
	// Snapshots is how many snapshots are kept in this folder. Their size isn't measured.
	Snapshots int `json:"snapshots,omitempty"`
}

type treeNode struct {
	size        int64 // folders: everything inside, once linked
	name        uint32
	parent      int32
	first, next int32 // children (0 = none; node 0 is never a child)
	nlen        uint16
	mtime       uint32 // last change; folders: the newest file inside
	dir, link   bool
	snaps       uint16 // a folder of snapshots that was left out: how many
}

type diskTree struct {
	root    string // "C:\" or "/"
	top     int32
	nodes   []treeNode
	names   []byte
	files   int
	how     string
	scanned time.Time
	took    time.Duration
}

func (t *diskTree) setName(n *treeNode, name []byte) {
	if len(name) > 1<<16-1 || uint64(len(t.names)+len(name)) > 1<<32-1 {
		return
	}
	n.name, n.nlen = uint32(len(t.names)), uint16(len(name))
	t.names = append(t.names, name...)
}

func (t *diskTree) nameOf(i int32) string {
	n := &t.nodes[i]
	return string(t.names[n.name : uint32(n.name)+uint32(n.nlen)])
}

// link builds the child lists from the parents and adds up folder sizes, from the top down, so
// anything not reachable from the top (damaged or orphaned entries) is left out.
func (t *diskTree) link(top int32) {
	t.top = top
	for i := range t.nodes {
		n := &t.nodes[i]
		if int32(i) == top || n.nlen == 0 || n.link || !t.nodes[n.parent].dir {
			continue
		}
		p := &t.nodes[n.parent]
		n.next, p.first = p.first, int32(i)
	}
	order := make([]int32, 1, 1024)
	order[0] = top
	for k := 0; k < len(order); k++ {
		n := &t.nodes[order[k]]
		if n.dir {
			n.size, n.mtime = 0, 0
			for c := n.first; c != 0; c = t.nodes[c].next {
				order = append(order, c)
			}
		} else {
			t.files++
		}
	}
	for k := len(order) - 1; k > 0; k-- {
		n := &t.nodes[order[k]]
		p := &t.nodes[n.parent]
		p.size += n.size
		p.mtime = max(p.mtime, n.mtime)
	}
}

func (t *diskTree) find(path string) (int32, bool) {
	rest, ok := cutRoot(path, t.root)
	if !ok {
		return 0, false
	}
	at := t.top
	for _, part := range strings.FieldsFunc(rest, func(r rune) bool { return os.IsPathSeparator(uint8(r)) && r < 128 }) {
		found := int32(0)
		for c := t.nodes[at].first; c != 0; c = t.nodes[c].next {
			if name := t.nameOf(c); name == part || (runtime.GOOS == "windows" && strings.EqualFold(name, part)) {
				found = c
				break
			}
		}
		if found == 0 {
			return 0, false
		}
		at = found
	}
	return at, true
}

func cutRoot(path, root string) (string, bool) {
	if len(path) < len(root) {
		path += string(filepath.Separator)
	}
	if len(path) < len(root) || !strings.EqualFold(path[:len(root)], root) {
		return "", false
	}
	return path[len(root):], true
}

const maxDiskEntries = 200

// list is what's directly inside a folder, biggest first, and how many items there are in all.
func (t *diskTree) list(path string) ([]diskEntry, int, error) {
	at, ok := t.find(path)
	if !ok || !t.nodes[at].dir {
		return nil, 0, fmt.Errorf("%s isn't a folder on this drive", path)
	}
	ids := []int32{}
	for c := t.nodes[at].first; c != 0; c = t.nodes[c].next {
		ids = append(ids, c)
	}
	sort.Slice(ids, func(i, j int) bool { return t.nodes[ids[i]].size > t.nodes[ids[j]].size })
	total := len(ids)
	if total > maxDiskEntries {
		ids = ids[:maxDiskEntries]
	}
	out := make([]diskEntry, 0, len(ids))
	for _, c := range ids {
		n, name := &t.nodes[c], t.nameOf(c)
		out = append(out, diskEntry{Name: name, Path: filepath.Join(path, name), GB: diskGB(n.size), Bytes: n.size, Dir: n.dir, Changed: int64(n.mtime), Snapshots: int(n.snaps)})
	}
	return out, total, nil
}

// forget takes a deleted item out of the copy, so the list is right without measuring again.
func (t *diskTree) forget(path string) {
	at, ok := t.find(path)
	if !ok || at == t.top {
		return
	}
	p := t.nodes[at].parent
	for c := &t.nodes[p].first; *c != 0; c = &t.nodes[*c].next {
		if *c == at {
			*c = t.nodes[at].next
			break
		}
	}
	for size := t.nodes[at].size; ; p = t.nodes[p].parent {
		t.nodes[p].size -= size
		if p == t.top {
			return
		}
	}
}

// walkTree measures a drive by opening every folder, many at a time. Used where there's no MFT to
// read (Linux, exFAT/FAT/ReFS drives) or it can't be read. skip names folders to leave out.
func walkTree(ctx context.Context, root string, skip func(string) bool, progress func(int)) (*diskTree, error) {
	if _, err := os.ReadDir(root); err != nil {
		return nil, err
	}
	t := &diskTree{root: root, nodes: make([]treeNode, 2, 4096)}
	t.nodes[1].dir = true
	var mu sync.Mutex
	var wg sync.WaitGroup
	links := map[[2]uint64]bool{}
	slots := make(chan struct{}, max(8, 2*runtime.NumCPU()))
	var visit func(dir string, id int32)
	visit = func(dir string, id int32) {
		defer wg.Done()
		slots <- struct{}{}
		type item struct {
			name  string
			size  int64
			when  uint32
			dir   bool
			link  [2]uint64
			snaps int
		}
		var items []item
		if f, err := os.Open(dir); err == nil && ctx.Err() == nil {
			es, _ := f.ReadDir(-1)
			f.Close()
			items = make([]item, 0, len(es))
			for _, e := range es {
				if e.Type()&^(os.ModeDir|os.ModeIrregular) != 0 { // links, devices
					continue
				}
				it := item{name: e.Name(), dir: e.IsDir()}
				if it.dir {
					if skip != nil && skip(filepath.Join(dir, it.name)) {
						continue
					}
					it.snaps = snapshotsIn(filepath.Join(dir, it.name))
				} else if fi, err := e.Info(); err == nil {
					ok := false
					it.when = unixTime(fi.ModTime().Unix())
					if it.size, it.link, ok = fileUse(fi); !ok {
						continue
					}
				}
				items = append(items, it)
			}
		} else if err == nil {
			f.Close()
		}
		<-slots
		type sub struct {
			path string
			id   int32
		}
		var subs []sub
		mu.Lock()
		for _, it := range items {
			if len(t.nodes) >= 1<<31-2 {
				break
			}
			if it.link != ([2]uint64{}) { // a file with several names counts once
				if links[it.link] {
					it.size = 0
				}
				links[it.link] = true
			}
			n := treeNode{size: it.size, mtime: it.when, parent: id, dir: it.dir, snaps: uint16(min(it.snaps, 1<<16-1))}
			t.setName(&n, []byte(it.name))
			t.nodes = append(t.nodes, n)
			if it.dir && it.snaps == 0 {
				subs = append(subs, sub{filepath.Join(dir, it.name), int32(len(t.nodes) - 1)})
			}
		}
		n := len(t.nodes)
		mu.Unlock()
		progress(n)
		for _, s := range subs {
			wg.Add(1)
			go visit(s.path, s.id)
		}
	}
	wg.Add(1)
	go visit(root, 1)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	t.link(1)
	return t, nil
}

// diskCache holds the measured drives. They are dropped after a while so the agent doesn't keep
// the memory on the customer's PC.
type diskCache struct {
	mu    sync.Mutex
	scans map[string]*diskScan
}

type diskScan struct {
	done chan struct{}
	seen atomic.Int64
	from time.Time
	tree *diskTree
	err  error
	used time.Time
}

const diskKeep = 10 * time.Minute

var disks = &diskCache{scans: map[string]*diskScan{}}

// scan returns the drive's measurement, starting one if there's none (or fresh asks for a new one).
func (c *diskCache) scan(root string, fresh bool) *diskScan {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.scans[root]; s != nil {
		running := false
		select {
		case <-s.done:
		default:
			running = true
		}
		if running || (!fresh && s.err == nil) {
			s.used = time.Now()
			return s
		}
	}
	s := &diskScan{done: make(chan struct{}), from: time.Now(), used: time.Now()}
	c.scans[root] = s
	go func() {
		t, err := measureDrive(context.Background(), root, func(n int) { s.seen.Store(int64(n)) })
		if t != nil {
			t.scanned, t.took = time.Now(), time.Since(s.from)
		}
		s.tree, s.err = t, err
		close(s.done)
		for {
			time.Sleep(time.Minute)
			c.mu.Lock()
			if c.scans[root] != s {
				c.mu.Unlock()
				return
			}
			if time.Since(s.used) > diskKeep {
				delete(c.scans, root)
				c.mu.Unlock()
				return
			}
			c.mu.Unlock()
		}
	}()
	return s
}

func (c *diskCache) forget(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.scans {
		select {
		case <-s.done:
			if s.tree != nil {
				s.tree.forget(path)
			}
		default:
		}
	}
}

// listing answers one folder from a finished measurement.
func (c *diskCache) listing(s *diskScan, path string) (map[string]any, error) {
	if s.err != nil {
		return nil, s.err
	}
	c.mu.Lock() // a delete may be updating the copy
	defer c.mu.Unlock()
	es, total, err := s.tree.list(path)
	if err != nil {
		return nil, err
	}
	opened := accessTracked(path)
	for i := range es {
		if fi, err := os.Lstat(es[i].Path); err == nil {
			es[i].Created, es[i].Accessed = fileTimes(es[i].Path, fi)
			if es[i].Dir || !opened { // measuring opens folders, so theirs would only show that
				es[i].Accessed = 0
			}
		}
	}
	return map[string]any{"path": path, "entries": es, "accessTracked": opened, "total": total, "note": largest(es),
		"files": s.tree.files, "seconds": s.tree.took.Seconds(), "method": s.tree.how, "scannedAt": s.tree.scanned}, nil
}

// largest names the three biggest items, for the one-line result. es is sorted by size.
func largest(es []diskEntry) string {
	if len(es) == 0 {
		return "Nothing in this folder"
	}
	var top []string
	snaps := ""
	for _, e := range es {
		if e.Snapshots > 0 {
			snaps = ". Snapshots aren't counted"
		}
	}
	for _, e := range es[:min(3, len(es))] {
		top = append(top, fmt.Sprintf("%s %.1f GB", e.Name, e.GB))
	}
	return "Largest: " + strings.Join(top, "; ") + snaps
}

func unixTime(s int64) uint32 { return uint32(min(max(s, 0), 1<<32-1)) }

func driveOf(path string) (string, string, error) {
	path = filepath.Clean(path)
	for _, d := range listDrives() {
		if _, ok := cutRoot(path, d.Path); ok {
			return d.Path, path, nil
		}
	}
	return "", "", errors.New("that isn't on a drive in this PC")
}

// diskView is GET /api/disk: never waits, so it also works through the relay.
func diskView(path string, fresh bool) (map[string]any, error) {
	if path == "" {
		return map[string]any{"entries": listDrives(), "drives": true}, nil
	}
	root, path, err := driveOf(path)
	if err != nil {
		return nil, err
	}
	s := disks.scan(root, fresh)
	select {
	case <-s.done:
		return disks.listing(s, path)
	case <-time.After(400 * time.Millisecond):
		return map[string]any{"scanning": true, "seen": s.seen.Load(), "seconds": time.Since(s.from).Seconds()}, nil
	}
}

// diskUsage is the disk_usage action: one folder, or the usual big folders on the PC.
func diskUsage(ctx context.Context, path string, onLine func(string)) (map[string]any, error) {
	wait := func(root string) (*diskScan, error) {
		s := disks.scan(root, false)
		select {
		case <-s.done:
			return s, s.err
		default:
		}
		onLine("Measuring " + root)
		select {
		case <-s.done:
			return s, s.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if path != "" {
		root, path, err := driveOf(path)
		if err != nil {
			return nil, err
		}
		s, err := wait(root)
		if err != nil {
			return nil, err
		}
		return disks.listing(s, path)
	}
	root := systemDrive()
	s, err := wait(root)
	if err != nil {
		return nil, err
	}
	disks.mu.Lock()
	defer disks.mu.Unlock()
	res, seen := []diskEntry{}, map[string]bool{}
	for _, p := range usualFolders(s.tree) {
		if at, ok := s.tree.find(p); ok && s.tree.nodes[at].dir && !seen[p] {
			seen[p] = true
			n := s.tree.nodes[at].size
			res = append(res, diskEntry{Name: p, Path: p, GB: diskGB(n), Bytes: n, Dir: true})
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].Bytes > res[j].Bytes })
	if len(res) > 25 {
		res = res[:25]
	}
	for i, r := range res {
		if i < 8 {
			onLine(fmt.Sprintf("%8.2f GB  %s", r.GB, r.Path))
		}
	}
	return map[string]any{"folders": res, "entries": res, "note": largest(res)}, nil
}

// children are the names of the folders directly inside path.
func (t *diskTree) children(path string) []string {
	var out []string
	if at, ok := t.find(path); ok {
		for c := t.nodes[at].first; c != 0; c = t.nodes[c].next {
			if t.nodes[c].dir {
				out = append(out, t.nameOf(c))
			}
		}
	}
	return out
}
