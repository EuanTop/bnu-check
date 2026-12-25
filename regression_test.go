package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func regressionSpan(text string, x, end, y, size float64) Span {
	return Span{Text: text, X: x, End: end, Y: y, Size: size, Font: "Heiti"}
}
func regressionCheck(t *testing.T, r *Report, code string) *Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.Code == code {
			return c
		}
	}
	t.Fatalf("missing check %s", code)
	return nil
}

func TestRegressionCaptionTitleStartingWithDigits(t *testing.T) {
	for _, tt := range []struct{ number, want string }{{"1", "pass"}, {"3", "review"}} {
		t.Run(tt.number, func(t *testing.T) {
			p := &Page{N: 1, W: 595, H: 842}
			spans := []Span{
				regressionSpan("表", 237.08, 247.58, 340, 10.5),
				regressionSpan(tt.number, 247.58, 258.08, 340, 10.5),
				regressionSpan("4", 262.36, 272.86, 340, 10.5),
				regressionSpan("0", 272.86, 283.36, 340, 10.5),
				regressionSpan("个", 283.36, 293.86, 340, 10.5),
				regressionSpan("样", 293.86, 304.36, 340, 10.5),
				regressionSpan("本", 304.36, 314.86, 340, 10.5),
				regressionSpan("的", 314.86, 325.36, 340, 10.5),
				regressionSpan("结", 325.36, 335.86, 340, 10.5),
				regressionSpan("果", 335.86, 346.36, 340, 10.5),
			}
			groupLines(p, spans)
			if len(p.Lines) != 1 || !strings.Contains(p.Lines[0].Text, " 40") {
				t.Fatalf("gap not preserved: %+v", p.Lines)
			}
			d := &Layout{Pages: []*Page{p}, Body: 1, End: 2, After: 2, Titles: map[int]*Line{}}
			r := &Report{D: d}
			styleCaptions(r, "表", "table")
			check := regressionCheck(t, r, "table_num")
			if check.Status != tt.want {
				t.Fatalf("expected %s for number %s, got %+v", tt.want, tt.number, check)
			}
			if len(check.Observations) == 0 || strings.Contains(check.Observations[0].Detail, "表"+tt.number+"40") {
				t.Fatalf("title digits were treated as number: %+v", check)
			}
		})
	}
}

func TestRegressionFooterMixedWithFarFigureText(t *testing.T) {
	for _, tt := range []struct {
		tag, art   string
		artX, artY float64
	}{
		{"40", "甲", 588.88, 800.97}, {"87", "乙", 132.52, 798.99},
	} {
		t.Run(tt.tag, func(t *testing.T) {
			p := &Page{N: 1, W: 595.28, H: 841.89}
			spans := []Span{regressionSpan("正文", 100, 124, 100, 12),
				regressionSpan(tt.art, tt.artX, tt.artX+6, tt.artY, 4),
				regressionSpan(string(tt.tag[0]), 292.39, 297.64, 799.78, 10.5),
				regressionSpan(string(tt.tag[1]), 297.64, 302.89, 799.78, 10.5)}
			groupLines(p, spans)
			if p.Tag != tt.tag || p.Number == nil || p.Number.Key != tt.tag {
				t.Fatalf("footer tag=%q number=%+v foot=%+v", p.Tag, p.Number, p.Foot)
			}
			if p.Number.Mid() < 290 || p.Number.Mid() > 305 {
				t.Fatalf("incorrect page number location %+v", p.Number)
			}
		})
	}
}

func TestRegressionRaisedLatexGlyphIsPartOfTitle(t *testing.T) {
	p := &Page{N: 1, W: 595, H: 842}
	groupLines(p, []Span{
		regressionSpan("L", 100, 110, 110.4, 16),
		regressionSpan("A", 110, 120, 110.4, 16),
		regressionSpan("T", 120, 130, 110.4, 16),
		regressionSpan("E", 130, 140, 106.8, 16),
		regressionSpan("X", 140, 150, 110.4, 16),
	})
	if len(p.Lines) != 1 || p.Lines[0].Key != "LATEX" {
		t.Fatalf("raised glyph split from title: %+v", p.Lines)
	}
}

