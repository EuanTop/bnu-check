package main

import (
	"math"
	"testing"
)

func TestFootnoteEvidence(t *testing.T) {
	page := func(n int, text string, more string, dy float64) *Page {
		p := &Page{N: n, W: 595, H: 842, Rules: [][4]float64{{90, 630, 190, 630.4}}}
		p.Lines = append(p.Lines, extrasTestLine(n, text, "Songti", 9, 90, 350, 640, false))
		if more != "" {
			p.Lines = append(p.Lines, extrasTestLine(n, more, "Songti", 9, 99, 300, 640+dy, false))
		}
		return p
	}
	single := page(1, "①单行脚注", "", 0)
	second := page(2, "①另一条脚注", "续行", 11.7)
	for _, tc := range []struct {
		name  string
		pages []*Page
		want  string
		at    int
	}{
		{"one line", []*Page{single}, "skip", 1},
		{"two different notes", []*Page{page(1, "①第一条脚注", "②第二条脚注", 22)}, "skip", 1},
		{"one per page", []*Page{single, page(2, "①第二页的脚注", "", 0)}, "skip", 1},
		{"short continuation", []*Page{page(1, "①第一行", "行。", 11.7)}, "pass", 1},
		{"gap", []*Page{page(1, "①第一行", "续行", 25)}, "review", 1},
		{"later measurable page", []*Page{single, second}, "pass", 2},
		{"later single", []*Page{second, single}, "pass", 2},
		{"later abnormal page", []*Page{single, page(2, "①第一行", "续行", 22)}, "review", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Report{D: &Layout{Pages: tc.pages}}
			extrasFootnotes(r)
			c := extrasTestCheck(t, r, "footnote_spacing")
			if c.Status != tc.want || len(c.Observations) != 1 || c.Observations[0].Page != tc.at {
				t.Fatalf("spacing %+v", c)
			}
			for _, id := range []string{"footnote_style", "footnote_number"} {
				if extrasTestCheck(t, r, id).Status != "pass" {
					t.Fatalf("lost %s check", id)
				}
			}
		})
	}
}

func TestTheoremOnlySkipsLabel(t *testing.T) {
	line := func(label, bodyFont string) *Line {
		return lineOf(1, []Span{
			{Font: "SimHei", Text: label, X: 90, End: 199, Y: 120, Size: 12},
			{Font: "SimSun", Text: "这里是定理的内容", X: 202, End: 300, Y: 120, Size: 12},
			{Font: bodyFont, Text: "定理后的普通文字", X: 300, End: 420, Y: 120, Size: 12},
		})
	}
	for _, tc := range []struct {
		label, font string
		exclude     bool
		status      string
	}{
		{"定理 2.1（标题）：", "SimSun", true, "pass"},
		{"定理 2.1（标题）：", "SimHei", true, "review"},
		{"定理 2.1（标题）：", "Arial", true, "review"},
		{"定理的历史：", "SimSun", false, "review"},
		{"定理2的讨论", "SimSun", false, "review"},
	} {
		l := line(tc.label, tc.font)
		if (theoremBodyStart(l) > 0) != tc.exclude {
			t.Fatalf("invalid prefix %s", tc.label)
		}
		c := &Check{Status: "skip"}
		styleBodyFonts(c, []*Line{l}, styleHanRun, "宋体")
		if c.Status != tc.status {
			t.Fatalf("label %s body %s: %+v", tc.label, tc.font, c)
		}
	}
}

func TestMarginNeedsAlignedTextAndHeader(t *testing.T) {
	p := &Page{W: 595, H: 842, Rules: [][4]float64{{89, 52, 506, 53}}}
	for _, tc := range []struct {
		edges []float64
		want  float64
	}{
		{[]float64{90, 126, 90, 157, 98}, 90},
		{[]float64{90, 110, 125, 163, 142}, 125},
		{[]float64{80, 80, 120, 135, 145}, 120},
	} {
		if got := visibleRightMargin(p, 90, tc.edges); math.Abs(got-tc.want) > .1 {
			t.Errorf("got %v, want %v", got, tc.want)
		}
	}
	p.Rules = nil
	if got := visibleRightMargin(p, 90, []float64{90, 90, 117, 123, 124}); got != 117 {
		t.Fatal(got)
	}
}

func TestNarrowTableNeedsHeaderAndData(t *testing.T) {
	cap := extrasTestLine(1, "表 2 数据", "Songti", 10.5, 250, 345, 90, false)
	header := lineOf(1, []Span{{Text: "类型", X: 235, End: 257, Y: 115, Size: 11}, {Text: "数值", X: 315, End: 337, Y: 115, Size: 11}})
	data := extrasTestLine(1, "样本甲", "Songti", 11, 235, 268, 148, false)
	rules := [][4]float64{{210, 100, 385, 101}, {210, 128, 385, 129}, {210, 165, 385, 166}}
	p := &Page{N: 1, W: 595, H: 842, Rules: rules, Lines: []*Line{cap, header, data}}
	if !narrowTableBelow(p, cap) {
		t.Fatal("narrow table not detected")
	}
	for _, lines := range [][]*Line{{cap}, {cap, header}, {cap, data}, {cap, header, extrasTestLine(1, "图 1 图片", "Songti", 10.5, 250, 345, 148, false)}} {
		p.Lines = lines
		if narrowTableBelow(p, cap) {
			t.Fatal("insufficient table evidence")
		}
	}
	p.Lines = []*Line{cap, header, data}
	p.Rules = rules[:2]
	if narrowTableBelow(p, cap) {
		t.Fatal("missing bottom rule")
	}
	p.Rules = rules
	p.Rules[2][0] = 175
	if narrowTableBelow(p, cap) {
		t.Fatal("misaligned rules")
	}
}
