package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	rw "github.com/mattn/go-runewidth"
)

type fileEntry struct {
	name string
	dir  bool
}
type fileBrowser struct {
	path         string
	entries      []fileEntry
	index, first int
}

func (b *fileBrowser) move(delta int) { b.index = max(0, min(len(b.entries)-1, b.index+delta)) }
func (a *app) browse() {
	path := userPath(a.input)
	if path == "" {
		path = a.path
	}
	if path == "" {
		path = "."
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		path = filepath.Dir(path)
	}
	if _, e := os.Stat(path); e != nil {
		path = "."
	}
	a.readDir(path)
}
func (a *app) readDir(path string) {
	dir, err := filepath.Abs(path)
	if err != nil {
		a.notice = clean(err.Error())
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		a.notice = "无法打开目录　" + clean(err.Error())
		return
	}
	b := &fileBrowser{path: dir}
	var files []fileEntry
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			isDir = info.IsDir()
		}
		if isDir {
			b.entries = append(b.entries, fileEntry{name, true})
		} else if strings.EqualFold(filepath.Ext(name), ".pdf") {
			files = append(files, fileEntry{name, false})
		}
	}
	b.entries = append(b.entries, files...)
	a.notice = ""
	a.browser = b
}
func (a *app) goHome() {
	if dir, e := os.UserHomeDir(); e == nil {
		a.readDir(dir)
	} else {
		a.notice = clean(e.Error())
	}
}
func (a *app) goParent() {
	old := a.browser
	a.readDir(filepath.Dir(old.path))
	if old == a.browser {
		return
	}
	for i, item := range a.browser.entries {
		if item.name == filepath.Base(old.path) {
			a.browser.index = i
			break
		}
	}
}
func (a *app) choose(i int) {
	b := a.browser
	if b == nil || i < 0 || i >= len(b.entries) {
		return
	}
	entry := b.entries[i]
	path := filepath.Join(b.path, entry.name)
	if entry.dir {
		a.readDir(path)
		return
	}
	a.browser = nil
	a.filter = 0
	a.query = ""
	a.start(path)
}
func (a *app) browserKey(k tcell.Key, r rune) bool {
	b := a.browser
	_, h := a.s.Size()
	switch {
	case k == tcell.KeyEscape:
		a.browser = nil
		a.notice = ""
	case k == tcell.KeyLeft || k == tcell.KeyBackspace || k == tcell.KeyBackspace2:
		a.goParent()
	case k == tcell.KeyUp || r == 'k':
		b.move(-1)
	case k == tcell.KeyDown || r == 'j':
		b.move(1)
	case k == tcell.KeyHome:
		b.move(-len(b.entries))
	case k == tcell.KeyEnd:
		b.move(len(b.entries))
	case k == tcell.KeyPgUp:
		b.move(-max(1, h-7))
	case k == tcell.KeyPgDn:
		b.move(max(1, h-7))
	case k == tcell.KeyEnter || k == tcell.KeyRight:
		a.choose(b.index)
	case r == '~':
		a.goHome()
	case r == 'q':
		return true
	}
	return false
}
func (a *app) drawBrowser(w, h int) {
	b := a.browser
	n := min(w-4, 92)
	x := (w - n) / 2
	a.text(x, 1, n, rw.TruncateLeft(clean(b.path), n, "…"), strong)
	end := a.button(x, 3, "上一级", "parent", active)
	end = a.button(end, 3, "主目录", "home", stripe)
	a.button(end, 3, "返回", "escape", stripe)
	rows := h - 7
	b.first = max(0, min(b.index, max(b.index-rows+1, min(b.first, len(b.entries)-rows))))
	if len(b.entries) == 0 {
		a.text(x, 5, n, "这里没有可选的 PDF 或目录", muted)
	}
	for i := b.first; i < min(len(b.entries), b.first+rows); i++ {
		item := b.entries[i]
		y := 5 + i - b.first
		st, label := paper, "PDF"
		if item.dir {
			st = muted
			label = "目录"
		}
		if i == b.index {
			a.fill(x, y, n, active)
			st = active
		}
		a.text(x+1, y, 5, label, st.Foreground(color(0x73dac7)))
		a.text(x+7, y, n-7, rw.Truncate(clean(item.name), n-7, "…"), st)
		a.hit(x, y, n, "entry", i)
	}
	if a.notice != "" {
		a.text(x, h-2, n, a.notice, paper.Foreground(mark["review"]))
	}
	a.text(x, h-1, n, "单击打开   滚轮浏览   ↑↓ 选择   Enter 打开   Esc 返回", muted)
}
