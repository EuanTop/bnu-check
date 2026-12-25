package main

import (
	"strings"
	"testing"
)

func extrasTestLine(page int, text, font string, size, x, end, y float64, bold bool) *Line {
	return &Line{Page: page, Text: text, Key: compact(text), Size: size, X: x, End: end, Y: y,
		Spans: []Span{{Text: text, Font: font, Size: size, X: x, End: end, Y: y, Bold: bold}}}
}

func extrasTestCheck(t *testing.T, r *Report, code string) *Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.Code == code {
			return c
		}
	}
	t.Fatalf("missing check %s", code)
	return nil
}

func TestExtrasFootnotesRequireBothRuleAndNumber(t *testing.T) {
	makePage := func(size float64, second string, withRule bool) *Page {
		p := &Page{N: 1, W: 595, H: 842}
		if withRule {
			p.Rules = [][4]float64{{90, 630, 190, 630.4}}
		}
		p.Lines = []*Line{
			extrasTestLine(1, "①第一条脚注内容需要检查", "SongtiSC-Light", size, 90, 300, 640, false),
			extrasTestLine(1, "第一条脚注续行内容需要检查", "SongtiSC-Light", size, 103, 320, 652, false),
			extrasTestLine(1, second+"第二条脚注内容需要检查", "SongtiSC-Light", size, 90, 300, 664, false),
		}
		return p
	}
	for _, tt := range []struct {
		name          string
		page          *Page
		style, number string
	}{
		{"valid", makePage(9, "②", true), "pass", "pass"},
		{"wrong size and numbering", makePage(12, "③", true), "fail", "fail"},
		{"no rule is uncertain", makePage(12, "③", false), "review", "skip"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := &Report{D: &Layout{Pages: []*Page{tt.page}}}
			extrasFootnotes(r)
			if got := extrasTestCheck(t, r, "footnote_style").Status; got != tt.style {
				t.Fatalf("style %s, want %s", got, tt.style)
			}
			if got := extrasTestCheck(t, r, "footnote_number").Status; got != tt.number {
				t.Fatalf("number %s, want %s", got, tt.number)
			}
		})
	}
}

func TestExtrasDoesNotReportMidpageCircledFigureLabelAsFootnote(t *testing.T) {
	p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{
		extrasTestLine(1, "①问卷调查实施步骤", "Songti", 9, LEFT, 210, 495, false),
	}}
	r := &Report{D: &Layout{Pages: []*Page{p}}}
	extrasFootnotes(r)
	if got := extrasTestCheck(t, r, "footnote_style").Status; got != "skip" {
		t.Fatalf("midpage figure label must not imply a footnote: %s", got)
	}
}

func TestExtrasCaptionGapAndImageEvidence(t *testing.T) {
	caption := &Line{Page: 1, Text: "图1 题名文字", Key: "图1题名文字", Size: 10.5, X: 200, End: 350, Y: 210,
		Spans: []Span{
			{Text: "图", Font: "Songti", X: 200, End: 210.5, Size: 10.5},
			{Text: "1", Font: "TimesNewRoman", X: 210.5, End: 215.75, Size: 10.5},
			{Text: "题名文字", Font: "Songti", X: 226.25, End: 350, Size: 10.5},
		}}
	if got, ok := extrasCaptionGap(caption); !ok || got != 10.5 {
		t.Fatalf("gap %v, ok %v", got, ok)
	}
	p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{caption}, Images: [][4]float64{{150, 100, 450, 200}}}
	r := &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2}}
	extrasCaptionChecks(r)
	if got := extrasTestCheck(t, r, "figure_position").Status; got != "pass" {
		t.Fatalf("position %s", got)
	}
	if got := extrasTestCheck(t, r, "caption_number_gap").Status; got != "pass" {
		t.Fatalf("gap %s", got)
	}
	p.Images = [][4]float64{{150, 220, 450, 320}}
	r = &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2}}
	extrasCaptionChecks(r)
	if got := extrasTestCheck(t, r, "figure_position").Status; got != "fail" {
		t.Fatalf("unique bitmap clearly below caption: %s", got)
	}
	p.Forms = [][4]float64{{150, 100, 450, 200}}
	r = &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2}}
	extrasCaptionChecks(r)
	if got := extrasTestCheck(t, r, "figure_position").Status; got != "review" {
		t.Fatalf("a plausible vector above makes placement ambiguous: %s", got)
	}
	p.Forms = nil
	p.Images = append(p.Images, [4]float64{120, 500, 250, 600})
	r = &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2}}
	extrasCaptionChecks(r)
	if got := extrasTestCheck(t, r, "figure_position").Status; got != "review" {
		t.Fatalf("multiple images make placement ambiguous: %s", got)
	}
	p.Images = nil
	r = &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2}}
	extrasCaptionChecks(r)
	if got := extrasTestCheck(t, r, "figure_position").Status; got != "review" {
		t.Fatalf("missing image must not be a failure: %s", got)
	}
}

