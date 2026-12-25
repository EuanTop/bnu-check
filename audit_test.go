package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func qaDir(t *testing.T) string { return t.TempDir() }

func TestCompactNormalizesCompatibilityAndWhitespace(t *testing.T) {
	cases := map[string]string{
		"  摘　要 \n":     "摘要",
		"ＡＢＣ　１：测试":     "ABC1:测试",
		"  第 １ 章　绪论\t": "第1章绪论",
		"":             "",
	}
	for in, want := range cases {
		if got := compact(in); got != want {
			t.Errorf("compact(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestLineAndLayoutRanges(t *testing.T) {
	l := &Line{X: 100, End: 140}
	if l.Width() != 40 || l.Mid() != 120 {
		t.Fatalf("width=%v midpoint=%v", l.Width(), l.Mid())
	}
	pages := []*Page{{N: 1}, {N: 2}, {N: 3}, {N: 4}, {N: 5}}
	d := &Layout{Pages: pages, End: 6, Body: 4, Anchors: map[string]int{"摘要": 2, "目录": 3, "参考文献": 5}}
	if d.Page(1) != pages[0] || d.Page(5) != pages[4] {
		t.Fatal("Page is not one based")
	}
	if x := d.Between(2, 4); len(x) != 2 || x[0].N != 2 || x[1].N != 3 {
		t.Fatalf("Between(2,4)=%v", x)
	}
	if x := d.Between(4, 0); len(x) != 2 || x[1].N != 5 {
		t.Fatalf("Between(4,0)=%v", x)
	}
	if len(d.Between(0, 4)) != 0 || len(d.Between(4, 4)) != 0 {
		t.Fatal("empty ranges must be empty")
	}
	if got := d.NextSection(2); got != 3 {
		t.Fatalf("next after abstract: %d", got)
	}
	if got := d.NextSection(3); got != 4 {
		t.Fatalf("next after TOC: %d", got)
	}
	if got := d.NextSection(5); got != 6 {
		t.Fatalf("next after refs: %d", got)
	}
}

func samplePage(n int, lines ...*Line) *Page {
	for _, l := range lines {
		l.Page = n
	}
	return &Page{N: n, W: 595, H: 842, Lines: lines}
}
func sampleLine(text string, size, y float64) *Line {
	return &Line{Text: text, Key: compact(text), Size: size, X: 100, End: 400, Y: y}
}

func TestAssembleIgnoresTableOfContentsEntry(t *testing.T) {
	pages := []*Page{
		samplePage(1, sampleLine("封面", 20, 90)),
		samplePage(2, sampleLine("摘要", 16, 90)),
		samplePage(3, sampleLine("目录", 16, 90), sampleLine("第1章 绪论...........................1", 16, 140)),
		samplePage(4, sampleLine("第1章 绪论", 16, 90)),
		samplePage(5, sampleLine("参考文献", 16, 90)),
	}
	pages[3].Tag = "1"
	pages[4].Tag = "2"
	d, err := assemble(pages, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Zh != 2 || d.Toc != 3 || d.Body != 4 || d.Refs != 5 {
		t.Fatalf("incorrect section detection: zh=%d toc=%d body=%d refs=%d", d.Zh, d.Toc, d.Body, d.Refs)
	}
	if len(d.BodyPages) != 1 || d.BodyPages[0].N != 4 {
		t.Fatalf("body pages %v", d.BodyPages)
	}
	if len(d.TocPages) != 1 || d.TocPages[0].N != 3 {
		t.Fatalf("TOC pages %v", d.TocPages)
	}
	forced, err := assemble(pages, 5)
	if err != nil || forced.Body != 5 {
		t.Fatalf("explicit body start ignored: d=%+v err=%v", forced, err)
	}
	for _, invalid := range []int{-1, 6, 100} {
		if _, err := assemble(pages, invalid); err == nil {
			t.Errorf("accepted body start %d", invalid)
		}
	}
}

func TestCheckSeveritySamplesAndLocations(t *testing.T) {
	c := &Check{Code: "test", Status: "skip"}
	c.Test(true, 2, "first pass")
	c.Test(true, 3, "another pass")
	if c.Status != "pass" || c.Samples != 2 || len(c.Observations) != 1 {
		t.Fatalf("pass samples: %+v", c)
	}
	c.Test(false, &Line{Page: 3, Y: 123.36}, "review finding", true)
	if c.Status != "review" || len(c.Observations) != 1 || c.Observations[0].Page != 3 {
		t.Fatalf("review must replace the pass sample and retain its location: %+v", c)
	}
	c.Test(false, 4, "definite failure")
	if c.Status != "fail" || len(c.Observations) != 2 {
		t.Fatalf("fail priority: %+v", c)
	}
	c.Test(true, 5, "later pass")
	c.Add("skip", nil, "not measured")
	if c.Status != "fail" || c.Samples != 3 || len(c.Observations) != 2 {
		t.Fatalf("later samples: %+v", c)
	}
}

// Generate a valid PDF from first principles: no external fonts, packages,
// binaries or fixtures. Text and geometry are independently controlled.
func makeMinimalPDF(t *testing.T, path string, width, height int) {
	t.Helper()
	stream := "BT /F1 12 Tf 80 700 Td (A visible PDF test line.) Tj ET\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>", width, height),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, object := range objects {
		offsets[i+1] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAuditEmbeddedPDFiumAndReportSave(t *testing.T) {
	dir := qaDir(t)
	path := filepath.Join(dir, "合成测试.pdf")
	makeMinimalPDF(t, path, 842, 1191)
	report, err := audit(path, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.PageCount != 1 || !report.PrintCover {
		t.Fatalf("page count/cover: %+v", report)
	}
	if len(report.Checks) != 2 {
		t.Fatalf("single cover must have only paper/text checks, got %d", len(report.Checks))
	}
	codes := map[string]string{}
	for _, check := range report.Checks {
		codes[check.Code] = check.Status
	}
	if codes["paper"] != "pass" || codes["text"] != "pass" {
		t.Fatalf("valid A3 text cover: %+v", codes)
	}
	out := filepath.Join(dir, "结果.json")
	if err := saveReport(report, out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["page_count"] != float64(1) || parsed["print_cover"] != true {
		t.Fatalf("saved report: %s", data)
	}
	if err := saveReport(report, out); err == nil {
		t.Fatal("overwrote existing report")
	}
	after, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(data, after) {
		t.Fatal("existing report changed")
	}
	if err := saveReport(report, filepath.Join(dir, "result.txt")); err == nil {
		t.Fatal("accepted non-JSON output extension")
	}
}

func TestAuditRejectsMissingCorruptAndOutOfRange(t *testing.T) {
	dir := qaDir(t)
	missing := filepath.Join(dir, "missing.pdf")
	if _, err := audit(missing, 0, false); err == nil {
		t.Fatal("accepted missing file")
	}
	corrupt := filepath.Join(dir, "corrupt.pdf")
	if err := os.WriteFile(corrupt, []byte("%PDF-1.7\ntruncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := audit(corrupt, 0, false); err == nil {
		t.Fatal("accepted corrupt PDF")
	}
	valid := filepath.Join(dir, "valid.pdf")
	makeMinimalPDF(t, valid, 595, 842)
	if _, err := audit(valid, 2, false); err == nil {
		t.Fatal("accepted body page outside document")
	}
}

func TestSaveDoesNotFollowDanglingSymlink(t *testing.T) {
	dir := qaDir(t)
	link := filepath.Join(dir, "report.json")
	target := filepath.Join(dir, "elsewhere.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := saveReport(&Report{File: "x"}, link); err == nil {
		t.Fatal("followed dangling symlink")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("created target or stat failed: %v", err)
	}
}

func TestReportJSONHasAllObservationFields(t *testing.T) {
	// Existing report consumers distinguish unlocated findings with page=null.
	b, err := json.Marshal(Observation{Detail: "全篇", Status: "review"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"page":null`) {
		t.Fatalf("unlocated observation lost page=null: %s", b)
	}
}
