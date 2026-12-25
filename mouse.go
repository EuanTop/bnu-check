package main

import (
	"time"

	"github.com/gdamore/tcell/v2"
	rw "github.com/mattn/go-runewidth"
)

// Register targets in terminal cells as each frame is drawn. A resize, a
// modal window or a scrolled list can change every coordinate.
type target struct {
	x, y, width int
	action      string
	arg         int
}

type pointer struct {
	targets            []target
	down               bool
	lastRow            *Check
	lastAt             time.Time
	detailX, detailY   int
	fieldStart, fieldX int
}

func (a *app) hit(x, y, width int, action string, arg int) {
	if width > 0 && action != "" {
		a.pointer.targets = append(a.pointer.targets, target{x, y, width, action, arg})
	}
}
func (a *app) button(x, y int, label, action string, st tcell.Style) int {
	w, _ := a.s.Size()
	width := rw.StringWidth(label) + 2
	if x+width > w {
		return x
	}
	a.fill(x, y, width, st)
	a.text(x+1, y, width-2, label, st)
	a.hit(x, y, width, action, 0)
	return x + width + 1
}
func (a *app) shortcut(key tcell.Key, r rune) bool {
	return a.key(tcell.NewEventKey(key, r, tcell.ModNone))
}
func (a *app) wheel(x, y, delta int) {
	if a.busy || a.help {
		return
	}
	if a.browser != nil {
		a.browser.move(delta)
		return
	}
	if a.typing != "" || a.r == nil {
		return
	}
	if a.previewPage != 0 {
		if next := a.previewPage + delta; next >= 1 && next <= a.r.PageCount {
			a.show(next)
		}
		return
	}
	c, _ := a.selected()
	if c == nil {
		return
	}
	if x >= a.pointer.detailX && y >= a.pointer.detailY && len(c.Observations) > 1 {
		a.obs = max(0, min(len(c.Observations)-1, a.obs+delta))
	} else if delta < 0 {
		a.shortcut(tcell.KeyUp, 0)
	} else {
		a.shortcut(tcell.KeyDown, 0)
	}
}
func (a *app) mouse(ev *tcell.EventMouse) bool {
	b := ev.Buttons()
	x, y := ev.Position()
	p := &a.pointer
	if b == tcell.ButtonNone {
		p.down = false
		return false
	}
	if a.paste {
		return false
	}
	if b&(tcell.WheelUp|tcell.WheelDown) != 0 {
		p.lastRow = nil
		delta := 1
		if b&tcell.WheelUp != 0 {
			delta = -1
		}
		a.wheel(x, y, delta)
		return false
	}
	if b&tcell.Button1 == 0 || p.down {
		return false
	}
	p.down = true
	last := p.lastRow
	p.lastRow = nil
	for i := len(p.targets) - 1; i >= 0; i-- {
		t := p.targets[i]
		if y != t.y || x < t.x || x >= t.x+t.width {
			continue
		}
		switch t.action {
		case "row":
			if t.arg >= len(a.list) {
				return false
			}
			c := a.list[t.arg]
			a.notice = ""
			if a.index != t.arg {
				a.index = t.arg
				a.obs = 0
			}
			if dt := ev.When().Sub(p.lastAt); c == last && dt >= 0 && dt <= 400*time.Millisecond {
				return a.shortcut(tcell.KeyEnter, 0)
			}
			p.lastRow = c
			p.lastAt = ev.When()
		case "status":
			a.notice = ""
			if a.filter == t.arg {
				a.filter = 0
			} else {
				a.filter = t.arg
			}
			a.refresh()
		case "input":
			col := p.fieldX
			a.cursor = p.fieldStart
			for _, r := range []rune(a.input)[p.fieldStart:] {
				next := col + rw.RuneWidth(r)
				if x < (col+next+1)/2 {
					break
				}
				a.cursor++
				col = next
			}
		case "browse":
			a.browse()
		case "entry":
			a.choose(t.arg)
		case "parent":
			a.goParent()
		case "home":
			a.goHome()
		case "enter":
			return a.shortcut(tcell.KeyEnter, 0)
		case "clear":
			return a.shortcut(tcell.KeyCtrlU, 0)
		case "escape":
			return a.shortcut(tcell.KeyEscape, 0)
		case "prev":
			return a.shortcut(tcell.KeyLeft, 0)
		case "next":
			return a.shortcut(tcell.KeyRight, 0)
		case "quit":
			return true
		default:
			return a.shortcut(tcell.KeyRune, []rune(t.action)[0])
		}
		return false
	}
	return false
}