func TestExtrasVectorFigureGroupsNeedReliableGeometry(t *testing.T) {
	caption := extrasTestLine(1, "图1 题名文字", "Songti", 10.5, 245, 350, 210, false)
	for _, tc := range []struct {
		name  string
		forms [][4]float64
		extra *Line
		want  string
	}{
		{"single centred vector", [][4]float64{{150, 100, 450, 200}}, nil, "pass"},
		{"two adjacent subfigures", [][4]float64{{150, 100, 285, 198}, {305, 100, 445, 200}}, nil, "pass"},
		{"distant forms", [][4]float64{{95, 100, 145, 200}, {450, 100, 500, 200}}, nil, "review"},
		{"overlapping graphics", [][4]float64{{150, 100, 400, 198}, {300, 100, 445, 200}}, nil, "review"},
		{"two candidate rows", [][4]float64{{150, 100, 445, 160}, {150, 170, 445, 200}}, nil, "review"},
		{"side container is unrelated", [][4]float64{{95, 100, 180, 200}}, nil, "review"},
		{"body text intervenes", [][4]float64{{150, 100, 450, 190}}, extrasTestLine(1, "这是一段横跨整行的正文，用来阻止错误匹配。", "Songti", 12, 90, 500, 200, false), "review"},
		{"another caption at same level", [][4]float64{{150, 100, 450, 190}}, extrasTestLine(1, "图2 另一个图", "Songti", 10.5, 360, 440, 210, false), "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{caption}, Forms: tc.forms}
			if tc.extra != nil {
				p.Lines = append(p.Lines, tc.extra)
			}
			ok := len(extrasFigureMatches(p)[caption].row) > 0
			if (tc.want == "pass") != ok {
				t.Fatalf("matching %v, want %s", ok, tc.want)
			}
		})
	}
}

func TestExtrasConsecutiveFigures(t *testing.T) {
	top := extrasTestLine(1, "图1 上图", "Songti", 10.5, 245, 350, 216, false)
	bottom := extrasTestLine(1, "图2 下图", "Songti", 10.5, 245, 350, 290, false)
	third := extrasTestLine(1, "图3 第三幅图", "Songti", 10.5, 224, 371, 390, false)
	p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{top, bottom, third},
		Forms: [][4]float64{{90, 310, 505, 375}, {95, 80, 500, 200}}, Images: [][4]float64{{90, 235, 505, 274}}}
	matches := extrasFigureMatches(p)
	for i, l := range p.Lines {
		m := matches[l]
		if len(m.row) != 1 || m.row[0][3] != []float64{200, 274, 375}[i] {
			t.Fatalf("wrong graphic for %s: %+v", l.Text, m)
		}
	}
	// Without the middle caption the third cannot stand in for it.
	p.Lines = []*Line{top, third}
	if m := extrasFigureMatches(p)[top]; len(m.row) != 0 || m.reason == "" {
		t.Fatalf("unclaimed graphic below: %+v", m)
	}
	p.Images = nil
	p.Forms = p.Forms[1:]
	p.Lines = []*Line{top, bottom}
	if m := extrasFigureMatches(p)[bottom]; len(m.row) != 0 || m.reason == "" {
		t.Fatalf("one graphic reused for a second caption: %+v", m)
	}
}