func regressionTextLine(page int, text string, y float64) *Line {
	return &Line{Page: page, Text: text, Key: compact(text), Size: 10.5, X: 100, End: 400, Y: y,
		Spans: []Span{{Text: text, Font: "TimesNewRoman", Size: 10.5, X: 100, End: 400, Y: y}}}
}
func TestRegressionTeXOptionalArgsDoNotHideRealCitations(t *testing.T) {
	for _, tt := range []struct{ name, body, want, detail string }{
		{"optional only with real cited entry", `代码 \cite[42]{key} 现有研究[1]`, "pass", "[1]"},
		{"missing citation on same line", `代码 \cite[42]{key} 现有研究[3]`, "review", "[3]"},
		{"two optional arguments", `代码 \cite[see][42]{key} 现有研究[3]`, "review", "[3]"},
		{"real missing citation", `研究[42]`, "review", "[42]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := &Page{N: 1, W: 595, H: 842, Lines: []*Line{regressionTextLine(1, tt.body, 150)}}
			refs := &Page{N: 2, W: 595, H: 842, Lines: []*Line{regressionTextLine(2, "[1] 文献题名", 150)}}
			d := &Layout{Pages: []*Page{body, refs}, BodyPages: []*Page{body}, RefPages: []*Page{refs}, Body: 1, Refs: 2, End: 3}
			r := &Report{D: d}
			checkReferences(r)
			c := regressionCheck(t, r, "ref_links")
			if c.Status != tt.want || len(c.Observations) == 0 || !strings.Contains(c.Observations[0].Detail, tt.detail) {
				t.Fatalf("citation check: %+v", c)
			}
		})
	}
}

func TestRegressionExportRejectsChangedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "中文论文.pdf")
	if err := os.WriteFile(path, []byte("first source"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{options: options{path: path}, doc: &document{info: info}, r: &Report{File: filepath.Base(path)}}
	a.export()
	first := filepath.Join(dir, "中文论文.bnu.json")
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("first export: %v, notice=%q", err, a.notice)
	}
	a.export()
	second := filepath.Join(dir, "中文论文.bnu-2.json")
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("second export: %v, notice=%q", err, a.notice)
	}
	// Replace with a different file of the same length and timestamp; identity
	// must be checked as well as size and modification time.
	replacement := filepath.Join(dir, "replacement")
	if err := os.WriteFile(replacement, []byte("other source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	a.export()
	if _, err := os.Stat(filepath.Join(dir, "中文论文.bnu-3.json")); !os.IsNotExist(err) {
		t.Fatalf("stale export was created or stat failed: %v", err)
	}
	if !strings.Contains(a.notice, "变化") {
		t.Fatalf("no stale-file notice: %q", a.notice)
	}
}

func TestRegressionNarrowScreenDraw(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(55, 20)
	c := &Check{Code: "paper", Title: "纸张尺寸", Rule: "5", Expected: "内页 A4", Status: "pass", Observations: []Observation{{Page: 1, Detail: "A4", Status: "pass"}}}
	r := &Report{File: "test.pdf", PageCount: 1, Counts: map[string]int{"pass": 1}, Checks: []*Check{c}, Printed: map[int]string{}}
	a := &app{s: s, r: r}
	a.refresh()
	a.draw()
	cells, w, h := s.GetContents()
	if w != 55 || h != 20 {
		t.Fatalf("screen=%dx%d", w, h)
	}
	var text strings.Builder
	for _, cell := range cells {
		for _, r := range cell.Runes {
			text.WriteRune(r)
		}
	}
	if !strings.Contains(text.String(), "纸张尺寸") || !strings.Contains(text.String(), "内页 A4") {
		t.Fatalf("narrow screen lost list or detail: %s", text.String())
	}
}

func TestRegressionFigureTextDoesNotChangeParagraphMargin(t *testing.T) {
	for _, tt := range []struct {
		name        string
		outlierSize float64
		want        string
	}{
		{"small figure label is ignored", 5, "pass"},
		{"normal size text outside margin is reviewed", 12, "review"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &Page{N: 2, W: 595.28, H: 841.89}
			lines := make([]*Line, 0, 3)
			for i := 0; i < 3; i++ {
				y := 100 + float64(i)*20
				spans := []Span{regressionSpan("这是位于正文正常边界的较长段落文字", 89.86, 505.42, y, 12)}
				if i == 2 {
					spans = append([]Span{regressionSpan("越界", 27.73, 51.65, y+1.37, tt.outlierSize)}, spans...)
				}
				lines = append(lines, lineOf(2, spans))
			}
			c := &Check{Code: "margins", Status: "skip"}
			styleMargins(c, p, lines)
			if c.Status != tt.want || len(c.Observations) != 1 {
				t.Fatalf("margin result %+v", c)
			}
			if tt.want == "review" && (c.Observations[0].Page != 2 || c.Observations[0].Y == nil || *c.Observations[0].Y < 139 || *c.Observations[0].Y > 142) {
				t.Fatalf("actual offending line was not localized: %+v", c.Observations[0])
			}
		})
	}
}
