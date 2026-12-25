package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
)

type loadResult struct {
	r   *Report
	doc *document
	err error
}
type app struct {
	pointer pointer
	browser *fileBrowser
	cursor  int
	s       tcell.Screen
	options
	ctx                       context.Context
	result                    chan loadResult
	progress                  chan [2]int
	busy                      bool
	processed, total          int
	since                     time.Time
	r                         *Report
	doc                       *document
	list                      []*Check
	index, first, obs, filter int
	input, query, notice      string
	typing                    string
	paste, help               bool
	previewPage               int
	thumb                     image.Image
}

var filters = []string{"全部", "需处理", "异常", "复核", "符合", "未测"}

func runUI(o options) error {
	s, e := tcell.NewScreen()
	if e != nil {
		return e
	}
	if e = s.Init(); e != nil {
		return e
	}
	defer s.Fini()
	s.EnablePaste()
	s.EnableMouse(tcell.MouseButtonEvents)
	defer s.DisableMouse()
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{s: s, options: o, ctx: ctx, result: make(chan loadResult), progress: make(chan [2]int, 1)}
	defer func() { cancel(); a.doc.close() }()
	events := make(chan tcell.Event, 48)
	quit := make(chan struct{})
	defer close(quit)
	go s.ChannelEvents(events, quit)
	if o.path != "" {
		a.start(o.path)
	} else {
		a.typing = "open"
	}
	ticker := time.NewTicker(110 * time.Millisecond)
	defer ticker.Stop()
	a.draw()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			switch v := ev.(type) {
			case *tcell.EventResize:
				a.pointer = pointer{}
				s.Sync()
			case *tcell.EventMouse:
				if a.mouse(v) {
					return nil
				}
				if v.Buttons() == tcell.ButtonNone {
					continue
				}
			case *tcell.EventPaste:
				a.paste = v.Start()
			case *tcell.EventKey:
				a.pointer.lastRow = nil
				if a.key(v) {
					return nil
				}
			}
			if a.paste {
				continue
			}
		case p := <-a.progress:
			a.processed = p[0]
			a.total = p[1]
			continue
		case data := <-a.result:
			a.busy = false
			if data.err != nil {
				a.notice = clean(data.err.Error())
				a.typing = "open"
				a.setInput(a.path)
			} else {
				a.r = data.r
				a.doc = data.doc
				a.refresh()
				a.notice = ""
			}
		case <-ticker.C:
			if !a.busy {
				continue
			}
		}
		a.draw()
	}
}