func TestExtrasLabelledPanels(t *testing.T) {
	caption := extrasTestLine(1, "图1 组图", "Songti", 10.5, 245, 350, 350, false)
	panelText := func(text string, x float64) Span {
		return Span{Text: text, Font: "Songti", Size: 10.5, X: x, End: x + 44, Y: 316}
	}
	left, right := panelText("（a）左图", 110), panelText("（b）右图", 320)
	labels := []Span{left, right}
	for _, tc := range []struct {
		name        string
		labels      []Span
		left, right [4]float64
		want        bool
	}{
		{"small overlap", labels, [4]float64{90, 180, 290, 300}, [4]float64{286, 181, 505, 300}, true},
		{"unequal heights", []Span{panelText("(a)左图", 110), panelText("(b)右图", 320)}, [4]float64{90, 160, 298, 334}, [4]float64{300, 163, 505, 301}, true},
		{"unlabelled overlap", nil, [4]float64{90, 180, 290, 300}, [4]float64{286, 181, 505, 300}, false},
		{"missing label", []Span{left}, [4]float64{90, 160, 298, 334}, [4]float64{300, 163, 505, 301}, false},
		{"duplicate label", []Span{left, panelText("(a)右图", 320)}, [4]float64{90, 180, 290, 300}, [4]float64{286, 181, 505, 300}, false},
		{"both labels under left panel", []Span{left, panelText("(b)补充", 180)}, [4]float64{90, 160, 298, 334}, [4]float64{300, 163, 505, 301}, false},
		{"labels merged in one span", []Span{panelText("(a)甲(b)乙", 110)}, [4]float64{90, 160, 298, 334}, [4]float64{300, 163, 505, 301}, false},
		{"large overlap", labels, [4]float64{90, 180, 330, 300}, [4]float64{270, 181, 505, 300}, false},
		{"staggered panels", labels, [4]float64{90, 220, 298, 334}, [4]float64{300, 153, 505, 301}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Page{N: 1, W: 595, H: 842, Forms: [][4]float64{tc.right, tc.left}}
			if len(tc.labels) > 0 {
				p.Lines = append(p.Lines, lineOf(1, tc.labels))
			}
			p.Lines = append(p.Lines, caption)
			m := extrasFigureMatches(p)[caption]
			if (len(m.row) == 2) != tc.want || (!tc.want && m.reason == "") {
				t.Fatalf("match=%+v, want %t", m, tc.want)
			}
		})
	}
}

