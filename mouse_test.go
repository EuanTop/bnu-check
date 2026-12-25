package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	rw "github.com/mattn/go-runewidth"
)

// These tests find click coordinates in the rendered screen. They therefore
// exercise the user-visible hit targets rather than hard-coding an internal map.
func mouseFind(t *testing.T, s tcell.SimulationScreen, label string) (int, int) {
	return mouseFindFrom(t, s, label, 0)
}

func mouseFindFrom(t *testing.T, s tcell.SimulationScreen, label string, minY int) (int, int) {
	t.Helper()
	cells, w, h := s.GetContents()
	for y := minY; y < h; y++ {
		var row strings.Builder
		positions := make(map[int]int)
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) == 0 {
				continue
			}
			positions[row.Len()] = x
			row.WriteString(string(cell.Runes))
			if width := rw.RuneWidth(cell.Runes[0]); width > 1 {
				x += width - 1
			}
		}
		if at := strings.Index(row.String(), label); at >= 0 {
			return positions[at], y
		}
	}
	var dump strings.Builder
	for y := 0; y < h; y++ {
		fmt.Fprintf(&dump, "%02d ", y)
		for x := 0; x < w; x++ {
			if len(cells[y*w+x].Runes) > 0 {
				dump.WriteString(string(cells[y*w+x].Runes))
			}
		}
		dump.WriteByte('\n')
	}
	t.Fatalf("visible control %q not found on %dx%d screen:\n%s", label, w, h, dump.String())
	return 0, 0
}

func mouseChecks() *Report {
	specs := []struct{ code, title, status string }{
		{"fail_item", "异常项目甲", "fail"},
		{"review_item", "复核项目乙", "review"},
		{"pass_item", "符合项目丙", "pass"},
		{"skip_item", "未测项目丁", "skip"},
	}
	r := &Report{File: "测试论文.pdf", PageCount: 2,
		Counts:  map[string]int{"fail": 1, "review": 1, "pass": 1, "skip": 1},
		Printed: map[int]string{}, D: &Layout{Pages: []*Page{{N: 1, W: 595, H: 842}, {N: 2, W: 595, H: 842}}}}
	for _, sp := range specs {
		r.Checks = append(r.Checks, &Check{Code: sp.code, Title: sp.title, Status: sp.status, Rule: "5", Expected: "测试说明",
			Observations: []Observation{{Page: 1, Detail: "第一处", Status: sp.status}, {Page: 2, Detail: "第二处", Status: sp.status}}})
	}
	return r
}

func mouseScreen(t *testing.T, width, height int) (*app, tcell.SimulationScreen) {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(width, height)
	t.Cleanup(s.Fini)
	a := &app{s: s, r: mouseChecks()}
	a.refresh()
	a.draw()
	return a, s
}
func mousePress(a *app, x, y int) bool {
	return a.mouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
}

func TestReviewListAndPreviewAt80x24(t *testing.T) {
	a, s := mouseScreen(t, 80, 24)
	line := &Line{Page: 1, Text: "定理 2.1  示例", Y: 406.241}
	a.r.D.Page(1).Lines = []*Line{line}
	a.r.Checks = nil
	a.r.Counts = map[string]int{"review": 6, "pass": 1}
	for i := 1; i <= 6; i++ {
		c := a.r.New(fmt.Sprint(i), fmt.Sprintf("检查项%d", i), "7", "要求")
		c.Add("review", line, "请确认这里是否另起正文段落。")
	}
	a.r.New("ok", "另一项", "7", "要求").Add("pass", 1, "符合")
	a.refresh()
	a.draw()
	mouseFind(t, s, "模板 v"+version)
	mouseFind(t, s, "1–6 / 7 项")
	mouseFind(t, s, "检查项6")
	mouseFind(t, s, "请确认这里是否另起正文段落。")
	mouseClick(t, a, s, "复核")
	mouseFind(t, s, "检查项6")
	a.previewPage = 1
	a.thumb = image.NewGray(image.Rect(0, 0, 60, 84))
	a.draw()
	mouseFind(t, s, "原文  定理 2.1 示例")
	if previewLine(a.r.D.Page(1), 404) != "" {
		t.Fatal("a different baseline should not show a text excerpt")
	}
}
func mouseRelease(a *app, x, y int) bool {
	return a.mouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
}
func mouseClick(t *testing.T, a *app, s tcell.SimulationScreen, label string) bool {
	t.Helper()
	x, y := mouseFind(t, s, label)
	quit := mousePress(a, x, y)
	a.draw()
	if mouseRelease(a, x, y) {
		t.Fatal("button release unexpectedly requested exit")
	}
	a.draw()
	return quit
}
func mouseWheel(a *app, x, y int, b tcell.ButtonMask) {
	a.mouse(tcell.NewEventMouse(x, y, b, tcell.ModNone))
	a.draw()
}

