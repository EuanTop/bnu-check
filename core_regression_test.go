package main

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func coreLine(page int, y, size float64, text string) *Line {
	span := Span{Text: text, Font: "SimSun", Size: size, X: 100, End: 450, Y: y}
	return &Line{Page: page, Text: text, Key: compact(text), Size: size, X: 100, End: 450, Y: y, Spans: []Span{span}}
}
func corePage(gaps []float64) *Page {
	p := &Page{N: 1, W: 595, H: 842}
	y := 145.0
	for i := 0; i <= len(gaps); i++ {
		p.Lines = append(p.Lines, coreLine(1, y, 12, "这是足够长的正文行用于核查排版和连续行距"))
		if i < len(gaps) {
			y += gaps[i]
		}
	}
	return p
}
func coreCheck(report *Report, code string) *Check {
	for _, c := range report.Checks {
		if c.Code == code {
			return c
		}
	}
	return nil
}

func TestCoreSpacingEvidence(t *testing.T) {
	cases := []struct {
		name string
		gaps []float64
		want string
	}{
		{"normal", []float64{20, 20, 20, 20, 20, 20, 20}, "pass"},
		{"wide", []float64{36, 36, 36, 36, 36, 36, 36}, "fail"},
		{"tight", []float64{8, 8, 8, 8, 8, 8, 8}, "fail"},
		{"mixed blank lines", []float64{20, 40, 20, 40, 20, 40, 20}, "review"},
		{"occasional 30pt", []float64{20, 30, 20, 30, 20, 30, 20}, "review"},
		{"mostly 30pt", []float64{30, 20, 30, 20, 30, 20, 30}, "fail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := corePage(tc.gaps)
			rows := prose(p)
			if len(rows) != len(p.Lines) {
				t.Fatalf("lost body lines: got %d want %d", len(rows), len(p.Lines))
			}
			c := &Check{Code: "body_leading", Status: "skip"}
			leading(c, rows, 20, p)
			if c.Status != tc.want {
				t.Fatalf("got %s, want %s; observations=%+v", c.Status, tc.want, c.Observations)
			}
		})
	}
}

func TestCoreSpacingDoesNotTreatImageGapAsParagraphSpacing(t *testing.T) {
	p := corePage([]float64{20, 40, 20, 20})
	p.Images = [][4]float64{{100, 170, 450, 195}}
	rows := prose(p)
	c := &Check{Code: "body_leading", Status: "skip"}
	leading(c, rows, 20, p)
	if c.Status != "pass" {
		t.Fatalf("image in the gap is not a paragraph-spacing error: %+v", c)
	}
}

func TestCoreFootnoteAndFigureTextDoNotBecomeBody(t *testing.T) {
	p := corePage([]float64{20, 20})
	p.Rules = [][4]float64{{90, 750, 180, 750}}
	p.Lines = append(p.Lines, coreLine(1, 760, 9, "①这是脚注内容而非正文不应计入正文字号"), coreLine(1, 772, 9, "脚注的续行也不应当被当作正文内容"))
	rows := prose(p)
	if len(rows) != 3 {
		t.Fatalf("footnote leaked into body: %+v", rows)
	}
	p2 := corePage([]float64{20, 20})
	p2.Lines = append(p2.Lines,
		coreLine(1, 300, 10.5, "图中的补充说明文字在题名之前跨成两行"), coreLine(1, 313.5, 10.5, "这一行也是图中的补充说明内容"), coreLine(1, 345, 10.5, "图1 图题"))
	rows = prose(p2)
	if len(rows) != 3 {
		t.Fatalf("figure description leaked into body: %+v", rows)
	}
	// A small but otherwise ordinary paragraph must remain measurable.
	bad := corePage([]float64{20, 20, 20})
	for _, l := range bad.Lines {
		l.Size = 10.5
		l.Spans[0].Size = 10.5
	}
	if got := len(prose(bad)); got != 4 {
		t.Fatalf("discarded actual small body text: %d", got)
	}
}

func TestCoreVerticalReportsMeasuredScope(t *testing.T) {
	p := corePage([]float64{20, 20, 20})
	r := &Report{D: &Layout{Pages: []*Page{p}, BodyPages: []*Page{p}, Body: 1, End: 2}}
	bodyStyles(r)
	c := coreCheck(r, "vertical")
	if c == nil || c.Status != "pass" || c.Samples != 4 || !strings.Contains(c.Observations[0].Detail, "不能证明") {
		t.Fatalf("measured vertical scope: %+v", c)
	}
}