func TestExtrasFigureCaptionMayReferToPreviousPage(t *testing.T) {
	for _, tc := range []struct {
		name       string
		images     [][4]float64
		graphics   [][4]float64
		incomplete bool
		want       string
	}{
		{"previous image", [][4]float64{{100, 540, 495, 735}}, nil, false, "review"},
		{"previous vector", nil, [][4]float64{{100, 540, 495, 735}}, false, "review"},
		{"incomplete previous page", nil, nil, true, "review"},
		{"only a header rule", nil, [][4]float64{{90, 40, 500, 40}}, false, "fail"},
		{"no earlier graphic", nil, nil, false, "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := &Page{N: 1, W: 595, H: 842, Images: tc.images, Graphics: tc.graphics, ObjectsIncomplete: tc.incomplete}
			caption := extrasTestLine(2, "图1 上页的图片", "Songti", 10.5, 245, 350, 105, false)
			current := &Page{N: 2, W: 595, H: 842, Lines: []*Line{caption}, Images: [][4]float64{{100, 125, 495, 255}}}
			r := &Report{D: &Layout{Pages: []*Page{prev, current}, Body: 1, End: 3}}
			extrasCaptionChecks(r)
			if got := extrasTestCheck(t, r, "figure_position").Status; got != tc.want {
				t.Fatalf("cross-page caption got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestExtrasDoesNotTreatProseOrSubfigureAsCaption(t *testing.T) {
	p := &Page{N: 1, W: 595, H: 842}
	prose := extrasTestLine(1, "图 5 展示了正文中的结果，后续还会讨论。", "SongtiSC-Light", 12, LEFT+24, 500, 200, false)
	subfigure := extrasTestLine(1, "(a) 局部图像", "SongtiSC-Light", 10.5, 200, 350, 220, false)
	if extrasIsCaption(p, prose) || extrasIsCaption(p, subfigure) {
		t.Fatal("body prose or subfigure label treated as a caption")
	}
}

func TestExtrasFindsTableCaptionBelowRuledTable(t *testing.T) {
	caption := extrasTestLine(1, "表1 表格题名", "SongtiSC-Light", 10.5, 245, 350, 180, false)
	p := &Page{N: 1, W: 595, H: 842, Rules: [][4]float64{{90, 130, 500, 130}, {90, 150, 500, 150}, {90, 170, 500, 170}}, Lines: []*Line{
		extrasTestLine(1, "表格第一行文字", "SongtiSC-Light", 12, 90, 400, 140, false),
		extrasTestLine(1, "表格第二行文字", "SongtiSC-Light", 12, 90, 400, 160, false), caption,
	}}
	r := &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2}}
	extrasCaptionChecks(r)
	if got := extrasTestCheck(t, r, "table_position").Status; got != "fail" {
		t.Fatalf("table caption below ruled table: %s", got)
	}
}

func TestExtrasAchievementsAndCommitteeSizes(t *testing.T) {
	for _, tt := range []struct {
		size float64
		want string
	}{{10.5, "review"}, {12, "fail"}} {
		title := extrasTestLine(2, "攻读学位期间取得的学术成果", "HeitiSC-Medium", 16, 180, 420, 100, true)
		entry := extrasTestLine(2, "[1] 作者. 已发表论文题名和来源", "SongtiSC-Light", tt.size, 90, 400, 150, false)
		p1, p2 := &Page{N: 1, W: 595, H: 842}, &Page{N: 2, W: 595, H: 842, Lines: []*Line{title, entry}}
		d := &Layout{Pages: []*Page{p1, p2}, Body: 1, End: 3, Titles: map[int]*Line{2: title}, Anchors: map[string]int{"攻读学位期间取得的学位论文相关成果": 2}}
		r := &Report{D: d}
		extrasBackmatter(r)
		if got := extrasTestCheck(t, r, "achievements_format").Status; got != tt.want {
			t.Fatalf("size %.1f: %s, want %s", tt.size, got, tt.want)
		}
	}
	for _, tt := range []struct {
		size float64
		want string
	}{{12, "pass"}, {7.5, "fail"}} {
		title := extrasTestLine(2, "答辩委员会名单", "Heiti", 16, 220, 380, 100, true)
		p1 := &Page{N: 1, W: 595, H: 842}
		p2 := &Page{N: 2, W: 595, H: 842, Rules: [][4]float64{{90, 130, 500, 130}, {90, 150, 500, 150}, {90, 170, 500, 170}}, Lines: []*Line{
			title,
			extrasTestLine(2, "主席 张三 教授", "SongtiSC-Light", tt.size, 90, 400, 140, false),
			extrasTestLine(2, "委员 李四 教授", "SongtiSC-Light", tt.size, 90, 400, 160, false),
		}}
		d := &Layout{Pages: []*Page{p1, p2}, Body: 1, End: 3, Titles: map[int]*Line{2: title}, Anchors: map[string]int{"答辩委员会名单": 2}}
		r := &Report{D: d}
		extrasBackmatter(r)
		if got := extrasTestCheck(t, r, "committee_table_format").Status; got != tt.want {
			t.Fatalf("table size %.1f: %s, want %s", tt.size, got, tt.want)
		}
	}
}

func TestExtrasBackmatterIgnoresAppendixSubheadings(t *testing.T) {
	title := extrasTestLine(2, "附录 A 数据与统计说明", "HeitiSC-Medium", 16, 200, 400, 100, true)
	heading := extrasTestLine(2, "A.1 问卷数据的整理与分类方法", "HeitiSC-Light", 15, LEFT, 400, 130, false)
	lines := []*Line{title, heading}
	for i := 0; i < 3; i++ {
		lines = append(lines, extrasTestLine(2, "这是附录的正文内容，用于检查正文字号与行距。", "SongtiSC-Light", 12, LEFT, 490, 150+20*float64(i), false))
	}
	p1 := &Page{N: 1, W: 595, H: 842}
	p2 := &Page{N: 2, W: 595, H: 842, Lines: lines}
	r := &Report{D: &Layout{Pages: []*Page{p1, p2}, Body: 1, End: 3, Titles: map[int]*Line{2: title}}}
	extrasBackmatter(r)
	if got := extrasTestCheck(t, r, "back_body_format").Status; got != "pass" {
		t.Fatalf("appendix heading was mistaken for body text: %s", got)
	}
}

func TestExtrasEnglishAbstractSpacing(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		indent, margin             float64
		indentStatus, marginStatus string
	}{
		{"four spaces and five spaces", 12, 25, "pass", "pass"},
		{"no indent", 0, 25, "fail", "pass"},
		{"insufficient title margin", 12, 2, "pass", "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			title := extrasTestLine(1, "A RESEARCH TITLE", "TimesNewRomanPSMT", 16, LEFT+tc.margin, 595-LEFT-tc.margin, 100, false)
			label := extrasTestLine(1, "ABSTRACT", "TimesNewRomanPS-BoldMT", 14, 250, 345, 170, true)
			body := extrasTestLine(1, "The first paragraph of the abstract has sufficient width.", "TimesNewRomanPSMT", 12, LEFT+tc.indent, 500, 230, false)
			p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{title, label, body}}
			r := &Report{D: &Layout{Pages: []*Page{p}, En: 1, End: 2}}
			extrasAbstracts(r)
			if got := extrasTestCheck(t, r, "abstract_indent").Status; got != tc.indentStatus {
				t.Fatalf("indent %s", got)
			}
			detail := extrasTestCheck(t, r, "abstract_indent").Observations[0].Detail
			if !strings.Contains(detail, "实测缩进") || !strings.Contains(detail, "四个空格约为 12.0 磅") {
				t.Fatalf("indent explanation must distinguish observed and target: %s", detail)
			}
			if got := extrasTestCheck(t, r, "english_title_margin").Status; got != tc.marginStatus {
				t.Fatalf("margin %s", got)
			}
			if got := extrasTestCheck(t, r, "abstract_blank_lines").Status; got != "pass" {
				t.Fatalf("blank lines %s", got)
			}
		})
	}
}