func TestMouseListWheelReleaseAndKeyboard(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	x, y := mouseFind(t, s, "复核项目乙")
	if mousePress(a, x, y) {
		t.Fatal("list click exited")
	}
	a.draw()
	if a.index != 1 {
		t.Fatalf("clicked second result: index=%d", a.index)
	}
	if mouseRelease(a, x, y) {
		t.Fatal("release exited")
	}
	a.draw()
	if a.index != 1 || a.previewPage != 0 {
		t.Fatalf("release repeated click: index=%d preview=%d", a.index, a.previewPage)
	}
	mouseWheel(a, x, y, tcell.WheelDown)
	if a.index != 2 {
		t.Fatalf("wheel down selected %d, want 2", a.index)
	}
	mouseWheel(a, x, y, tcell.WheelUp)
	if a.index != 1 {
		t.Fatalf("wheel up selected %d, want 1", a.index)
	}
	a.key(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone))
	a.draw()
	if a.index != 2 {
		t.Fatalf("keyboard j after mouse selected %d", a.index)
	}
	a.key(tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModNone))
	a.draw()
	if a.index != 1 {
		t.Fatalf("keyboard k after mouse selected %d", a.index)
	}
}

func TestMouseStatusFilterToggle(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	x, y := mouseFind(t, s, "复核")
	if y > 4 {
		t.Fatalf("expected summary count, got y=%d", y)
	}
	mousePress(a, x, y)
	a.draw()
	if filters[a.filter] != "复核" || len(a.list) != 1 || a.list[0].Status != "review" {
		t.Fatalf("summary click did not filter reviews: filter=%d list=%+v", a.filter, a.list)
	}
	mouseRelease(a, x, y)
	a.draw()
	if filters[a.filter] != "复核" {
		t.Fatal("release toggled filter a second time")
	}
	x, y = mouseFind(t, s, "复核")
	mousePress(a, x, y)
	a.draw()
	mouseRelease(a, x, y)
	a.draw()
	if a.filter != 0 || len(a.list) != 4 {
		t.Fatalf("second click did not clear filter: filter=%d items=%d", a.filter, len(a.list))
	}
}

func TestMousePreviousNextObservation(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	if a.obs != 0 {
		t.Fatal("unexpected initial observation")
	}
	mouseClick(t, a, s, "下一处")
	if a.obs != 1 {
		t.Fatalf("next observation=%d", a.obs)
	}
	mouseClick(t, a, s, "上一处")
	if a.obs != 0 {
		t.Fatalf("previous observation=%d", a.obs)
	}
}

func TestMouseFooterControls(t *testing.T) {
	t.Run("filter", func(t *testing.T) {
		a, s := mouseScreen(t, 160, 36)
		mouseClick(t, a, s, "筛选")
		if a.filter == 0 {
			t.Fatal("filter did not change")
		}
	})
	t.Run("search", func(t *testing.T) {
		a, s := mouseScreen(t, 160, 36)
		mouseClick(t, a, s, "搜索")
		if a.typing != "find" {
			t.Fatalf("typing=%q", a.typing)
		}
	})
	t.Run("open", func(t *testing.T) {
		a, s := mouseScreen(t, 160, 36)
		mouseClick(t, a, s, "打开")
		if a.typing != "open" {
			t.Fatalf("typing=%q", a.typing)
		}
	})
	t.Run("help", func(t *testing.T) {
		a, s := mouseScreen(t, 160, 36)
		mouseClick(t, a, s, "帮助")
		if !a.help {
			t.Fatal("help did not open")
		}
	})
	t.Run("quit", func(t *testing.T) {
		a, s := mouseScreen(t, 160, 36)
		x, y := mouseFind(t, s, "退出")
		if !mousePress(a, x, y) {
			t.Fatal("quit did not request exit")
		}
	})
}

func TestMouseNarrowScreenAndResize(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	s.SetSize(55, 20)
	a.draw()
	x, y := mouseFind(t, s, "复核项目乙")
	mousePress(a, x, y)
	a.draw()
	mouseRelease(a, x, y)
	a.draw()
	if a.index != 1 {
		t.Fatalf("narrow screen selected %d", a.index)
	}
	mouseWheel(a, x, y, tcell.WheelDown)
	if a.index != 2 {
		t.Fatalf("narrow screen wheel selected %d", a.index)
	}
	s.SetSize(130, 36)
	a.draw()
	x, y = mouseFind(t, s, "未测项目丁")
	mousePress(a, x, y)
	a.draw()
	mouseRelease(a, x, y)
	a.draw()
	if a.index != 3 {
		t.Fatalf("after resize selected %d", a.index)
	}
}

