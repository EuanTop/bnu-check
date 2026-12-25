package main

import (
	"fmt"
	"golang.org/x/text/unicode/norm"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func compact(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, norm.NFKC.String(s))
}

func cut(s string, n int) string {
	for i := range s {
		if n <= 0 {
			return s[:i]
		}
		n--
	}
	return s
}
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	values = append([]float64(nil), values...)
	sort.Float64s(values)
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}

var footerNumber = regexp.MustCompile("^([0-9]{1,5}|[IVXLCDM]{1,12}|[ivxlcdm]{1,12})$")
var tableCaption = regexp.MustCompile("^(续)?表[A-Z]?[0-9]")

func lineOf(n int, band []Span) *Line {
	sort.SliceStable(band, func(i, j int) bool { return band[i].X < band[j].X })
	line := &Line{Page: n, X: band[0].X}
	var b strings.Builder
	var ys, sizes []float64
	// Use character-weighted baselines to avoid shifting a line when it has inline math.
	for _, s := range band {
		line.End = max(line.End, s.End)
		if len(line.Spans) > 0 {
			prev := &line.Spans[len(line.Spans)-1]
			if s.X-prev.End > max(1.5, s.Size*.25) {
				b.WriteByte(' ')
			}
			if math.Abs(s.Y-prev.Y) < .2 && math.Abs(s.Size-prev.Size) < .05 && s.Font == prev.Font && s.Bold == prev.Bold && s.X-prev.End <= s.Size*.25 && len(prev.Text) < 384 {
				prev.End = max(prev.End, s.End)
				prev.Text += s.Text
			} else {
				line.Spans = append(line.Spans, s)
			}
		} else {
			line.Spans = append(line.Spans, s)
		}
		b.WriteString(s.Text)
		if strings.TrimSpace(s.Text) != "" {
			ys = append(ys, s.Y)
			sizes = append(sizes, s.Size)
		}
	}
	line.Y = median(ys)
	line.Size = math.Round(median(sizes)*100) / 100
	line.Text = strings.TrimSpace(b.String())
	line.Key = compact(line.Text)
	return line
}

// Isolated raised/lowered glyphs in large titles (for example the TeX logo)
// still belong to the title when they sit inside its horizontal extent.
func joinTitleBands(bands [][]Span) {
	for i, small := range bands {
		if len(small) < 1 || len(small) > 3 {
			continue
		}
		for j := max(0, i-2); j < min(len(bands), i+3); j++ {
			large := bands[j]
			if len(large) < 4 {
				continue
			}
			var sizes []float64
			for _, s := range large {
				sizes = append(sizes, s.Size)
			}
			size := median(sizes)
			if size < 11 || math.Abs(small[0].Y-large[0].Y) > size*.42 {
				continue
			}
			x, end := large[0].X, large[0].End
			for _, s := range large {
				x = min(x, s.X)
				end = max(end, s.End)
			}
			inside := true
			for _, s := range small {
				if s.X < x-2 || s.End > end+2 {
					inside = false
					break
				}
			}
			if inside {
				bands[j] = append(large, small...)
				bands[i] = nil
				break
			}
		}
	}
}

// Only join adjacent runs in the footer. Clipped text from figures can share
// a baseline with the page number even when the runs are far apart.
func pageNumber(p *Page, l *Line) {
	accept := func(v *Line) {
		if footerNumber.MatchString(v.Key) && (p.Number == nil || math.Abs(v.Mid()-p.W/2) < math.Abs(p.Number.Mid()-p.W/2)) {
			p.Number = v
			p.Tag = v.Key
		}
	}
	start := 0
	for i := 1; i <= len(l.Spans); i++ {
		if i < len(l.Spans) && l.Spans[i].X-l.Spans[i-1].End <= max(l.Size*2, 16) {
			continue
		}
		if start == 0 && i == len(l.Spans) {
			accept(l)
			return
		}
		accept(lineOf(p.N, append([]Span(nil), l.Spans[start:i]...)))
		start = i
	}
}

func groupLines(p *Page, spans []Span) {
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].Y < spans[j].Y })
	var head, body strings.Builder
	var bands [][]Span
	for len(spans) > 0 {
		k := 1
		for k < len(spans) && spans[k].Y-spans[0].Y <= 1.6 {
			k++
		}
		bands = append(bands, spans[:k:k])
		spans = spans[k:]
	}
	joinTitleBands(bands)
	for _, band := range bands {
		if len(band) == 0 {
			continue
		}
		l := lineOf(p.N, band)
		if l.Key == "" {
			continue
		}
		switch {
		case l.Y < TOP-6:
			p.Head = append(p.Head, l)
			head.WriteString(l.Key)
		case l.Y > p.H-TOP+3:
			p.Foot = append(p.Foot, l)
			pageNumber(p, l)
		default:
			p.Lines = append(p.Lines, l)
			body.WriteString(l.Key)
		}
	}
	p.Header = head.String()
	p.Text = body.String()
	p.Scan = p.Text == "" || float64(strings.Count(p.Text, "\uFFFD")) > .15*float64(utf8.RuneCountInString(p.Text))
}
func isHeading(l *Line) bool {
	return l.Size >= 13 && l.Y < 205 && utf8.RuneCountInString(l.Key) < 85 && !entry.MatchString(l.Key) && (chapter.MatchString(l.Key) || titlePattern.MatchString(l.Key))
}