func TestStructureRepeatedTocIndentAndReferenceDefects(t *testing.T) {
	toc := &Page{N: 1, W: 595, H: 842}
	for i, label := range []string{"1.1 第一节..........1", "1.2 第二节..........2", "1.3 第三节..........3"} {
		toc.Lines = append(toc.Lines, extrasTestLine(1, label, "Songti", 12, LEFT+24, 595-LEFT, 100+float64(i)*18, false))
	}
	r := &Report{D: &Layout{Pages: []*Page{toc}, TocPages: []*Page{toc}, End: 2}}
	checkTOC(r)
	if got := extrasTestCheck(t, r, "toc_indent").Status; got != "fail" {
		t.Fatalf("repeated indentation: %s", got)
	}

	ref := &Page{N: 1, W: 595, H: 842}
	for i, label := range []string{"[1] First reference content", "[3] Second reference content", "[4] Third reference content"} {
		ref.Lines = append(ref.Lines, extrasTestLine(1, label, "TimesNewRomanPSMT", 12, LEFT, 400, 100+float64(i)*16, false))
	}
	r = &Report{D: &Layout{Pages: []*Page{ref}, RefPages: []*Page{ref}, Refs: 1, End: 2}}
	checkReferences(r)
	if got := extrasTestCheck(t, r, "ref_size").Status; got != "fail" {
		t.Fatalf("repeated reference size: %s", got)
	}
	numbers := extrasTestCheck(t, r, "ref_numbers")
	if numbers.Status != "fail" || len(numbers.Observations) != 2 {
		t.Fatalf("duplicate numbering reports: %+v", numbers)
	}
}

