package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	rw "github.com/mattn/go-runewidth"
)

func color(hex int32) tcell.Color { return tcell.NewHexColor(hex) }

var (
	paper  = tcell.StyleDefault.Background(color(0x101925)).Foreground(color(0xdfe9f4))
	muted  = paper.Foreground(color(0x98aec4))
	accent = paper.Foreground(color(0x68dfce)).Bold(true)
	strong = paper.Bold(true)
	stripe = paper.Background(color(0x203449))
	active = paper.Background(color(0x21445c)).Foreground(color(0xffffff)).Bold(true)
	mark   = map[string]tcell.Color{"pass": color(0x7cdbbb), "fail": color(0xff9e8c), "review": color(0xf0c472), "skip": color(0x9bafc6)}
)

func (a *app) text(x, y, width int, s string, st tcell.Style) int {
	start := x
	if width <= 0 {
		return 0
	}
	for _, r := range clean(s) {
		n := rw.RuneWidth(r)
		if n <= 0 {
			continue
		}
		if x+n > start+width {
			break
		}
		a.s.SetContent(x, y, r, nil, st)
		x += n
	}
	return x - start
}
func (a *app) fill(x, y, n int, st tcell.Style) {
	for j := 0; j < n; j++ {
		a.s.SetContent(x+j, y, ' ', nil, st)
	}
}
func (a *app) wrap(x, y, w, limit int, s string, st tcell.Style) int {
	col := 0
	for _, r := range clean(s) {
		n := rw.RuneWidth(r)
		if n == 0 {
			continue
		}
		if col+n > w {
			col = 0
			y++
		}
		if y >= limit {
			return limit
		}
		a.s.SetContent(x+col, y, r, nil, st)
		col += n
	}
	return y + 1
}
func (a *app) draw() {
	s := a.s
	w, h := s.Size()
	a.pointer.targets = a.pointer.targets[:0]
	s.HideCursor()
	s.Fill(' ', paper)
	defer s.Show()
	if w < 30 || h < 8 {
		a.text(0, 0, w, "请放大终端窗口", accent)
		return
	}
	a.fill(0, 0, w, stripe)
	a.text(2, 0, w-3, "BNU CHECK", stripe.Foreground(color(0x80e5d1)).Bold(true))
	badge := "模板 v" + version
	badgeAt := w - rw.StringWidth(badge) - 2
	if w > 42 {
		a.text(14, 0, badgeAt-15, "研究生学位论文格式检查   2026", stripe)
	}
	a.text(badgeAt, 0, w-badgeAt, badge, stripe)
	if a.browser != nil {
		a.drawBrowser(w, h)
		return
	}
	if a.help {
		y := 2
		for _, v := range []string{"鼠标与键盘", "单击检查项查看详情，双击预览。滚轮上下选择或翻页。", "点击状态数字可筛选，再点一次恢复全部。", "↑ ↓ 选择    [ ] 切换位置    p 预览", "f 筛选    / 搜索    Esc 返回或清除", "o 打开    r 重查    e 导出 JSON    q 退出", "PDF 页序从文件第一页开始，页码取自页脚。"} {
			y = a.wrap(2, y, w-4, h-1, v, paper)
			if h >= 20 {
				y++
			}
		}
		a.button(1, h-1, "返回", "escape", active)
		return
	}
	if a.busy {
		y := h/2 - 2
		x := max(2, (w-60)/2)
		n := min(60, w-4)
		a.text(x, y-2, n, filepath.Base(a.path), strong)
		msg := "正在加载 PDF 引擎"
		progress := 0
		if a.total > 0 {
			msg = fmt.Sprintf("正在检查第 %d / %d 页", a.processed, a.total)
			progress = n * a.processed / a.total
		}
		a.text(x, y, n, fmt.Sprintf("%s   %.1f 秒", msg, time.Since(a.since).Seconds()), accent)
		a.fill(x, y+2, n, stripe)
		a.fill(x, y+2, progress, active.Background(color(0x52d6c2)))
		a.button(1, h-1, "Esc  取消并退出", "escape", stripe)
		return
	}
	if a.typing == "open" || a.r == nil {
		a.drawOpen(w, h)
		return
	}
	if a.previewPage > 0 {
		a.drawPreview(w, h)
		return
	}
	room := w - 4
	if w >= 74 {
		room = w - 50
	}
	pages := fmt.Sprintf("    %d 页", a.r.PageCount)
	a.text(2, 2, room, rw.Truncate(clean(a.r.File), room-rw.StringWidth(pages), "…")+pages, strong)
	if w >= 74 {
		a.drawCounts(w-46, 2, 44)
	} else {
		a.drawCounts(2, 3, w-3)
	}
	title := fmt.Sprintf("%s   %d 项", filters[a.filter], len(a.list))
	if a.query != "" {
		title += "  / " + a.query
	}
	left := min(44, w*4/10)
	detailX, detailY := left+3, 4
	listBottom := h - 3
	if w < 84 {
		left = w - 2
		listBottom = min(h-4, 5+max(1, (h-5)/3))
		detailX = 2
		detailY = listBottom + 1
	}
	a.pointer.detailX = detailX
	a.pointer.detailY = detailY
	textWidth := left - 2
	if a.query != "" || a.filter != 0 {
		textWidth -= 7
		a.button(left-6, 4, "清除", "escape", stripe)
	}
	rows := max(1, listBottom-5)
	a.first = min(max(0, len(a.list)-rows), a.index, max(a.first, a.index-rows+1))
	if len(a.list) > rows && a.query == "" {
		title = fmt.Sprintf("%s   %d–%d / %d 项", filters[a.filter], a.first+1, a.first+rows, len(a.list))
	}
	a.text(2, 4, textWidth, rw.Truncate(title, textWidth, "…"), muted)
	a.hit(1, 4, textWidth+1, "f", 0)
	for i := a.first; i < min(len(a.list), a.first+rows); i++ {
		y := 5 + i - a.first
		c := a.list[i]
		a.hit(1, y, left, "row", i)
		st := paper
		if i == a.index {
			st = active
			a.fill(1, y, left, active)
		}
		a.text(2, y, 5, statusName[c.Status], st.Foreground(mark[c.Status]))
		a.text(8, y, left-8, rw.Truncate(c.Title, max(1, left-8), "…"), st)
	}
	limit := h - 3
	dw := w - detailX - 2
	if c, o := a.selected(); c != nil {
		y := detailY
		y = a.wrap(detailX, y, dw, limit, c.Title, strong)
		y = a.wrap(detailX, y, dw, limit, "校规第 "+c.Rule+" 页", muted)
		if h > 20 {
			y++
		}
		y = a.wrap(detailX, y, dw, limit, c.Expected, paper)
		if h > 18 {
			y++
		}
		locY := y
		y = a.wrap(detailX, y, dw, limit, fmt.Sprintf("%s    %s    %d/%d", statusName[o.Status], a.r.location(o.Page), a.obs+1, len(c.Observations)), paper.Foreground(mark[o.Status]).Bold(true))
		for yy := locY; yy < y; yy++ {
			a.hit(detailX, yy, dw, "p", 0)
		}
		y = a.wrap(detailX, y, dw, limit, o.Detail, paper)
		if c.Samples > 1 && c.Status == "pass" && y+1 < limit {
			a.text(detailX, y+1, dw, fmt.Sprintf("测得 %d 处符合，展示一处样本", c.Samples), muted)
		}
	} else {
		a.text(detailX, detailY, dw, "没有匹配项，按 Esc 清除筛选", muted)
	}
	a.drawTools(w, h)
}
func (a *app) drawPreview(w, h int) {
	n := a.previewPage
	img := a.thumb
	bounds := img.Bounds()
	_, o := a.selected()
	p := a.r.D.Page(n)
	a.text(2, 1, w-4, "页面预览    "+a.r.location(n), accent)
	cols := min(w-6, int(float64(h-5)*2*p.W/p.H))
	rows := max(1, min(h-5, int(float64(cols)*p.H/(2*p.W))))
	cols = max(1, cols)
	x0 := (w - cols) / 2
	target := -1
	if n == o.Page && o.Y != nil {
		target = int(*o.Y / p.H * float64(rows))
		if excerpt := previewLine(p, *o.Y); excerpt != "" {
			a.text(2, 2, w-4, rw.Truncate("原文  "+excerpt, w-4, "…"), paper)
		}
	}
	for y := 0; y < rows; y++ {
		if y == target {
			a.text(x0-2, y+3, 2, "›", paper.Foreground(mark["review"]).Bold(true))
		}
		for x := 0; x < cols; x++ {
			lum := [2]tcell.Color{}
			for half := 0; half < 2; half++ {
				row := y*2 + half
				sum, cnt := 0, 0
				for iy := row * bounds.Dy() / (2 * rows); iy < (row+1)*bounds.Dy()/(2*rows); iy++ {
					for ix := x * bounds.Dx() / cols; ix < (x+1)*bounds.Dx()/cols; ix++ {
						v, _, _, _ := img.At(ix+bounds.Min.X, iy+bounds.Min.Y).RGBA()
						sum += int(v >> 8)
						cnt++
					}
				}
				grey := int32(max(25, 255-(255-sum/max(1, cnt))*3))
				lum[half] = tcell.NewRGBColor(grey, grey, grey)
				if y == target {
					lum[half] = tcell.NewRGBColor(grey, grey*85/100, grey*43/100)
				}
			}
			a.s.SetContent(x0+x, y+3, '▀', nil, paper.Foreground(lum[0]).Background(lum[1]))
		}
	}
	a.drawPreviewTools(w, h)
}

// The report stores a baseline rounded to a tenth of a point. Do not
// guess a nearby line when a measurement refers to a graphic or a page.
func previewLine(p *Page, baseline float64) string {
	for _, lines := range [][]*Line{p.Lines, p.Head, p.Foot} {
		for _, l := range lines {
			if math.Abs(l.Y-baseline) <= .051 {
				return strings.Join(strings.Fields(l.Text), " ")
			}
		}
	}
	return ""
}
