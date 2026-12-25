package main

import (
	"fmt"

	rw "github.com/mattn/go-runewidth"
)

func (a *app) drawOpen(w, h int) {
	x := max(2, (w-68)/2)
	y := max(3, h/2-2)
	n := min(w-4, 68)
	a.text(x, y-2, n, "打开论文 PDF", accent)
	a.text(x, y-1, n, "浏览文件，或拖入 PDF、粘贴路径", paper)
	if a.typing == "open" {
		a.inputBox(x, y+1, n)
	} else {
		a.fill(x, y+1, n, stripe)
		a.text(x+2, y+1, n-3, "点击输入文件路径", muted.Background(color(0x203449)))
		a.hit(x, y+1, n, "o", 0)
	}
	end := a.button(x, y+2, "浏览", "browse", active)
	if a.typing == "open" {
		end = a.button(end, y+2, "开始检查", "enter", accent.Background(color(0x20463f)))
		a.button(end, y+2, "清空", "clear", stripe)
	}
	if a.notice != "" {
		a.wrap(x, y+4, n, h-1, a.notice, paper.Foreground(mark["review"]))
	} else if y+4 < h-1 {
		a.text(x, y+4, n, "本机读取   ·   不改原文件   ·   无需联网", muted)
	}
	end = 1
	if a.r != nil {
		end = a.button(end, h-1, "返回结果", "escape", stripe)
	}
	end = a.button(end, h-1, "退出", "quit", stripe)
	a.text(end+1, h-1, w-end-2, "Tab 浏览   Enter 确认", muted)
}

func (a *app) drawCounts(x, y, width int) {
	for i, status := range states {
		text := fmt.Sprintf("%s %d", statusName[status], a.r.Counts[status])
		if width < 40 {
			text = fmt.Sprintf("%s%d", statusName[status], a.r.Counts[status])
		}
		st := paper.Foreground(mark[status])
		if a.filter == i+2 {
			st = active.Foreground(mark[status])
		}
		n := rw.StringWidth(text)
		a.text(x, y, n, text, st.Bold(true))
		a.hit(x, y, n, "status", i+2)
		x += n + 1
		if width >= 40 {
			x += 2
		}
	}
}
func (a *app) drawTools(w, h int) {
	if a.typing == "find" {
		// All other targets are behind the search field.
		a.pointer.targets = nil
		a.text(1, h-2, 5, "搜索", accent)
		a.inputBox(6, h-2, w-7)
		end := a.button(1, h-1, "确定", "enter", active)
		end = a.button(end, h-1, "清空", "clear", stripe)
		a.button(end, h-1, "返回", "escape", stripe)
		return
	}
	y := h - 1
	if w < 57 {
		y--
	}
	if a.notice != "" {
		a.text(2, y-1, w-3, a.notice, accent)
	} else if c, _ := a.selected(); c != nil && len(c.Observations) > 1 {
		x := 1
		if w >= 84 {
			x = a.pointer.detailX
		}
		end := a.button(x, y-1, "上一处", "prev", stripe)
		end = a.button(end, y-1, "下一处", "next", stripe)
		a.text(end, y-1, w-end, fmt.Sprintf("%d/%d", a.obs+1, len(c.Observations)), muted)
	}
	x := 1
	for i, cmd := range []struct{ key, title string }{
		{"p", "预览"}, {"f", "筛选"}, {"/", "搜索"}, {"o", "打开"}, {"r", "重查"}, {"e", "导出"}, {"?", "帮助"}, {"q", "退出"},
	} {
		if i == 4 && w < 57 {
			y++
			x = 1
		}
		name := cmd.title
		if w >= 73 {
			name = cmd.key + " " + name
		}
		st := stripe
		if cmd.key == "p" && len(a.list) == 0 {
			st = muted
		}
		x = a.button(x, y, name, cmd.key, st)
	}
}
func (a *app) drawPreviewTools(w, h int) {
	x := a.button(1, h-1, "上一页", "prev", stripe)
	x = a.button(x, h-1, "下一页", "next", stripe)
	x = a.button(x, h-1, "返回", "escape", active)
	a.text(x+1, h-1, w-x-2, "滚轮翻页   黄色标记测量行", muted)
}
func (a *app) inputBox(x, y, w int) {
	a.fill(x, y, w, stripe)
	a.text(x+1, y, 2, "›", accent.Background(color(0x203449)))
	chars := []rune(a.input)
	cursor := min(len(chars), max(0, a.cursor))
	start, width := cursor, 0
	for start > 0 && width+rw.RuneWidth(chars[start-1]) <= w-5 {
		start--
		width += rw.RuneWidth(chars[start])
	}
	a.pointer.fieldStart = start
	a.pointer.fieldX = x + 3
	a.text(x+3, y, w-4, string(chars[start:]), stripe)
	a.hit(x, y, w, "input", 0)
	a.s.ShowCursor(x+3+width, y)
}
