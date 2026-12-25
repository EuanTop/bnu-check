package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// extras adds checks only when the page contains enough evidence to identify
// the object. Missing paths, scanned pages and ambiguous layout remain review
// or skip: a text-only PDF parser cannot infer invisible Word paragraph styles.
func extras(r *Report) {
	extrasFootnotes(r)
	extrasBackmatter(r)
	extrasCaptionChecks(r)
	extrasAbstracts(r)
	extrasContents(r)
	extrasFrontPages(r)
}

var (
	extrasCaptionPattern = regexp.MustCompile(`^(图|表)\s*[A-Z]?\s*[0-9]+(?:[.\-–][0-9]+)?`)
	extrasNumericHeading = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){1,3}`)
	extrasBibliographyID = regexp.MustCompile(`^\[[0-9]{1,4}\]`)
	extrasRomanTOC       = regexp.MustCompile(`(?i)[.·…．]{2,}[IVXLCDM]{1,12}$`)
)

func extrasHanCount(s string) int { return len(han.FindAllString(s, -1)) }

func extrasFontStatus(font, wanted string) string {
	if hasFamily(font, wanted) {
		return "pass"
	}
	if font == "" {
		return "review"
	}
	// An unfamiliar embedded font name is not proof of an incorrect family.
	if hasFamily(font, "宋体") || hasFamily(font, "黑体") || hasFamily(font, "Times New Roman") ||
		strings.Contains(strings.ToLower(font), "arial") || strings.Contains(strings.ToLower(font), "kaiti") {
		return "fail"
	}
	return "review"
}

func extrasNoteNumber(s string) int {
	for _, r := range strings.TrimSpace(s) {
		if r >= '①' && r <= '⑳' {
			return int(r-'①') + 1
		}
		return 0
	}
	return 0
}

// A footnote is identified by both a short, left-aligned horizontal rule and
// a nearby circled number below it. This avoids treating figure text as notes.
func extrasNoteArea(p *Page) (float64, []*Line, bool) {
	best, gap := -1.0, math.Inf(1)
	for _, rule := range p.Rules {
		x0, y0, x1, y1 := rule[0], rule[1], rule[2], rule[3]
		width, y := x1-x0, (y0+y1)/2
		if width < 30 || width > p.W*.48 || x0 > LEFT+35 || x1 < LEFT || y < p.H*.48 || y > p.H-TOP-8 {
			continue
		}
		for _, l := range p.Lines {
			g := l.Y - y
			if g >= 0 && g < 30 && g < gap && extrasNoteNumber(l.Text) > 0 {
				best, gap = y, g
			}
		}
	}
	if best < 0 {
		return 0, nil, false
	}
	var lines []*Line
	for _, l := range p.Lines {
		if l.Y > best && l.Y < p.H-TOP+3 && l.X >= LEFT-20 && l.X < p.W-LEFT+5 {
			lines = append(lines, l)
		}
	}
	return best, lines, true
}

// A wrapped note can end in just one character. Keep short text lines,
// but ignore a circled marker alone and isolated punctuation.
func noteText(l *Line, id int) bool {
	s := strings.TrimSpace(l.Text)
	if id > 0 {
		_, n := utf8.DecodeRuneInString(s)
		s = s[n:]
	}
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

func extrasFootnotes(r *Report) {
	style := r.New("footnote_style", "脚注字号与字体", "8", "脚注用宋体小五号（9 磅）。")
	number := r.New("footnote_number", "脚注编号", "8", "可识别的页下注释使用①②③并按页重新编号。")
	spacing := r.New("footnote_spacing", "脚注行距", "8", "单倍行距，段前段后 0 磅。测量同一条脚注内的相邻行。")
	for _, p := range r.D.Pages {
		if p.Scan || (r.D.Zh > 0 && p.N < r.D.Zh) {
			continue
		}
		_, lines, ok := extrasNoteArea(p)
		if !ok {
			for _, l := range p.Lines {
				// A circled digit in the middle of a figure is not itself
				// evidence of a footnote. Only flag plausible bottom notes.
				if l.Y > p.H*.75 && l.X < LEFT+25 && extrasNoteNumber(l.Text) > 0 {
					style.Add("review", l, "页底出现带圈序号，但未识别到相邻脚注分隔线，无法确定所属区域。")
					break
				}
			}
			continue
		}
		seen := 0
		var prev *Line
		for _, l := range lines {
			id := extrasNoteNumber(l.Text)
			if id > 0 {
				seen++
				number.Test(id == seen, l, fmt.Sprintf("本页第 %d 条识别为带圈数字 %d。", seen, id))
				// The gap between separate notes is not a line spacing sample.
				prev = nil
			}
			if seen == 0 || !noteText(l, id) {
				prev = nil
				continue
			}
			size := styleBodySize(l)
			style.Test(math.Abs(size-9) < .4, l, fmt.Sprintf("脚注文字主字号 %.1f 磅。", size))
			for _, s := range l.Spans {
				if extrasHanCount(s.Text) >= 2 {
					style.Add(extrasFontStatus(s.Font, "宋体"), l, "脚注中文嵌入字体："+s.Font)
				}
			}
			if prev != nil && l.Y > prev.Y {
				gap := l.Y - prev.Y
				if gap < 8 || gap > 16 {
					spacing.Add("review", l, fmt.Sprintf("同一条脚注内的两行相距 %.1f 磅，请核对单倍行距或多余空行。", gap))
				} else {
					spacing.Add("pass", l, fmt.Sprintf("同一条脚注内的两行相距 %.1f 磅。", gap))
				}
			}
			prev = l
		}
		if seen > 0 && len(spacing.Observations) == 0 {
			spacing.Add("skip", lines[0], "同一条脚注内没有可比较的两行，行距未测。")
		}
	}
}

func extrasSectionKind(key string) string {
	key = structureHeadingKey(key)
	switch {
	case strings.HasPrefix(key, "附录"):
		return "附录"
	case key == "索引", key == "致谢":
		return key
	case key == "攻读学位期间取得的学位论文相关成果":
		return "成果"
	case key == "答辩委员会名单":
		return "答辩"
	}
	return ""
}

func extrasNextTitle(d *Layout, n int) int {
	stop := d.NextSection(n)
	for page := range d.Titles {
		if page > n && page < stop {
			stop = page
		}
	}
	return stop
}

// If a group of horizontal rules encloses several rows of text, it is useful
// evidence for the committee table. Rules alone do not prove a table exists.
func extrasRuleBounds(p *Page, below float64) (float64, float64, bool) {
	var ys []float64
	for _, rule := range p.Rules {
		w, h := rule[2]-rule[0], math.Abs(rule[3]-rule[1])
		y := (rule[1] + rule[3]) / 2
		if w >= 30 && h <= 4 && y > below && y < p.H-TOP-5 && rule[2] > LEFT && rule[0] < p.W-LEFT {
			ys = append(ys, y)
		}
	}
	sort.Float64s(ys)
	var unique []float64
	for _, y := range ys {
		if len(unique) == 0 || y-unique[len(unique)-1] > 2 {
			unique = append(unique, y)
		}
	}
	if len(unique) < 2 || unique[len(unique)-1]-unique[0] < 8 {
		return 0, 0, false
	}
	return unique[0], unique[len(unique)-1], true
}

func extrasBackmatter(r *Report) {
	d := r.D
	body := r.New("back_body_format", "附录、索引与致谢正文", "8", "正文宋体小四号，20 磅行距；表格、图片和签名另核。")
	results := r.New("achievements_format", "学术成果列表", "8", "发表论文列表的版式与参考文献一致：五号、16 磅、段前段后 0。")
	committee := r.New("committee_table_format", "答辩名单表格", "8", "答辩名单以表格呈现，宋体小四号。")
	var starts []int
	for n, l := range d.Titles {
		if n >= d.Body && extrasSectionKind(l.Key) != "" {
			starts = append(starts, n)
		}
	}
	sort.Ints(starts)
	for _, start := range starts {
		kind := extrasSectionKind(d.Titles[start].Key)
		pages := d.Between(start, extrasNextTitle(d, start))
		for _, p := range pages {
			if p.Scan {
				continue
			}
			switch kind {
			case "附录", "索引", "致谢":
				lines := prose(p)
				var testable []*Line
				for _, l := range lines {
					// Appendix headings such as A.1 are not ordinary prose;
					// their larger black-face font is intentional.
					if l.Size >= 13 && hasFamily(principal(l).Font, "黑体") {
						continue
					}
					if extrasHanCount(l.Text) >= 6 && !styleInTable(p, l) {
						testable = append(testable, l)
					}
				}
				if len(testable) < 2 {
					continue
				}
				bad := 0
				for _, l := range testable {
					if math.Abs(styleBodySize(l)-12) > .4 {
						bad++
					}
				}
				status := "pass"
				if bad > 0 {
					status = "review"
					if bad >= 2 && bad*2 > len(testable) {
						status = "fail"
					}
				}
				body.Add(status, testable[0], fmt.Sprintf("%s可识别正文 %d 行，其中 %d 行主字号偏离 12 磅。", kind, len(testable), bad))
				wrongFont := 0
				var firstWrong *Line
				for _, l := range testable {
					if f := principal(l).Font; f != "" && !hasFamily(f, "宋体") {
						wrongFont++
						if firstWrong == nil {
							firstWrong = l
						}
					}
				}
				if wrongFont >= 2 && wrongFont*2 > len(testable) {
					body.Add("review", firstWrong, fmt.Sprintf("%s正文 %d 行中 %d 行的字体未识别为宋体；请排除小标题后复核。", kind, len(testable), wrongFont))
				}
				// Paragraph endings and figures can introduce gaps; do not call
				// those definite line-spacing violations without paragraph data.
				var gaps []float64
				for i := 1; i < len(testable); i++ {
					g := testable[i].Y - testable[i-1].Y
					if g >= 10 && g <= 45 {
						gaps = append(gaps, g)
					}
				}
				if len(gaps) >= 2 && math.Abs(median(gaps)-20) > 1 {
					body.Add("review", testable[0], fmt.Sprintf("%s相邻正文行距中位数 %.1f 磅，请排除段间或图片间距后复核。", kind, median(gaps)))
				}
			case "成果":
				var entries []*Line
				var previous *Line
				previousIndex := -2
				var gaps []float64
				active := false
				for i, l := range p.Lines {
					if extrasBibliographyID.MatchString(l.Key) && l.Width() > 40 {
						entries = append(entries, l)
						active = true
					} else if !active || l.Width() < 60 || l.Size > 13 {
						active = false
						previous = nil
						continue
					}
					results.Test(math.Abs(l.Size-10.5) < .4, l, fmt.Sprintf("成果条目主字号 %.1f 磅。", l.Size))
					for _, s := range l.Spans {
						if extrasHanCount(s.Text) >= 2 {
							results.Add(extrasFontStatus(s.Font, "宋体"), l, "成果列表中文嵌入字体："+s.Font)
						}
					}
					if previous != nil && previousIndex == i-1 {
						if g := l.Y - previous.Y; g > 8 && g < 45 {
							gaps = append(gaps, g)
						}
					}
					previous, previousIndex = l, i
				}
				if len(entries) == 0 {
					results.Add("review", p.N, "未识别方括号编号的论文条目；若采用其他著录格式，请人工核对。")
				} else if len(gaps) == 0 {
					results.Add("review", entries[0], "没有足够连续的成果条目行，无法判断 16 磅行距。")
				} else {
					bad := 0
					for _, g := range gaps {
						if math.Abs(g-16) > 1 {
							bad++
						}
					}
					status := "pass"
					if bad > 0 {
						status = "review"
						if bad >= 3 && bad*2 > len(gaps) && math.Abs(median(gaps)-16) > 1 {
							status = "fail"
						}
					}
					results.Add(status, entries[0], fmt.Sprintf("成果列表识别到 %d 处连续行距，其中 %d 处偏离 16 磅；段间空行仍需复核。", len(gaps), bad))
				}
			case "答辩":
				below := TOP
				if p.N == start {
					below = d.Titles[start].Y
				}
				y0, y1, ok := extrasRuleBounds(p, below)
				if !ok {
					committee.Add("review", p.N, "未识别到可测表格边线，可能是扫描件、无框表格或嵌套图形。")
					continue
				}
				var cells []*Line
				for _, l := range p.Lines {
					if l.Y > y0 && l.Y < y1 && extrasHanCount(l.Text) >= 2 {
						cells = append(cells, l)
					}
				}
				if len(cells) < 2 {
					committee.Add("review", p.N, "表格边线内可提取文字不足，无法判断字号。")
					continue
				}
				bad := 0
				for _, l := range cells {
					if math.Abs(styleBodySize(l)-12) > .4 {
						bad++
					}
				}
				status := "pass"
				if bad > 0 {
					status = "review"
					if bad >= 2 && bad*2 > len(cells) {
						status = "fail"
					}
				}
				committee.Add(status, cells[0], fmt.Sprintf("表格可识别 %d 行，其中 %d 行主字号偏离 12 磅。", len(cells), bad))
				for _, l := range cells {
					if f := principal(l).Font; f != "" && !hasFamily(f, "宋体") {
						committee.Add("review", l, "名单表格字体为 "+f+"，请核对是否为宋体。")
						break
					}
				}
			}
		}
	}
}

// Return the gap between the number and the first title character only when
// the PDF text runs expose that boundary. Text objects can otherwise merge it.
func extrasCaptionGap(l *Line) (float64, bool) {
	m := extrasCaptionPattern.FindString(l.Text)
	if m == "" {
		return 0, false
	}
	count := utf8.RuneCountInString(compact(m))
	for i, s := range l.Spans {
		n := utf8.RuneCountInString(compact(s.Text))
		if count < n {
			return 0, true
		}
		count -= n
		if count == 0 {
			if i+1 >= len(l.Spans) {
				return 0, false
			}
			return l.Spans[i+1].X - s.End, true
		}
	}
	return 0, false
}

func extrasIsCaption(p *Page, l *Line) bool {
	if !(strings.HasPrefix(l.Key, "图") || strings.HasPrefix(l.Key, "表")) ||
		!styleCaption.MatchString(l.Key) || l.Size < 8 || l.Size > 12 ||
		math.Abs(l.Mid()-p.W/2) > 65 || styleInTable(p, l) {
		return false
	}
	// A justified body paragraph can begin with “图 5 展示了……” and
	// have a centred bounding box. Do not mistake it for a caption.
	if l.Size >= 11.7 && (styleProseMention.MatchString(l.Key) ||
		(math.Abs(l.X-(LEFT+24)) < 4 && l.Width() > p.W*.55)) {
		return false
	}
	return true
}

// Match a page from the bottom up. A graphic just below a caption can
// be ruled out only if the next caption already accounts for that object.
type extrasFigureMatch struct {
	row    [][4]float64
	reason string
}

func extrasFigureMatches(p *Page) map[*Line]extrasFigureMatch {
	var captions []*Line
	for _, l := range p.Lines {
		if strings.HasPrefix(l.Key, "图") && extrasIsCaption(p, l) {
			captions = append(captions, l)
		}
	}
	if len(captions) == 0 {
		return nil
	}
	sort.Slice(captions, func(i, j int) bool { return captions[i].Y < captions[j].Y })
	boxes := append([][4]float64(nil), p.Images...)
	boxes = append(boxes, p.Forms...)
	matches := make(map[*Line]extrasFigureMatch, len(captions))
	var next [][4]float64
	for i := len(captions) - 1; i >= 0; i-- {
		previousY := math.Inf(-1)
		if i > 0 {
			previousY = captions[i-1].Y
		}
		match := extrasFigureRow(p, captions[i], previousY, boxes, next)
		matches[captions[i]] = match
		next = match.row
	}
	return matches
}

var extrasPanelMark = regexp.MustCompile("[(]([a-z])[)]")

// One PDF line can hold several subcaptions. To relax geometry we need
// a separately located label under each panel, in left-to-right order.
func extrasPanelLabels(p *Page, caption *Line, bottom float64, row [][4]float64) bool {
	if len(row) < 2 || len(row) > 26 {
		return false
	}
	found := 0
	for _, l := range p.Lines {
		if l.Y <= bottom || l.Y >= caption.Y || math.Abs(l.Size-caption.Size) > 1.5 || !strings.HasPrefix(l.Key, "(") {
			continue
		}
		for _, s := range l.Spans {
			key := compact(s.Text)
			marks := extrasPanelMark.FindAllStringSubmatch(key, 2)
			if len(marks) == 0 {
				continue
			}
			// A single run containing two labels has no reliable split point.
			if len(marks) != 1 || !strings.HasPrefix(key, marks[0][0]) || found >= len(row) || marks[0][1][0] != 'a'+byte(found) {
				return false
			}
			panel := row[found]
			if s.End <= s.X || s.X < panel[0] || s.End > panel[2] {
				return false
			}
			found++
		}
	}
	return found == len(row)
}

func extrasFigureRow(p *Page, caption *Line, previousY float64, boxes, next [][4]float64) extrasFigureMatch {
	var row [][4]float64
	top, bottom, right, lowest := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	latestTop := math.Inf(-1)
	for _, b := range boxes {
		w, h := b[2]-b[0], b[3]-b[1]
		if w < 20 || h < 20 {
			continue
		}
		if b[1] > caption.Y && b[1]-caption.Y < 45 &&
			caption.Mid() >= b[0] && caption.Mid() <= b[2] && !slices.Contains(next, b) {
			return extrasFigureMatch{reason: "图题下方紧邻另一幅图，未找到能与它单独匹配的图题。"}
		}
		gap := caption.Y - b[3]
		if b[1] <= previousY || w > p.W*.85 || h > p.H*.72 ||
			b[2] < LEFT-10 || b[0] > p.W-LEFT+10 || gap < 0 || gap > 90 {
			continue
		}
		row = append(row, b)
		top, latestTop = math.Min(top, b[1]), math.Max(latestTop, b[1])
		bottom, lowest = math.Min(bottom, b[3]), math.Max(lowest, b[3])
		right = math.Max(right, b[2])
	}
	if len(row) == 0 {
		return extrasFigureMatch{reason: "图题上方未识别到相邻图片，请查看本页和上一页。"}
	}
	sort.Slice(row, func(i, j int) bool { return row[i][0] < row[j][0] })
	if caption.Mid() < row[0][0]-3 || caption.Mid() > right+3 {
		return extrasFigureMatch{reason: "图题中心偏离上方图片，无法确认对应关系。"}
	}
	for _, l := range p.Lines {
		if l == caption {
			continue
		}
		if extrasCaptionPattern.MatchString(l.Text) && math.Abs(l.Y-caption.Y) < 8 {
			return extrasFigureMatch{reason: "同一高度有多个图表题名，无法区分各自对应的图。"}
		}
		if l.Y <= bottom || l.Y >= caption.Y-1 {
			continue
		}
		if extrasCaptionPattern.MatchString(l.Text) || (l.Size >= 11.7 && l.Width() > p.W*.55) {
			return extrasFigureMatch{reason: "图片和图题之间还有正文或其他图表题名。"}
		}
	}
	// A clipped Form may extend slightly into the gutter, or past
	// the bottom of its neighbour. Only use top alignment and the
	// extra gutter tolerance when the subcaptions confirm the row.
	labelled := extrasPanelLabels(p, caption, bottom, row)
	topAligned := labelled && latestTop-top <= caption.Size/2 && bottom-latestTop >= .7*(lowest-top)
	if lowest-bottom > 18 && !topAligned {
		return extrasFigureMatch{reason: "图题上方有多幅高低不一的图，无法确认是否为同一组。"}
	}
	for i := 1; i < len(row); i++ {
		a, b := row[i-1], row[i]
		gap := b[0] - a[2]
		if gap > 50 {
			return extrasFigureMatch{reason: "上方图片间距较大，无法确认是否为同一组。"}
		}
		tolerance := 1.0
		if labelled {
			tolerance = math.Max(tolerance, math.Min(caption.Size/2, .03*math.Min(a[2]-a[0], b[2]-b[0])))
		}
		if gap < -tolerance {
			return extrasFigureMatch{reason: "上方图形范围重叠，无法区分各幅图片。"}
		}
	}
	return extrasFigureMatch{row: row}
}

// A single bitmap immediately below the only figure caption is a much
// stronger placement signal. Do not infer an error from vector Forms,
// multiple images, intervening text, or nearby rules that could be another
// graphic. Missing object extraction always remains a limitation.
func extrasBitmapBelowUnambiguous(p *Page, caption *Line, figureCount int) bool {
	if figureCount != 1 || p.ObjectsIncomplete || len(p.Forms) != 0 || len(p.Images) != 1 {
		return false
	}
	b := p.Images[0]
	w, h, gap := b[2]-b[0], b[3]-b[1], b[1]-caption.Y
	if w < 60 || h < 45 || w > p.W*.85 || h > p.H*.72 || gap < 1 || gap > 45 ||
		caption.Mid() < b[0] || caption.Mid() > b[2] {
		return false
	}
	for _, l := range p.Lines {
		if l == caption {
			continue
		}
		if extrasCaptionPattern.MatchString(l.Text) && math.Abs(l.Y-caption.Y) < 8 {
			return false
		}
		if l.Y > caption.Y+1 && l.Y < b[1] && l.Key != "" {
			return false
		}
	}
	// A figure can be drawn directly as page paths or shadings, without a
	// Form XObject or raster image. A bounding box above the caption is only
	// a reason for uncertainty: it might also be decoration or clipping.
	for _, box := range p.Graphics {
		if box[3] >= TOP-5 && box[1] < caption.Y && box[2] > LEFT-10 && box[0] < p.W-LEFT+10 {
			return false
		}
	}
	for _, rule := range p.Rules {
		if rule[1] > caption.Y-90 && rule[1] < b[1] && rule[2]-rule[0] >= 20 {
			return false
		}
	}
	return true
}

// A caption near the top may refer to a graphic on the previous page. Page
// objects are only potential evidence here; ambiguous cases stay in review.
func extrasPreviousPageGraphic(d *Layout, p *Page, caption *Line) bool {
	if p.N <= 1 || p.N > len(d.Pages) || caption.Y > TOP+100 {
		return false
	}
	previous := d.Pages[p.N-2]
	if previous.Scan || previous.ObjectsIncomplete {
		return true
	}
	for _, boxes := range [][][4]float64{previous.Images, previous.Forms, previous.Graphics} {
		for _, box := range boxes {
			if box[3] >= TOP-5 && box[2] > LEFT-10 && box[0] < previous.W-LEFT+10 {
				return true
			}
		}
	}
	return false
}

// Narrow three-line tables can fall below the page-wide rule threshold.
// Require aligned rules around a multi-column header and rows beneath it.
func narrowTableBelow(p *Page, caption *Line) bool {
	top := [4]float64{}
	for _, r := range p.Rules {
		w := r[2] - r[0]
		if w < 60 || w > .35*p.W || r[1] <= caption.Y || r[1]-caption.Y > 44 || math.Abs((r[0]+r[2])/2-caption.Mid()) > 6 {
			continue
		}
		if top[1] == 0 || r[1] < top[1] {
			top = r
		}
	}
	if top[1] == 0 {
		return false
	}
	var ys []float64
	for _, r := range p.Rules {
		if r[1] >= top[1] && r[1] < p.H-TOP+5 && math.Abs(r[0]-top[0]) < 2 && math.Abs(r[2]-top[2]) < 2 {
			ys = append(ys, (r[1]+r[3])/2)
		}
	}
	if len(ys) < 3 {
		return false
	}
	sort.Float64s(ys)
	if ys[1]-ys[0] < 8 || ys[2]-ys[1] < 8 {
		return false
	}
	header, body := false, false
	for _, l := range p.Lines {
		if l.Y <= caption.Y || l.Y >= ys[2] {
			continue
		}
		if l.Y < ys[0] || extrasIsCaption(p, l) || l.X < top[0]-4 || l.End > top[2]+4 {
			return false
		}
		if l.Y > ys[1] {
			body = true
			continue
		}
		for j := 1; j < len(l.Spans); j++ {
			if l.Spans[j].X-l.Spans[j-1].End > 8 {
				header = true
			}
		}
	}
	return header && body
}

func extrasCaptionChecks(r *Report) {
	gap := r.New("caption_number_gap", "图表编号与题名间距", "8", "图号、表号与题名之间空一个汉字符。")
	figure := r.New("figure_position", "图题与图片位置", "4、8", "图题应位于对应图片或组图下方。")
	table := r.New("table_position", "表题与表格位置", "4、8", "表题位于对应表格上方；无框、跨页表格需人工复核。")
	for _, p := range r.D.Between(r.D.Body, r.D.End) {
		if p.Scan {
			continue
		}
		figures := extrasFigureMatches(p)
		tableCount := 0
		for _, line := range p.Lines {
			if strings.HasPrefix(line.Key, "表") && extrasIsCaption(p, line) {
				tableCount++
			}
		}
		for _, l := range p.Lines {
			if !extrasIsCaption(p, l) {
				continue
			}
			if dist, ok := extrasCaptionGap(l); ok && l.Size > 0 {
				// A zero gap can be reliably seen where the same font run
				// contains both the number and the next Chinese character.
				ratio := dist / l.Size
				gap.Test(ratio >= .65 && ratio <= 1.4, l, fmt.Sprintf("编号与题名间约 %.2f 个字宽。", ratio))
			} else {
				gap.Add("review", l, "PDF 未保留可测的编号与题名边界。")
			}
			if strings.HasPrefix(l.Key, "图") {
				match := figures[l]
				if count := len(match.row); count > 0 {
					figure.Add("pass", l, fmt.Sprintf("图题上方相邻位置识别到 %d 个图形对象。", count))
				} else if extrasBitmapBelowUnambiguous(p, l, len(figures)) && !extrasPreviousPageGraphic(r.D, p, l) {
					figure.Add("fail", l, "本页唯一可识别位图紧邻图题下方；图题应位于图下方。")
				} else {
					figure.Add("review", l, fmt.Sprintf("“%s”  %s", cut(l.Text, 18), match.reason))
				}
			} else {
				matched := false
				for _, b := range p.Tables {
					if b[0] > l.Y && b[0]-l.Y < 55 {
						matched = true
					}
				}
				if matched {
					table.Add("pass", l, "表题下方相邻位置识别到表格横线。")
				} else if narrowTableBelow(p, l) {
					table.Add("pass", l, "表题下方有三条对齐的表格横线、分列的表头和数据行。")
				} else {
					y0, y1, ok := extrasRuleBounds(p, TOP)
					rows := 0
					if ok && y1 < l.Y && l.Y-y1 < 35 {
						for _, row := range p.Lines {
							if row.Y > y0 && row.Y < y1 && row.Width() > 40 {
								rows++
							}
						}
					}
					if ok && y1 < l.Y && l.Y-y1 < 35 && rows >= 2 && tableCount == 1 {
						table.Add("fail", l, "本页唯一表题紧随含多行文字的表格线之后；按规则表题应位于表格上方。")
					} else {
						table.Add("review", l, fmt.Sprintf("未定位到对应表格。请看“%s”是否在表格上方，跨页时也看续表。", cut(l.Text, 22)))
					}
				}
			}
		}
	}
}

func extrasAbstracts(r *Report) {
	indent := r.New("abstract_indent", "摘要段首缩进", "6", "中文段首缩进 2 个汉字符；英文段首留 4 个字符空格。")
	margin := r.New("english_title_margin", "英文摘要题名留白", "6", "每行左右至少留 5 个字符空格；字宽按嵌入字体估计。")
	blank := r.New("abstract_blank_lines", "摘要标题前后空行", "6", "按中文、英文各自要求核对题名、摘要标题和正文之间的空行。")
	for _, spec := range []struct {
		n         int
		key, name string
		target    float64
	}{
		{r.D.Zh, "摘要", "中文", 24}, {r.D.En, "ABSTRACT", "英文", 12},
	} {
		if spec.n == 0 || spec.n > len(r.D.Pages) {
			continue
		}
		p := r.D.Page(spec.n)
		idx := -1
		for i, l := range p.Lines {
			if strings.EqualFold(l.Key, spec.key) {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		label := p.Lines[idx]
		var firstBody *Line
		for _, l := range p.Lines[idx+1:] {
			if strings.Contains(l.Key, "关键词") || strings.HasPrefix(strings.ToUpper(l.Key), "KEYWORDS") {
				break
			}
			if l.Width() < p.W*.45 || math.Abs(l.Size-12) > 1 {
				continue
			}
			firstBody = l
			dx := l.X - LEFT
			if spec.key == "摘要" {
				indent.Test(math.Abs(dx-spec.target) < 4, l, fmt.Sprintf("中文首段首行距正文左边界 %.1f 磅。", dx), math.Abs(dx-spec.target) < 8)
			} else {
				// Times New Roman has a 1/4 em space. Four spaces at
				// the required 12 pt body size occupy about 12 pt.
				if hasFamily(principal(l).Font, "Times New Roman") {
					indent.Test(math.Abs(dx-spec.target) < 2.5, l,
						fmt.Sprintf("英文首段实测缩进 %.1f 磅；12 磅 Times New Roman 的四个空格约为 %.1f 磅。", dx, spec.target), math.Abs(dx-spec.target) < 5)
				} else {
					indent.Add("review", l, fmt.Sprintf("英文首段缩进 %.1f 磅，未识别 Times New Roman，无法确定四空格宽度。", dx))
				}
			}
			break
		}
		if idx > 0 && firstBody != nil {
			titleGap, bodyGap := label.Y-p.Lines[idx-1].Y, firstBody.Y-label.Y
			good := titleGap >= 29 && titleGap <= 44 && bodyGap >= 35 && bodyGap <= 45
			if spec.key == "ABSTRACT" {
				good = titleGap >= 60 && titleGap <= 80 && bodyGap >= 54 && bodyGap <= 66
			}
			status := "review"
			if good {
				status = "pass"
			}
			blank.Add(status, label, fmt.Sprintf("%s题名至摘要标题、摘要标题至正文的基线距分别为 %.1f、%.1f 磅；不可见段落标记仍需结合原稿。", spec.name, titleGap, bodyGap))
		} else {
			blank.Add("review", label, fmt.Sprintf("%s题名或首段不完整，无法比较标题上下的空行。", spec.name))
		}
		if spec.key == "ABSTRACT" {
			for _, l := range p.Lines[:idx] {
				if l.Size < 14 || l.Width() < 50 {
					continue
				}
				left, right := l.X-LEFT, p.W-LEFT-l.End
				if hasFamily(principal(l).Font, "Times New Roman") {
					// Five Times New Roman spaces occupy 1.25 em; allow two
					// points for visible-glyph and extraction rounding.
					want := l.Size * 1.25
					status := "review"
					if left >= want-2 && right >= want-2 {
						status = "pass"
					} else if left < want-6 || right < want-6 {
						status = "fail"
					}
					margin.Add(status, l, fmt.Sprintf("题名左右留白 %.1f、%.1f 磅；五个 Times New Roman 空格约 %.1f 磅。", left, right, want))
				} else if left < 4 || right < 4 {
					margin.Add("fail", l, fmt.Sprintf("题名距正文边界左 %.1f、右 %.1f 磅，未留下可见的五字符余量。", left, right))
				} else {
					margin.Add("review", l, fmt.Sprintf("题名距正文边界左 %.1f、右 %.1f 磅；按字体空格宽度核对五字符。", left, right))
				}
			}
		}
	}
}

func extrasContents(r *Report) {
	d := r.D
	font := r.New("toc_family", "目录条目字体", "7", "章、节、条标题行使用宋体；PDF 中西文及数字字体另核。")
	bold := r.New("toc_chapter_bold", "目录章标题加粗", "7", "目录章标题行宋体、小四号、加粗。")
	complete := r.New("toc_levels", "目录各级标题收录", "6–7", "根据实际层级核对章、节、条、款及其起始页。")
	front := r.New("toc_front_entries", "目录中的前置内容", "7", "规则从引言或绪论起要求收录；前置条目请结合院系要求核对。")
	ids := map[string]bool{}
	readableEntries, romanEntries := 0, 0
	foundBodyStart := false
	for _, p := range d.TocPages {
		for _, l := range p.Lines {
			if extrasRomanTOC.MatchString(l.Key) {
				romanEntries++
				front.Add("review", l, "检测到罗马页码目录项；请核对前置材料是否需要列入目录。")
				continue
			}
			if entry.MatchString(l.Key) {
				readableEntries++
				if chapter.MatchString(l.Key) || strings.HasPrefix(l.Key, "绪论") || strings.HasPrefix(l.Key, "引言") {
					foundBodyStart = true
				}
			}
			if id := extrasNumericHeading.FindString(l.Key); id != "" {
				ids[id] = true
			}
			if level(l) < 0 || extrasHanCount(l.Text) < 2 || l.Size < 9 || l.Size > 14 {
				continue
			}
			f := principal(l)
			if f.Font != "" {
				font.Add(extrasFontStatus(f.Font, "宋体"), l, "目录中文嵌入字体："+f.Font)
			}
			if chapter.MatchString(l.Key) {
				if f.Font == "" {
					bold.Add("review", l, "无法识别目录章标题的字体和字重。")
				} else {
					bold.Test(f.Bold || styleWeight.MatchString(f.Font), l, "目录章标题字体："+f.Font)
				}
			}
		}
	}
	if romanEntries == 0 && readableEntries >= 2 && foundBodyStart && d.Toc > 0 && d.Body > 0 {
		// The existing page check verifies the recognized section titles
		// against the readable directory before absence can be meaningful.
		for _, c := range r.Checks {
			if c.Code == "toc_pages" && c.Status == "pass" && c.Samples > 0 {
				front.Add("pass", d.Toc, "目录可读取且已匹配正文起始页，未发现罗马页码前置条目。")
				break
			}
		}
	}
	if len(ids) == 0 {
		if len(d.TocPages) > 0 {
			complete.Add("review", d.Toc, "未识别可比较的数字式节、条或款编号。")
		}
		return
	}
	var missing []*Line
	seen := map[string]bool{}
	chinese := false
	for _, p := range d.BodyPages {
		for _, l := range p.Lines {
			j := level(l)
			if j < 1 || j > 3 || !hasFamily(principal(l).Font, "黑体") {
				continue
			}
			id := extrasNumericHeading.FindString(l.Key)
			if id == "" {
				chinese = true
				continue
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			if !ids[id] {
				missing = append(missing, l)
			}
		}
	}
	if len(missing) > 0 {
		status := "review"
		if len(missing) >= 2 {
			status = "fail"
		}
		for _, l := range missing {
			complete.Add(status, l, "正文标题编号未在可识别的目录中出现："+cut(l.Text, 40))
		}
	} else if len(seen) > 0 {
		complete.Add("pass", d.Toc, fmt.Sprintf("已匹配 %d 个可识别的数字式节、条、款编号。", len(seen)))
	}
	if chinese {
		complete.Add("review", d.Toc, "中文式节、条、款编号会跨章重复，需结合章标题核对完整性。")
	}
}

func extrasFrontPages(r *Report) {
	check := r.New("front_extra_pages", "封面后的页面", "2、5–6", "核对封面、题名页、版权页与摘要顺序；独立书脊不放入论文内页。")
	d := r.D
	if d.Zh == 0 {
		return
	}
	for _, p := range d.Pages {
		if p.N == 1 || p.N >= d.Zh || p.N == d.Anchors["声明"] {
			continue
		}
		if p.Scan {
			check.Add("review", p.N, "前置页缺少可读取文字；可能为空白、签字扫描件或单独的书脊，请检查。")
			continue
		}
		if strings.Contains(p.Text, "学位论文") || strings.Contains(p.Text, "THESIS") || strings.Contains(p.Text, "DISSERTATION") {
			check.Add("pass", p.N, "前置页含可识别的题名页文字。")
		} else {
			check.Add("review", p.N, "未能将此页确定为题名页或版权页，请核对是否存在夹页。")
		}
	}
}