func TestCoreFontAliasesAndCertainSize(t *testing.T) {
	for _, tc := range []struct {
		font, family string
		want         bool
	}{
		{"NotoSerifCJKsc-Regular", "宋体", true}, {"SourceHanSerifSC", "宋体", true}, {"FZSSJW", "宋体", true},
		{"NotoSansCJKsc-Regular", "黑体", true}, {"SourceHanSansSC", "黑体", true}, {"FZHTJW", "黑体", true},
		{"NotoSansCJKsc-Regular", "宋体", false}, {"NotoSerifCJKsc-Regular", "黑体", false},
	} {
		if got := hasFamily(tc.font, tc.family); got != tc.want {
			t.Errorf("hasFamily(%s,%s)=%v", tc.font, tc.family, got)
		}
	}
	p := &Page{N: 1, W: 595, H: 842}
	l := coreLine(1, 100, 14, "明确识别的标题内容")
	l.X = 200
	l.End = 395
	l.Spans[0].Font = "SimHei"
	c := &Check{Status: "skip"}
	lineStyle(c, p, l, 16, "黑体", "center")
	if c.Status != "fail" {
		t.Fatalf("clearly wrong size should fail: %+v", c)
	}
	l.Size = 16
	l.Spans[0].Size = 16
	l.Spans[0].Font = "UnknownFont"
	c = &Check{Status: "skip"}
	lineStyle(c, p, l, 16, "黑体", "center")
	if c.Status != "review" {
		t.Fatalf("unknown font should be reviewed: %+v", c)
	}
}

func TestCoreCoverTitleWholeMatch(t *testing.T) {
	p := &Page{Lines: []*Line{coreLine(1, 100, 22, "北京师范大学"), coreLine(1, 140, 18, "研究生学位论文"), coreLine(1, 180, 18, "北京师范大学论文样例")}}
	got := coverTitleLines(p, compact("北京师范大学论文样例"))
	if len(got) != 1 || got[0] != p.Lines[2] {
		t.Fatalf("school name mistaken for title: %+v", got)
	}
}

func TestCoreRaisedGlyphsAndTOCSuperscript(t *testing.T) {
	p := &Page{N: 1, W: 595, H: 842}
	var spans []Span
	for i, ch := range []rune("北京论文LTX") {
		x := []float64{100, 110, 120, 130, 140, 160, 180}[i]
		spans = append(spans, Span{Text: string(ch), Font: "SimHei", Size: 18, X: x, End: x + 10, Y: 414.9})
	}
	spans = append(spans, Span{Text: "A", Font: "Times", Size: 15, X: 150, End: 160, Y: 413.1}, Span{Text: "E", Font: "Times", Size: 18, X: 170, End: 180, Y: 419})
	groupLines(p, spans)
	if len(p.Lines) != 1 || !strings.Contains(p.Lines[0].Key, "LATEX") {
		t.Fatalf("cover logo split: %+v", p.Lines)
	}
	p = &Page{N: 1, W: 595, H: 842}
	spans = nil
	for i, ch := range []rune("2.5题目=公式内容......7") {
		spans = append(spans, Span{Text: string(ch), Font: "SimSun", Size: 12, X: 100 + float64(i)*8, End: 108 + float64(i)*8, Y: 484.3})
	}
	spans = append(spans, Span{Text: "2", Font: "Math", Size: 9, X: 170, End: 175, Y: 479.5})
	groupLines(p, spans)
	if len(p.Lines) != 1 || !strings.Contains(p.Lines[0].Key, "2") {
		t.Fatalf("TOC superscript split into a line: %+v", p.Lines)
	}
}