func (a *app) start(path string) {
	a.path = path
	a.busy = true
	a.since = time.Now()
	a.processed = 0
	a.total = 0
	a.typing = ""
	a.setInput("")
	a.notice = ""
	a.previewPage = 0
	a.thumb = nil
	a.doc.close()
	a.doc = nil
	a.r = nil
	a.list = nil
	go func() {
		r, d, e := inspect(a.ctx, path, a.body, a.cover, func(n, total int) {
			select {
			case a.progress <- [2]int{n, total}:
			default:
			}
		})
		select {
		case a.result <- loadResult{r, d, e}:
		case <-a.ctx.Done():
			d.close()
		}
	}()
}
func (a *app) refresh() {
	a.index = 0
	a.obs = 0
	a.first = 0
	a.list = nil
	if a.r == nil {
		return
	}
	for _, c := range a.r.ordered() {
		if a.filter == 1 && priority(c.Status) > 1 {
			continue
		}
		if a.filter >= 2 && c.Status != states[a.filter-2] {
			continue
		}
		if !strings.Contains(strings.ToLower(c.Code+c.Title+c.Expected), strings.ToLower(a.query)) {
			continue
		}
		a.list = append(a.list, c)
	}
}
func (a *app) selected() (*Check, Observation) {
	if a.index >= len(a.list) {
		return nil, Observation{}
	}
	c := a.list[a.index]
	return c, c.Observations[a.obs]
}
func (a *app) show(n int) {
	if !a.unchanged() {
		return
	}
	n = max(1, min(n, a.r.PageCount))
	im, e := a.doc.preview(n)
	if e != nil {
		a.previewPage = 0
		a.notice = "无法生成预览　" + clean(e.Error())
		return
	}
	a.thumb = im
	a.previewPage = n
}
func (a *app) unchanged() bool {
	info, e := os.Stat(a.path)
	if e == nil && a.doc != nil && os.SameFile(info, a.doc.info) && info.Size() == a.doc.info.Size() && info.ModTime().Equal(a.doc.info.ModTime()) {
		return true
	}
	a.notice = "文件已变化，请按 r 重查。"
	a.previewPage = 0
	a.thumb = nil
	return false
}
func (a *app) export() {
	if !a.unchanged() {
		return
	}
	base := strings.TrimSuffix(a.path, filepath.Ext(a.path))
	for i := 0; i < 10000; i++ {
		out := base + ".bnu.json"
		if i > 0 {
			out = fmt.Sprintf("%s.bnu-%d.json", base, i+1)
		}
		e := saveReport(a.r, out)
		if errors.Is(e, os.ErrExist) {
			continue
		}
		if e != nil {
			a.notice = "保存失败　" + clean(e.Error())
		} else {
			a.notice = "已保存　" + clean(out)
		}
		return
	}
	a.notice = "同名报告过多，请整理后重新导出。"
}
func (a *app) setInput(s string) { a.input = s; a.cursor = len([]rune(s)) }
func (a *app) insert(r rune) {
	if len(a.input) >= 8192 {
		return
	}
	if a.cursor == len([]rune(a.input)) {
		a.input += string(r)
	} else {
		text := []rune(a.input)
		a.input = string(text[:a.cursor]) + string(r) + string(text[a.cursor:])
	}
	a.cursor++
	a.notice = ""
}
func (a *app) key(v *tcell.EventKey) bool {
	k := v.Key()
	r := v.Rune()
	if k == tcell.KeyCtrlC {
		return true
	}
	if a.paste {
		if a.browser == nil && a.typing != "" && k == tcell.KeyRune {
			a.insert(r)
		}
		return false
	}
	if a.browser != nil {
		return a.browserKey(k, r)
	}
	if a.typing != "" {
		switch k {
		case tcell.KeyEscape:
			a.typing = ""
			a.setInput("")
			a.notice = ""
		case tcell.KeyCtrlU:
			a.setInput("")
			a.notice = ""
		case tcell.KeyTab:
			if a.typing == "open" {
				a.browse()
			}
		case tcell.KeyHome:
			a.cursor = 0
		case tcell.KeyEnd:
			a.cursor = len([]rune(a.input))
		case tcell.KeyLeft:
			a.cursor = max(0, a.cursor-1)
		case tcell.KeyRight:
			a.cursor = min(len([]rune(a.input)), a.cursor+1)
		case tcell.KeyDelete, tcell.KeyBackspace, tcell.KeyBackspace2:
			t := []rune(a.input)
			pos := a.cursor
			if k != tcell.KeyDelete {
				pos--
			}
			if pos >= 0 && pos < len(t) {
				a.input = string(append(t[:pos], t[pos+1:]...))
				a.cursor = min(a.cursor, pos)
				a.notice = ""
			}
		case tcell.KeyRune:
			a.insert(r)
		case tcell.KeyEnter:
			if a.typing == "find" {
				a.query = strings.TrimSpace(a.input)
				a.refresh()
				a.typing = ""
				a.setInput("")
			} else if path := userPath(a.input); path != "" {
				if fi, err := os.Stat(path); err == nil && fi.IsDir() {
					a.readDir(path)
					return false
				}
				a.filter = 0
				a.query = ""
				a.start(path)
			} else {
				a.browse()
			}
		}
		return false
	}
	if r == 'q' {
		return true
	}
	if a.busy {
		return k == tcell.KeyEscape
	}
	a.notice = ""
	if a.help {
		a.help = false
		return false
	}
	if a.previewPage != 0 {
		switch {
		case k == tcell.KeyEscape || r == 'p' || k == tcell.KeyEnter:
			a.previewPage = 0
			a.thumb = nil
		case k == tcell.KeyLeft || k == tcell.KeyUp || r == 'h':
			a.show(a.previewPage - 1)
		case k == tcell.KeyRight || k == tcell.KeyDown || r == 'l':
			a.show(a.previewPage + 1)
		}
		return false
	}
	if r == 'o' || (a.r == nil && k == tcell.KeyEnter) {
		a.typing = "open"
		a.setInput("")
		return false
	}
	if r == '?' {
		a.help = true
		return false
	}
	if a.r == nil {
		return false
	}
	_, height := a.s.Size()
	old := a.index
	switch {
	case r == '/':
		a.typing = "find"
		a.setInput(a.query)
	case r == 'f':
		a.filter = (a.filter + 1) % len(filters)
		a.refresh()
	case k == tcell.KeyEscape:
		a.query = ""
		a.filter = 0
		a.refresh()
	case r == 'e':
		a.export()
	case r == 'r':
		a.start(a.path)
	case k == tcell.KeyUp || r == 'k':
		a.index--
	case k == tcell.KeyDown || r == 'j':
		a.index++
	case k == tcell.KeyHome || r == 'g':
		a.index = 0
	case k == tcell.KeyEnd || r == 'G':
		a.index = len(a.list) - 1
	case k == tcell.KeyPgUp:
		a.index -= max(1, height-10)
	case k == tcell.KeyPgDn:
		a.index += max(1, height-10)
	case len(a.list) > 0:
		c, o := a.selected()
		switch {
		case r == '[' || k == tcell.KeyLeft:
			a.obs = (a.obs + len(c.Observations) - 1) % len(c.Observations)
		case r == ']' || k == tcell.KeyRight:
			a.obs = (a.obs + 1) % len(c.Observations)
		case k == tcell.KeyEnter || r == 'p':
			a.show(o.Page)
		}
	}
	a.index = max(0, min(a.index, len(a.list)-1))
	if a.index != old {
		a.obs = 0
	}
	return false
}