func TestExtrasTOCMissingFourthLevelAndFont(t *testing.T) {
	toc := &Page{N: 1, W: 595, H: 842, Lines: []*Line{
		extrasTestLine(1, "第1章 绪论............1", "SongtiSC-Bold", 12, 90, 505, 100, true),
		extrasTestLine(1, "1.1 第一节............1", "SongtiSC-Light", 12, 102, 505, 118, false),
	}}
	body := &Page{N: 2, W: 595, H: 842, Lines: []*Line{
		extrasTestLine(2, "1.1.1.1 第一款", "HeitiSC-Light", 12, 90, 300, 100, false),
		extrasTestLine(2, "1.1.1.2 第二款", "HeitiSC-Light", 12, 90, 300, 120, false),
	}}
	r := &Report{D: &Layout{Pages: []*Page{toc, body}, TocPages: []*Page{toc}, BodyPages: []*Page{body}, Toc: 1, Body: 2, End: 3}}
	extrasContents(r)
	if c := extrasTestCheck(t, r, "toc_levels"); c.Status != "fail" || len(c.Observations) != 2 {
		t.Fatalf("missing fourth level: %+v", c)
	}
	if got := extrasTestCheck(t, r, "toc_family").Status; got != "pass" {
		t.Fatalf("directory family %s", got)
	}
	if got := extrasTestCheck(t, r, "toc_chapter_bold").Status; got != "pass" {
		t.Fatalf("chapter weight %s", got)
	}
}

func TestExtrasTOCFrontEntriesRequireReadableMatchedContents(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		roman, matched, body bool
		want                 string
	}{
		{"readable and matched", false, true, true, "pass"},
		{"Roman front entry", true, true, true, "review"},
		{"page match missing", false, false, true, "skip"},
		{"body unknown", false, true, false, "skip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{
				extrasTestLine(1, "第1章 绪论............1", "SongtiSC-Bold", 12, LEFT, 505, 100, true),
				extrasTestLine(1, "1.1 第一节............1", "SongtiSC-Light", 12, LEFT+12, 505, 118, false),
			}}
			if tc.roman {
				p.Lines = append(p.Lines, extrasTestLine(1, "摘要............I", "Songti", 12, LEFT, 505, 82, false))
			}
			d := &Layout{Pages: []*Page{p}, TocPages: []*Page{p}, Toc: 1, End: 2}
			if tc.body {
				d.Body = 2
			}
			r := &Report{D: d}
			pages := r.New("toc_pages", "目录与起始页", "7", "")
			if tc.matched {
				pages.Add("pass", 1, "matched")
			}
			extrasContents(r)
			if got := extrasTestCheck(t, r, "toc_front_entries").Status; got != tc.want {
				t.Fatalf("front entries: %s, want %s", got, tc.want)
			}
		})
	}
}

func TestStructureHeadingAliasesAndRomanTOCEntry(t *testing.T) {
	for _, name := range []string{"攻读学位期间取得的学术成果", "在学期间完成的相关学术成果"} {
		if structureHeadingKey(name) != structureHeadingKey("攻读学位期间取得的学位论文相关成果") {
			t.Fatalf("unrecognized title %s", name)
		}
	}
	toc := &Page{N: 1, W: 595, H: 842, Lines: []*Line{
		extrasTestLine(1, "摘要..........I", "Songti", 12, 90, 505, 100, false),
		extrasTestLine(1, "第1章 绪论..........1", "Songti-Bold", 12, 90, 505, 118, true),
	}}
	title := extrasTestLine(2, "第1章 绪论", "Heiti", 16, 140, 420, 100, true)
	body := &Page{N: 2, W: 595, H: 842, Tag: "1", Lines: []*Line{title}}
	r := &Report{D: &Layout{Pages: []*Page{toc, body}, TocPages: []*Page{toc}, Titles: map[int]*Line{2: title}, Toc: 1, Body: 2, End: 3}}
	checkTOC(r)
	c := extrasTestCheck(t, r, "toc_pages")
	if c.Status != "pass" {
		t.Fatalf("Roman entry polluted the next title: %+v", c)
	}
	if len(c.Observations) == 0 || !strings.Contains(c.Observations[0].Detail, "第1章") {
		t.Fatalf("wrong matched entry: %+v", c)
	}
}