func canonicalEndHeading(name string) string {
	switch name {
	case "攻读学位期间取得的学术成果", "在学期间完成的相关学术成果":
		return achievementsAnchor
	default:
		return name
	}
}

// A chapter title can wrap while its running header and TOC keep the full
// title. Join only neighbouring, similarly sized centred title lines; the
// original page lines remain unchanged for typography checks and preview.
func headingWithContinuation(p *Page, index int) *Line {
	first := p.Lines[index]
	mayWrap := chapter.MatchString(first.Key)
	if !mayWrap && utf8.RuneCountInString(first.Key) >= 4 {
		for _, name := range []string{achievementsAnchor, "攻读学位期间取得的学术成果", "在学期间完成的相关学术成果"} {
			if strings.HasPrefix(name, first.Key) && first.Key != name {
				mayWrap = true
				break
			}
		}
	}
	if !mayWrap || first.Size < 13 || first.Y >= 205 || math.Abs(first.Mid()-p.W/2) > p.W*.12 {
		return first
	}
	joined := *first
	joined.Spans = append([]Span(nil), first.Spans...)
	previous := first
	for j := index + 1; j < len(p.Lines) && j <= index+2; j++ {
		next := p.Lines[j]
		gap := next.Y - previous.Y
		if gap < first.Size*.75 || gap > first.Size*2.3 || math.Abs(next.Size-first.Size) > 1.5 ||
			math.Abs(next.Mid()-p.W/2) > p.W*.12 || chapter.MatchString(next.Key) ||
			level(next) >= 0 || endHeading.MatchString(next.Key) || entry.MatchString(next.Key) || next.Key == "" {
			break
		}
		joined.Text += " " + next.Text
		joined.Key += next.Key
		joined.X = math.Min(joined.X, next.X)
		joined.End = math.Max(joined.End, next.End)
		joined.Spans = append(joined.Spans, next.Spans...)
		previous = next
	}
	return &joined
}

func assemble(pages []*Page, bodyStart int) (*Layout, error) {
	if len(pages) == 0 {
		return nil, fmt.Errorf("PDF 没有可读取的页面")
	}
	d := &Layout{Pages: pages, End: len(pages) + 1, Anchors: map[string]int{}, Titles: map[int]*Line{}}
	if bodyStart < 0 || bodyStart >= d.End {
		return nil, fmt.Errorf("正文首页应为 1 到 %d 之间的 PDF 页序", len(pages))
	}
	mark := func(name string, n int) {
		if d.Anchors[name] == 0 {
			d.Anchors[name] = n
		}
	}
	var candidates []int
	for _, p := range pages {
		if p.Scan {
			continue
		}
		for index, l := range p.Lines[:min(9, len(p.Lines))] {
			if l.Size >= 11 && l.Y < 390 {
				for _, name := range frontNames {
					if strings.EqualFold(l.Key, name) {
						mark(name, p.N)
					}
				}
			}
			heading := headingWithContinuation(p, index)
			if isHeading(heading) {
				if chapter.MatchString(heading.Key) || heading.Key == "绪论" || heading.Key == "引言" {
					candidates = append(candidates, p.N)
				}
				if d.Titles[p.N] == nil {
					d.Titles[p.N] = heading
				}
				if k := endHeading.FindString(heading.Key); k != "" {
					mark(canonicalEndHeading(k), p.N)
				}
			}
		}
		if strings.Contains(p.Text, "原创性声明") || strings.Contains(p.Text, "学位论文使用授权书") {
			mark("声明", p.N)
		}
	}
	d.Zh = d.Anchors["摘要"]
	d.En = d.Anchors["ABSTRACT"]
	d.Toc = d.Anchors["目录"]
	d.Refs = d.Anchors["参考文献"]
	cutoff := 0
	for _, name := range frontNames {
		cutoff = max(cutoff, d.Anchors[name])
	}
	for _, p := range pages {
		if p.Tag == "1" && !p.Scan {
			candidates = append(candidates, p.N)
		}
	}
	d.Body = bodyStart
	if d.Body == 0 {
		for _, i := range candidates {
			if i > cutoff && (d.Body == 0 || i < d.Body) {
				d.Body = i
			}
		}
	}
	d.After = d.End
	for n, l := range d.Titles {
		if n >= d.Body && endHeading.MatchString(l.Key) {
			d.After = min(d.After, n)
		}
	}
	for _, n := range []int{d.Zh, d.En, d.Toc} {
		if n != 0 {
			d.Front = n
			break
		}
	}
	d.BodyPages = d.Between(d.Body, d.After)
	d.RefPages = d.Between(d.Refs, d.NextSection(d.Refs))
	d.TocPages = d.Between(d.Toc, d.NextSection(d.Toc))
	return d, nil
}