// A tiny two-page PDF with a visible text layer, generated without external
// fonts or tools. It lets the simulated mouse exercise real PDFium preview.
func mouseTwoPagePDF(t *testing.T) string {
	t.Helper()
	stream1 := "BT /F1 12 Tf 80 700 Td (First page.) Tj ET\n"
	stream2 := "BT /F1 12 Tf 80 700 Td (Second page.) Tj ET\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 7 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream1), stream1),
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 7 0 R >> >> /Contents 6 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream2), stream2),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	p := filepath.Join(t.TempDir(), "两页测试.pdf")
	if err := os.WriteFile(p, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMouseDoubleClickPreviewWheelAndReturn(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	path := mouseTwoPagePDF(t)
	doc, err := openPDF(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(doc.close)
	a.path = path
	a.doc = doc
	x, y := mouseFind(t, s, "复核项目乙")
	mousePress(a, x, y)
	a.draw()
	mouseRelease(a, x, y)
	a.draw()
	if a.previewPage != 0 {
		t.Fatal("single click unexpectedly opened preview")
	}
	mousePress(a, x, y)
	a.draw()
	mouseRelease(a, x, y)
	a.draw()
	if a.previewPage != 1 {
		t.Fatalf("double click preview page=%d", a.previewPage)
	}
	mouseWheel(a, 20, 10, tcell.WheelDown)
	if a.previewPage != 2 {
		t.Fatalf("preview wheel down page=%d", a.previewPage)
	}
	mouseWheel(a, 20, 10, tcell.WheelUp)
	if a.previewPage != 1 {
		t.Fatalf("preview wheel up page=%d", a.previewPage)
	}
	mouseClick(t, a, s, "下一页")
	if a.previewPage != 2 {
		t.Fatalf("next-page click page=%d", a.previewPage)
	}
	mouseClick(t, a, s, "上一页")
	if a.previewPage != 1 {
		t.Fatalf("previous-page click page=%d", a.previewPage)
	}
	mouseClick(t, a, s, "返回")
	if a.previewPage != 0 {
		t.Fatalf("return left preview page=%d", a.previewPage)
	}
}

func TestMouseInputClickMovesCursor(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	a.typing = "open"
	a.setInput("ABCD")
	a.draw()
	x, y := mouseFind(t, s, "ABCD")
	mousePress(a, x+2, y)
	a.draw()
	mouseRelease(a, x+2, y)
	a.draw()
	if a.cursor != 2 {
		t.Fatalf("clicked after AB: cursor=%d", a.cursor)
	}
	a.key(tcell.NewEventKey(tcell.KeyRune, 'X', tcell.ModNone))
	a.draw()
	if a.input != "ABXCD" {
		t.Fatalf("insertion after click: %q", a.input)
	}
}

func TestMouseBrowseDirectoryAndOpenPDF(t *testing.T) {
	a, s := mouseScreen(t, 130, 36)
	root := t.TempDir()
	child := filepath.Join(root, "论文目录")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	sample := mouseTwoPagePDF(t)
	content, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(child, "测试论文.pdf")
	if err := os.WriteFile(pdf, content, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ctx = ctx
	defer cancel()
	a.result = make(chan loadResult, 1)
	a.progress = make(chan [2]int, 1)
	a.typing = "open"
	a.setInput(root)
	a.draw()
	x, y := mouseFindFrom(t, s, "浏览", 18)
	mousePress(a, x, y)
	a.draw()
	mouseRelease(a, x, y)
	a.draw()
	if a.browser == nil {
		t.Fatal("browse button did not open file browser")
	}
	mouseClick(t, a, s, "论文目录")
	if a.browser == nil || a.browser.path != child {
		t.Fatalf("directory not opened: %+v", a.browser)
	}
	mouseClick(t, a, s, "测试论文.pdf")
	if a.browser != nil || a.path != pdf || !a.busy {
		t.Fatalf("PDF selection did not start audit: path=%q busy=%v", a.path, a.busy)
	}
	select {
	case result := <-a.result:
		if result.doc != nil {
			defer result.doc.close()
		}
		if result.err != nil || result.r == nil || result.r.PageCount != 2 {
			t.Fatalf("selected PDF failed: %+v", result)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("selected PDF audit timed out")
	}
}