func TestCoreAchievementAliasesAndWrappedChapter(t *testing.T) {
	chapter := coreLine(1, 100, 16, "第1章阅读习惯")
	chapter.X = 200
	chapter.End = 395
	next := coreLine(1, 120, 16, "与学习方式的关系")
	next.X = 200
	next.End = 395
	p1 := &Page{N: 1, W: 595, H: 842, Lines: []*Line{chapter, next, coreLine(1, 160, 12, "正文样本内容")}}
	for _, name := range []string{"攻读学位期间取得的学术成果", "在学期间完成的相关学术成果", achievementsAnchor} {
		l := coreLine(2, 100, 16, name)
		l.X = 200
		l.End = 395
		p2 := &Page{N: 2, W: 595, H: 842, Lines: []*Line{l}}
		d, err := assemble([]*Page{p1, p2}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if d.Titles[1] == nil || d.Titles[1].Key != compact("第1章阅读习惯与学习方式的关系") {
			t.Fatalf("wrapped chapter lost text: %+v", d.Titles[1])
		}
		if d.Anchors[achievementsAnchor] != 2 || d.Titles[2].Key != compact(name) {
			t.Fatalf("achievement alias lost: %+v", d)
		}
	}
}

// A tiny PDF with plain text, synthetic bold text, an outline in another
// colour, a short rule and an image. It uses only PDF primitives and a built-in font.
func coreGraphicsPDF(t *testing.T) string {
	t.Helper()
	stream := "q 0 0 0 rg 0 0 0 RG BT /F1 16 Tf 1 0 0 1 100 700 Tm 0 Tr (Plain text) Tj ET Q\n" +
		"q 0 0 0 rg 0 0 0 RG .48 w BT /F1 16 Tf 1 0 0 1 100 650 Tm 2 Tr (Synthetic bold) Tj ET Q\n" +
		"q 0 0 0 rg 1 0 0 RG .48 w BT /F1 16 Tf 1 0 0 1 100 600 Tm 2 Tr (Colour outline) Tj ET Q\n" +
		"q 0 0 0 RG .5 w 90 120 m 200 120 l S Q\nq 100 0 0 50 200 400 cm /Im1 Do Q\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> /XObject << /Im1 6 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
		"<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length 3 >>\nstream\n\x00\x00\x00\nendstream",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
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
	p := filepath.Join(t.TempDir(), "graphics.pdf")
	if err := os.WriteFile(p, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCorePDFSyntheticBoldAndPageGraphics(t *testing.T) {
	d, err := openPDF(context.Background(), coreGraphicsPDF(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	p, err := d.read(1)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, l := range p.Lines {
		for _, s := range l.Spans {
			if strings.Contains(s.Text, "Plain") {
				found["plain"] = s.Bold
			}
			if strings.Contains(s.Text, "Synthetic") {
				found["synthetic"] = s.Bold
			}
			if strings.Contains(s.Text, "Colour") {
				found["colour"] = s.Bold
			}
		}
	}
	if len(found) != 3 || found["plain"] || !found["synthetic"] || found["colour"] {
		t.Fatalf("bold attribution: %+v, lines=%+v", found, p.Lines)
	}
	if len(p.Rules) == 0 || len(p.Images) != 1 {
		t.Fatalf("missing page graphics: rules=%+v images=%+v", p.Rules, p.Images)
	}
	r := p.Rules[0]
	if r[0] < 89 || r[2] > 201 || r[1] < 721 || r[3] > 723 {
		t.Fatalf("rule coordinates: %+v", r)
	}
	im := p.Images[0]
	if im[0] < 199 || im[2] > 301 || im[1] < 391 || im[3] > 443 {
		t.Fatalf("image coordinates: %+v", im)
	}
}

func coreFormsPDF(t *testing.T) string {
	t.Helper()
	form := func(bbox, resources, content string) string {
		return fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [%s] /Resources %s /Length %d >>\nstream\n%sendstream", bbox, resources, len(content), content)
	}
	content := "q 1 0 0 1 100 600 cm /Figure Do Q\n" +
		"q 1 0 0 1 300 600 cm /Nested Do Q\n" +
		"q 1 0 0 1 100 400 cm /Empty Do Q\n" +
		"q 1 0 0 1 300 400 cm /White Do Q\n" +
		"q 1 0 0 1 100 300 cm /Decoration Do Q\n" +
		"q 1 0 0 1 300 300 cm /TextOnly Do Q\n/WholePage Do\n"
	content += "q 1 0 0 1 100 200 cm /Dense Do Q\n"
	dense := strings.Repeat("BT /F1 1 Tf 1 0 0 1 1 1 Tm (t) Tj ET\n", 300) +
		strings.Repeat("0 g 0 0 60 60 re f\n", 8)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Figure 5 0 R /Nested 6 0 R /Empty 8 0 R /White 9 0 R /Decoration 10 0 R /TextOnly 11 0 R /WholePage 12 0 R /Dense 14 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		form("0 0 160 80", "<< >>", "0 g 0 0 60 60 re f 100 0 60 60 re f\n"),
		form("0 0 160 80", "<< /XObject << /Inner 7 0 R >> >>", "/Inner Do\n"),
		form("0 0 160 80", "<< >>", "0 g 0 0 60 60 re f 100 0 60 60 re f\n"),
		form("0 0 160 80", "<< >>", "\n"),
		form("0 0 160 80", "<< >>", "1 g 0 0 60 60 re f 100 0 60 60 re f\n"),
		form("0 0 160 80", "<< >>", "0 g 0 0 160 80 re f\n"),
		form("0 0 160 80", "<< /Font << /F1 13 0 R >> >>", "BT /F1 12 Tf 1 0 0 1 0 40 Tm (Only text) Tj ET\n"),
		form("0 0 595 842", "<< >>", "0 g 0 0 60 60 re f 535 782 60 60 re f\n"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		form("0 0 160 80", "<< /Font << /F1 13 0 R >> >>", dense),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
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
	path := filepath.Join(t.TempDir(), "forms.pdf")
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCorePDFFormFigureEvidence(t *testing.T) {
	d, err := openPDF(context.Background(), coreFormsPDF(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	p, err := d.read(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Forms) != 3 {
		t.Fatalf("want vector, nested and text-heavy figures only; got %+v", p.Forms)
	}
	for i, x := range []float64{100, 300} {
		box := p.Forms[i]
		if math.Abs(box[0]-x) > 1 || math.Abs(box[2]-(x+160)) > 1 || box[1] < 161 || box[3] > 243 {
			t.Fatalf("form coordinates: %+v", box)
		}
	}
	if len(p.Images) != 0 || p.Scan {
		t.Fatalf("forms must not be interpreted as raster scans: images=%+v scan=%v", p.Images, p.Scan)
	}
}

// A directly drawn vector above a caption and a separate bitmap below it.
// The vector is not a Form XObject, so missing Form extraction cannot prove
// that the caption belongs to the lower bitmap.
func coreDirectVectorAndBitmapPDF(t *testing.T) string {
	t.Helper()
	stream := "q 0 g 100 650 90 45 re f 280 650 90 45 re f Q\n" +
		"q 395 0 0 130 100 452 cm /Im1 Do Q\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
		"<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length 3 >>\nstream\n\x00\x00\x00\nendstream",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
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
	path := filepath.Join(t.TempDir(), "direct-vector.pdf")
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCoreDirectVectorMakesBitmapCaptionAmbiguous(t *testing.T) {
	d, err := openPDF(context.Background(), coreDirectVectorAndBitmapPDF(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	p, err := d.read(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Graphics) != 2 || len(p.Images) != 1 || len(p.Forms) != 0 || p.ObjectsIncomplete {
		t.Fatalf("page object evidence: graphics=%+v images=%+v forms=%+v incomplete=%v", p.Graphics, p.Images, p.Forms, p.ObjectsIncomplete)
	}
	caption := coreLine(1, 240, 10.5, "图1 图题示例")
	caption.X, caption.End = 200, 395
	p.Lines = []*Line{caption}
	if extrasBitmapBelowUnambiguous(p, caption, 1) {
		t.Fatal("a vector drawn above the caption must prevent a definite failure")
	}
	p.Graphics = nil
	if !extrasBitmapBelowUnambiguous(p, caption, 1) {
		t.Fatal("a lone bitmap below the caption should remain a definite failure")
	}
	p.ObjectsIncomplete = true
	if extrasBitmapBelowUnambiguous(p, caption, 1) {
		t.Fatal("incomplete object extraction must prevent a definite failure")
	}
	p.ObjectsIncomplete = false
	p.Graphics = [][4]float64{{90, 40, 500, 40}}
	if !extrasBitmapBelowUnambiguous(p, caption, 1) {
		t.Fatal("a header rule above the body should not disable the lone-bitmap check")
	}
}

func TestCoreRepeatedCaptionSizeNeedsConsistentEvidence(t *testing.T) {
	for _, kind := range []struct{ text, code string }{{"图", "figure"}, {"表", "table"}} {
		for _, tc := range []struct {
			name  string
			sizes []float64
			prose bool
			want  string
		}{
			{"conforming", []float64{10.5, 10.5, 10.5}, false, "pass"},
			{"isolated difference", []float64{10.5, 11, 10.5}, false, "review"},
			{"repeated difference", []float64{11, 11, 11}, false, "fail"},
			{"different sizes", []float64{10.9, 11, 11.1}, false, "review"},
			{"prose mentions", []float64{11, 11, 11}, true, "review"},
		} {
			t.Run(kind.text+"/"+tc.name, func(t *testing.T) {
				p := &Page{N: 1, W: 595, H: 842}
				for i, size := range tc.sizes {
					text := fmt.Sprintf("%s%d 标准示例题目", kind.text, i+1)
					if tc.prose {
						text = fmt.Sprintf("%s%d 所示的正文说明", kind.text, i+1)
					}
					l := coreLine(1, 150+float64(i)*30, size, text)
					l.X, l.End = 200, 395
					p.Lines = append(p.Lines, l)
				}
				r := &Report{D: &Layout{Pages: []*Page{p}, Body: 1, End: 2, After: 2}}
				styleCaptions(r, kind.text, kind.code)
				if got := r.Checks[0].Status; got != tc.want {
					t.Fatalf("caption size got %s, want %s: %+v", got, tc.want, r.Checks[0].Observations)
				}
			})
		}
	}
}

func TestCoreRepeatedWrongBodyFontsAndIsolatedExceptions(t *testing.T) {
	t.Run("chinese repeated", func(t *testing.T) {
		p := corePage([]float64{20, 20, 20, 20})
		for _, l := range p.Lines {
			l.Spans[0].Font = "SimHei"
		}
		c := &Check{Status: "skip"}
		styleBodyFonts(c, p.Lines, styleHanRun, "宋体")
		if c.Status != "fail" {
			t.Fatalf("dominant wrong Chinese font: %+v", c)
		}
	})
	t.Run("english repeated", func(t *testing.T) {
		p := corePage([]float64{20, 20, 20, 20})
		for _, l := range p.Lines {
			l.Text = "A sufficiently long English paragraph line for testing"
			l.Key = compact(l.Text)
			l.Spans[0].Text = l.Text
			l.Spans[0].Font = "ArialMT"
		}
		c := &Check{Status: "skip"}
		styleBodyFonts(c, p.Lines, styleLatinRun, "Times New Roman")
		if c.Status != "fail" {
			t.Fatalf("dominant wrong English font: %+v", c)
		}
	})
	t.Run("isolated exception", func(t *testing.T) {
		p := corePage([]float64{20, 20, 20, 20})
		p.Lines[0].Spans[0].Font = "SimHei"
		c := &Check{Status: "skip"}
		styleBodyFonts(c, p.Lines, styleHanRun, "宋体")
		if c.Status != "review" {
			t.Fatalf("single mixed-font sample should remain review: %+v", c)
		}
	})
}

func TestCoreRepeatedMissingIndentVersusIsolated(t *testing.T) {
	for _, tc := range []struct {
		name string
		miss []bool
		want string
	}{
		{"repeated", []bool{true, true, true, true}, "fail"},
		{"isolated", []bool{true, false, false, false}, "review"},
		{"normal", []bool{false, false, false, false}, "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Page{N: 1, W: 595, H: 842}
			y := 100.0
			for _, missing := range tc.miss {
				a := coreLine(1, y, 12, "这是一个段落结束的短行。")
				a.X = LEFT
				a.End = LEFT + 160
				a.Spans[0].X = a.X
				a.Spans[0].End = a.End
				b := coreLine(1, y+20, 12, "这是下一段足够长的首行用于检测段首缩进")
				b.X = LEFT + 24
				if missing {
					b.X = LEFT
				}
				b.End = b.X + 350
				b.Spans[0].X = b.X
				b.Spans[0].End = b.End
				p.Lines = append(p.Lines, a, b)
				y += 40
			}
			r := &Report{D: &Layout{Pages: []*Page{p}, BodyPages: []*Page{p}, Body: 1, End: 2}}
			bodyStyles(r)
			c := coreCheck(r, "indent")
			if c == nil || c.Status != tc.want {
				t.Fatalf("indent result %+v, want %s", c, tc.want)
			}
		})
	}
}

func TestCoreAbstractRepeatedWrongSizeVersusIsolated(t *testing.T) {
	for _, tc := range []struct {
		name  string
		sizes []float64
		want  string
	}{
		{"repeated", []float64{18, 18, 18, 18}, "fail"},
		{"isolated", []float64{18, 12, 12, 12}, "review"},
		{"normal", []float64{12, 12, 12, 12}, "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			heading := coreLine(1, 90, 15, "摘要")
			heading.X = 280
			heading.End = 315
			heading.Spans[0].Font = "SimHei"
			p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{heading}}
			for i, size := range tc.sizes {
				p.Lines = append(p.Lines, coreLine(1, 145+float64(i)*20, size, "这是摘要正文内容需要检测连续的字号是否符合要求"))
			}
			p.Lines = append(p.Lines, coreLine(1, 250, 12, "关键词：学习，阅读，方法"))
			d := &Layout{Pages: []*Page{p}, End: 2, Zh: 1, Anchors: map[string]int{"摘要": 1}}
			r := &Report{D: d}
			abstracts(r)
			c := coreCheck(r, "abstract_zh")
			if c == nil || c.Status != tc.want {
				t.Fatalf("abstract size result %+v, want %s", c, tc.want)
			}
		})
	}
}

func TestCoreKnownWrongHeadingDigitsAndChapterStart(t *testing.T) {
	p := &Page{N: 1, W: 595, H: 842}
	previous := coreLine(1, 80, 12, "上一章节仍有一整行明显的正文内容需要另起页")
	heading := coreLine(1, 120, 16, "第1章绪论")
	heading.X = 200
	heading.End = 395
	heading.Spans = []Span{{Text: "第", Font: "SimHei", Size: 16, Bold: true}, {Text: "1", Font: "ArialMT", Size: 16, Bold: true}, {Text: "章绪论", Font: "SimHei", Size: 16, Bold: true}}
	p.Lines = []*Line{previous, heading}
	levels := []*Check{{Status: "skip"}, {Status: "skip"}, {Status: "skip"}, {Status: "skip"}}
	digits, gap := &Check{Status: "skip"}, &Check{Status: "skip"}
	styleHeadings(p, levels, digits, gap)
	if levels[0].Status != "fail" || digits.Status != "fail" {
		t.Fatalf("chapter=%+v digits=%+v", levels[0], digits)
	}
}

func TestCoreWrappedChapterDoesNotSwallowNextSection(t *testing.T) {
	chapter := coreLine(1, 100, 16, "第1章绪论")
	chapter.X = 200
	chapter.End = 395
	section := coreLine(1, 120, 15, "1.1研究问题")
	section.X = 200
	section.End = 395
	p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{chapter, section}}
	d, err := assemble([]*Page{p}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Titles[1] == nil || d.Titles[1].Key != chapter.Key {
		t.Fatalf("next section was joined to chapter: %+v", d.Titles[1])
	}
}

func TestCoreAbstractShortLineDoesNotCreateFalseGap(t *testing.T) {
	heading := coreLine(1, 90, 15, "摘要")
	heading.X = 280
	heading.End = 315
	heading.Spans[0].Font = "SimHei"
	a := coreLine(1, 145, 12, "摘要正文第一行内容足够长用于检测行距")
	short := coreLine(1, 165, 12, "结论。")
	short.End = short.X + 36
	short.Spans[0].End = short.End
	b := coreLine(1, 185, 12, "摘要正文下一段继续讨论相关研究内容")
	c := coreLine(1, 205, 12, "摘要正文末行仍有足够长的内容")
	keys := coreLine(1, 245, 12, "关键词：学习，阅读，方法")
	p := &Page{N: 1, W: 595, H: 842, Lines: []*Line{heading, a, short, b, c, keys}}
	d := &Layout{Pages: []*Page{p}, End: 2, Zh: 1, Anchors: map[string]int{"摘要": 1}}
	r := &Report{D: d}
	abstracts(r)
	check := coreCheck(r, "leading_zh")
	if check == nil || check.Status != "pass" {
		t.Fatalf("short line created a false 40pt gap: %+v", check)
	}
	// If the short line is truly absent, retain the 40pt gap as review.
	p.Lines = []*Line{heading, a, b, c, keys}
	r = &Report{D: d}
	abstracts(r)
	check = coreCheck(r, "leading_zh")
	if check == nil || check.Status != "review" {
		t.Fatalf("genuine 40pt gap was ignored: %+v", check)
	}
}

func TestCoreSpacingUsesTheMatchingPageWhenCheckingGaps(t *testing.T) {
	a := coreLine(2, 145, 12, "这是可识别的摘要正文内容第一行")
	short := coreLine(2, 165, 12, "短行。")
	b := coreLine(2, 185, 12, "这是可识别的摘要正文内容下一行")
	c := coreLine(2, 205, 12, "这是可识别的摘要正文内容最后一行")
	p1 := &Page{N: 1, W: 595, H: 842}
	p2 := &Page{N: 2, W: 595, H: 842, Lines: []*Line{a, short, b, c}}
	check := &Check{Code: "leading_zh", Status: "skip"}
	leading(check, []*Line{a, b, c}, 20, p1, p2)
	if check.Status != "pass" {
		t.Fatalf("short line on the second page was ignored: %+v", check)
	}
}
