package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Measurements use visible lines. Inferred paragraph roles need review.
var styleFamilies = map[string]*regexp.Regexp{
	"宋体":              regexp.MustCompile("(?i)song|simsun|sung|宋体|宋體|notoserifcjk|sourcehanserif|fzss|fzshusong"),
	"黑体":              regexp.MustCompile("(?i)hei|simhei|黑体|黑體|notosanscjk|sourcehansans|fzht|fzhei"),
	"Times New Roman": regexp.MustCompile("(?i)timesnewroman|timesnewrom|timesnr"),
}
var styleWeight = regexp.MustCompile("(?i)Bold|Medium|Heavy")
var styleFangSong = regexp.MustCompile("(?i)fangsong|仿宋|仿宋體")
var styleOtherLatin = regexp.MustCompile(`(?i)arial|helvetica|calibri`)
var styleOtherChinese = regexp.MustCompile(`(?i)fangsong|kaiti|kai[-_ ]?ti|yahei|仿宋|楷体|楷體|微软雅黑`)

func hasFamily(font, name string) bool {
	family := styleFamilies[name]
	if family == nil {
		return false
	}
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '_' || r == '-' {
			return -1
		}
		return r
	}, font)
	if name == "宋体" && styleFangSong.MatchString(clean) {
		return false
	}
	return family.MatchString(clean)
}

func principal(l *Line) Span {
	var best Span
	bestHan, longest := false, -1
	for _, s := range l.Spans {
		cjk := han.MatchString(s.Text)
		n := utf8.RuneCountInString(s.Text)
		if (cjk && !bestHan) || (cjk == bestHan && n > longest) {
			best, bestHan, longest = s, cjk, n
		}
	}
	return best
}

// align is "center", "left", or a left indent in points.
func lineStyle(check *Check, p *Page, l *Line, size float64, family, align string, bold ...bool) {
	font := principal(l)
	position, dx := "中心", l.Mid()-p.W/2
	if align != "center" {
		indent, _ := strconv.ParseFloat(align, 64)
		position, dx = "起点", l.X-LEFT-indent
	}
	ok := math.Abs(l.Size-size) < 0.32 && math.Abs(dx) < 4 && hasFamily(font.Font, family)
	msg := fmt.Sprintf("%s　%.6g 磅，%s，%s偏差 %+.1f 磅", cut(l.Text, 18), l.Size, font.Font, position, dx)
	if len(bold) > 0 && bold[0] && !font.Bold && !styleWeight.MatchString(font.Font) {
		ok = false
		msg += "，字重需目检"
	}
	// A clear size or placement error on an identified line is measurable.
	// Unknown font names and weight remain review items, because font metadata
	// alone cannot always establish the intended family or visual weight.
	strongSize := math.Abs(l.Size-size) > .75 && math.Abs(font.Size-l.Size) < .32 && utf8.RuneCountInString(l.Key) >= 2
	strongPosition := align == "center" && math.Abs(dx) > 12 && utf8.RuneCountInString(l.Key) >= 3
	strongFamily := (family == "宋体" && hasFamily(font.Font, "黑体")) ||
		(family == "黑体" && hasFamily(font.Font, "宋体")) ||
		(family == "Times New Roman" && styleOtherLatin.MatchString(font.Font))
	check.Test(ok, l, msg, !(strongSize || strongPosition || strongFamily))
}

func leading(check *Check, lines []*Line, target float64, source ...*Page) {
	// A single unusual distance, or a gap between paragraphs, is weaker
	// evidence than a repeated line grid. Do not silently discard wide gaps.
	var pairs, wrong []float64
	var firstPair, firstWrong *Line
	var firstGap float64
	var ordinary, extreme int
	for i := 1; i < len(lines); i++ {
		a, b := lines[i-1], lines[i]
		gap := b.Y - a.Y
		if a.Page != b.Page || gap < 4 || gap > math.Max(120, target*4) {
			continue
		}
		var page *Page
		for _, candidate := range source {
			if candidate.N == a.Page {
				page = candidate
				break
			}
		}
		if (gap < 11 || gap > 33) && gapBlocked(page, a, b) {
			continue
		}
		if gap < 11 || gap > 33 {
			extreme++
		} else {
			ordinary++
		}
		if len(pairs) == 0 {
			firstPair = b
		}
		pairs = append(pairs, gap)
		if math.Abs(gap-target) > 0.75 {
			if len(wrong) == 0 {
				firstWrong, firstGap = b, gap
			}
			wrong = append(wrong, gap)
		}
	}
	if len(pairs) == 0 {
		return
	}
	if len(wrong) == 0 {
		check.Test(true, firstPair, fmt.Sprintf("样本基线间距 %.1f 磅", median(pairs)))
		return
	}
	middle, regular := median(wrong), 0
	for _, g := range wrong {
		if math.Abs(g-middle) < 0.75 {
			regular++
		}
	}
	repeated := regular >= 3 && regular*2 > len(pairs)
	// Mixed ordinary and very wide/tight intervals may be paragraph spacing;
	// retain the evidence for review instead of declaring a line-grid error.
	weak := !repeated || (extreme > 0 && ordinary > 0)
	check.Test(false, firstWrong,
		fmt.Sprintf("%d 处间距中 %d 处偏离，首处 %.1f 磅，整页中位数 %.1f 磅", len(pairs), len(wrong), firstGap, median(pairs)),
		weak)
}

var styleCoverField = regexp.MustCompile("^(作者|学号|导师|培养单位|学科专业|提交日期)")

// Match the complete title across adjacent lines. A school name can be a
// substring of a thesis title and must not become a separate title sample.
func coverTitleLines(p *Page, name string) []*Line {
	for i := range p.Lines {
		var combined string
		for j := i; j < len(p.Lines) && j < i+3; j++ {
			combined += p.Lines[j].Key
			if combined == name {
				return p.Lines[i : j+1]
			}
			if !strings.HasPrefix(name, combined) {
				break
			}
		}
	}
	return nil
}

func preliminaries(report *Report) {
	d := report.D
	title := report.New("cover_title", "封面与题名页题名", "2、6", "与摘要题名一致，黑体小二号加粗居中。")
	fields := report.New("cover_fields", "个人信息栏格式", "6", "封面和题名页信息栏用宋体四号加粗。只检查可识别的中文标签。")
	lists := report.New("lists", "清单位置", "3", "图表清单置于目录后、正文前，主要符号对照表置于清单之后。")
	last := d.Toc
	for _, key := range []string{"插图清单", "附表清单", "主要符号对照表"} {
		n := d.Anchors[key]
		if n == 0 || d.Toc == 0 || d.Body == 0 {
			continue
		}
		ok := d.Toc < n && n < d.Body && (key != "主要符号对照表" || n > last)
		lists.Test(ok, n, fmt.Sprintf("%s起于 PDF 第 %d 页", key, n), true)
		if n > last {
			last = n
		}
	}
	if d.Zh == 0 {
		return
	}
	rows := d.Page(d.Zh).Lines
	end := 0
	for i, row := range rows {
		if row.Key == "摘要" {
			end = i
			break
		}
	}
	var nameBuilder strings.Builder
	for _, row := range rows[:end] {
		nameBuilder.WriteString(row.Key)
	}
	name := nameBuilder.String()
	for i, p := range d.Between(1, d.Zh) {
		if i >= 4 {
			break
		}
		if !strings.Contains(p.Text, "学位论文") || strings.Contains(p.Text, "声明") || !strings.Contains(p.Text, "作者") {
			continue
		}
		if name != "" {
			matches := coverTitleLines(p, name)
			if len(matches) == 0 {
				title.Add("review", p.N, "未能与摘要题名完整匹配，请核对副标题和标点。")
			} else {
				for _, row := range matches {
					lineStyle(title, p, row, 18, "黑体", "center", true)
				}
			}
		}
		for _, row := range p.Lines {
			m := styleCoverField.FindString(row.Key)
			if m == "" || len(row.Spans) == 0 {
				continue
			}
			span := row.Spans[0]
			ok := math.Abs(span.Size-14) < 0.32 && hasFamily(span.Font, "宋体") && (span.Bold || strings.Contains(span.Font, "Bold"))
			fields.Test(ok, row, fmt.Sprintf("%s　%s，%.6g 磅", m, span.Font, span.Size), true)
		}
	}
}

const styleWhitespace = `[\s\p{Z}\x{0085}\x0b\x1c-\x1f]*`

var (
	styleKeyZH    = regexp.MustCompile("^关" + styleWhitespace + "键" + styleWhitespace + "[词字]" + styleWhitespace + "[:：]?" + styleWhitespace)
	styleKeyEN    = regexp.MustCompile("(?i)^key" + styleWhitespace + "words?" + styleWhitespace + "[:：]?" + styleWhitespace)
	styleLower    = regexp.MustCompile("[a-z]")
	styleKeySplit = regexp.MustCompile("[,，;；、]")
	styleBadZH    = regexp.MustCompile("[;；、]")
	styleBadEN    = regexp.MustCompile("[;；、，]")
)

// A paragraph may start with “关键词是…” or “Keyword is…”. Prefer the last
// explicit label with a colon, falling back to the last matching prefix.
func styleKeywordIndex(lines []*Line, pattern *regexp.Regexp) int {
	last := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if !pattern.MatchString(lines[i].Text) {
			continue
		}
		if strings.ContainsAny(cut(lines[i].Text, 13), ":：") {
			return i
		}
		if last < 0 {
			last = i
		}
	}
	return last
}

func abstracts(report *Report) {
	d := report.D
	var counts []int
	var lastRow *Line
	for _, section := range []struct {
		en          bool
		anchor      int
		tag, suffix string
	}{{false, d.Zh, "中文", "zh"}, {true, d.En, "英文", "en"}} {
		en, anchor, tag, suffix := section.en, section.anchor, section.tag, section.suffix
		family, bodyFamily, heading := "黑体", "宋体", "摘要"
		titleRule, labelRule := "1–2 行。", "摘要二字黑体小三号居中，间隔一字。"
		keysRule, fontRule, gapRule := "用逗号分隔。", "关键词三字为黑体四号。", "摘要正文后空一行。"
		labelSize, keySize, expectedGap, maxTitle := 15.0, 14.0, 40.0, 2
		pattern, badSeparator := styleKeyZH, styleBadZH
		if en {
			family, bodyFamily, heading = "Times New Roman", "Times New Roman", "ABSTRACT"
			titleRule, labelRule = "大写，1–3 行。", "ABSTRACT 四号 Times New Roman 加粗居中。"
			keysRule, fontRule, gapRule = "半角逗号分隔，首字母大写。", "KEY WORDS 小四号加粗。", "摘要正文后空两行。"
			labelSize, keySize, expectedGap, maxTitle = 14, 12, 60, 3
			pattern, badSeparator = styleKeyEN, styleBadEN
		}
		title := report.New("title_"+suffix, tag+"题名", "6", family+"三号居中，"+titleRule)
		label := report.New("label_"+suffix, tag+"摘要标题", "6", labelRule)
		body := report.New("abstract_"+suffix, tag+"摘要正文", "6", bodyFamily+"小四号，行距 20 磅。")
		leadingRule := report.New("leading_"+suffix, tag+"摘要行距", "6", "正文相邻文字基线间距 20 磅。")
		keys := report.New("keywords_"+suffix, tag+"关键词", "3、6", "3–8 个，"+keysRule)
		keyfont := report.New("keyfont_"+suffix, tag+"关键词标签", "6", fontRule)
		separation := report.New("keygap_"+suffix, tag+"关键词前空行", "6", gapRule)
		if anchor == 0 {
			continue
		}
		p := d.Page(anchor)
		idx := -1
		for i, row := range p.Lines {
			if strings.ToUpper(row.Key) == heading {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		l := p.Lines[idx]
		lineStyle(label, p, l, labelSize, family, "center", en)
		if !en && math.Abs(l.Width()-45) > 4 {
			label.Add("review", l, fmt.Sprintf("标题宽 %.1f 磅，核对两字间隔。", l.Width()))
		}
		titles := p.Lines[:idx]
		if len(titles) < 1 || len(titles) > maxTitle {
			title.Add("review", l, fmt.Sprintf("识别到题名 %d 行，请核对题名或跨行排版。", len(titles)))
		}
		for _, row := range titles {
			lineStyle(title, p, row, 16, family, "center")
			if en && styleLower.MatchString(row.Text) {
				title.Add("review", row, "题名内含小写字母，核对专名或大小写。")
			}
		}
		var lines []*Line
		pages := d.Between(anchor, d.NextSection(anchor))
		for _, page := range pages {
			for _, a := range page.Lines {
				if (a.Page != anchor || a.Y > l.Y) && a.Size >= 8 {
					lines = append(lines, a)
				}
			}
		}
		k := styleKeywordIndex(lines, pattern)
		before := lines
		if k >= 0 {
			before = lines[:k]
		}
		var paras []*Line
		for _, a := range before {
			if a.Width() > 60 && a.Size > 8 {
				paras = append(paras, a)
			}
		}
		leading(leadingRule, paras, 20, pages...)
		measured, wrongSize := 0, 0
		for _, a := range paras {
			if en || han.MatchString(a.Key) {
				measured++
				if math.Abs(a.Size-12) > .75 && math.Abs(principal(a).Size-a.Size) < .32 {
					wrongSize++
				}
			}
		}
		strongSize := wrongSize >= 3 && wrongSize*2 > measured
		for _, a := range paras {
			if en || han.MatchString(a.Key) {
				font := principal(a)
				f := font.Font
				ok := math.Abs(a.Size-12) < 0.32 && hasFamily(f, bodyFamily)
				strong := strongSize && math.Abs(a.Size-12) > .75 && math.Abs(font.Size-a.Size) < .32
				body.Test(ok, a, fmt.Sprintf("%s，%.6g 磅", f, a.Size), !strong)
			}
		}
		if k < 0 {
			keys.Add("review", anchor, "未定位关键词标签。")
			continue
		}
		row := lines[k]
		if k > 0 && lines[k-1].Page == row.Page {
			gap := row.Y - lines[k-1].Y
			separation.Test(math.Abs(gap-expectedGap) < 4, row, fmt.Sprintf("与上行相距 %.1f 磅", gap), true)
		}
		if len(row.Spans) > 0 {
			span := row.Spans[0]
			ok := math.Abs(span.Size-keySize) < 0.32 && hasFamily(span.Font, family) && (!en || span.Bold || strings.Contains(span.Font, "Bold"))
			keyfont.Test(ok, row, fmt.Sprintf("%s，%.6g 磅", span.Font, span.Size), true)
		}
		content := pattern.ReplaceAllString(row.Text, "")
		for j := k + 1; j < len(lines); j++ {
			prev, nxt := lines[j-1], lines[j]
			if prev.Page != nxt.Page || nxt.Y-prev.Y > 30 {
				break
			}
			content += " " + nxt.Text
		}
		count, lower := 0, false
		for _, part := range styleKeySplit.Split(content, -1) {
			s := strings.TrimSpace(part)
			if s == "" {
				continue
			}
			count++
			first, _ := utf8.DecodeRuneInString(s)
			if unicode.IsLower(first) {
				lower = true
			}
		}
		bad := badSeparator.FindString(content)
		detail := fmt.Sprintf("%d 个", count)
		if bad != "" {
			detail += "，分隔符为「" + bad + "」"
		} else if count > 1 {
			detail += "，逗号分隔"
		}
		keys.Test(count >= 3 && count <= 8 && bad == "", row, detail)
		if en && lower {
			keys.Add("review", row, "存在小写开头的关键词，请核对专名拼写。")
		}
		counts = append(counts, count)
		lastRow = row
	}
	match := report.New("keyword_pair", "中英文关键词对应", "3", "数量相同，词义对应另核。")
	if len(counts) == 2 {
		match.Test(counts[0] == counts[1], lastRow, fmt.Sprintf("中文 %d 个，英文 %d 个", counts[0], counts[1]), true)
	}
}

const (
	styleChineseNumerals = "一二三四五六七八九十百"
	styleDecimalHeading  = `\p{Nd}+(\.\p{Nd}+){1,3}`
	styleClause          = "[" + styleChineseNumerals + "]+、"
	styleSubclause       = `\([` + styleChineseNumerals + `]+\)`
)

var (
	styleNum         = regexp.MustCompile("^" + styleDecimalHeading)
	styleSection     = regexp.MustCompile("^第[" + styleChineseNumerals + "]+节")
	styleClauseRe    = regexp.MustCompile("^" + styleClause)
	styleSubclauseRe = regexp.MustCompile("^" + styleSubclause)
	styleHeadingPart = regexp.MustCompile("^(第[0-9〇零" + styleChineseNumerals + "]+[章节]|" + styleDecimalHeading + "|" + styleClause + "|" + styleSubclause + ")")
	styleDigit       = regexp.MustCompile("[0-9]")
	styleAlpha       = regexp.MustCompile("[a-zA-Z]")
	styleLatinRun    = regexp.MustCompile("[A-Za-z]{3}")
	styleHanRun      = regexp.MustCompile("[㐀-鿿]{3}")
	styleCaption     = regexp.MustCompile(`^([图表][A-Z]?\p{Nd}|\([a-z]\)|注[:：])`)
	styleOtherRow    = regexp.MustCompile(`^([图表][A-Z]?\p{Nd}+|附录[A-Z]|\[\p{Nd}+\])`)
	styleOpening     = regexp.MustCompile("^[《（“‘〈「【]")
	styleSentenceEnd = regexp.MustCompile("[。！？]$")
	styleItem        = regexp.MustCompile(`^([•·《（“‘〈「【]|\p{Nd}+[.)]|\(\p{Nd}+\))`)
)

func level(l *Line) int {
	if chapter.MatchString(l.Key) {
		return 0
	}
	if num := styleNum.FindString(l.Key); num != "" {
		return strings.Count(num, ".")
	}
	if styleSection.MatchString(l.Key) {
		return 1
	}
	if styleClauseRe.MatchString(l.Key) {
		return 2
	}
	if styleSubclauseRe.MatchString(l.Key) {
		return 3
	}
	return -1
}

func styleInTable(p *Page, l *Line) bool {
	for _, bounds := range p.Tables {
		if bounds[0] < l.Y && l.Y < bounds[1] {
			return true
		}
	}
	return false
}

func gapBlocked(p *Page, a, b *Line) bool {
	if p == nil {
		return false
	}
	if a.Y > b.Y {
		a, b = b, a
	}
	for _, l := range p.Lines {
		if l != a && l != b && l.Y > a.Y+2 && l.Y < b.Y-2 {
			return true
		}
	}
	left, right := math.Min(a.X, b.X), math.Max(a.End, b.End)
	for _, rect := range p.Images {
		if rect[0] < right && rect[2] > left && rect[1] < b.Y-2 && rect[3] > a.Y+2 {
			return true
		}
	}
	for _, rect := range p.Rules {
		y := (rect[1] + rect[3]) / 2
		if y > a.Y+2 && y < b.Y-2 && rect[0] < right && rect[2] > left {
			return true
		}
	}
	return false
}

func footnoteProse(p *Page, l *Line) bool {
	if l.Size >= 11 || l.Y <= p.H-TOP-70 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(l.Text))
	if first >= '①' && first <= '⑳' {
		return true
	}
	for _, rule := range p.Rules {
		width := rule[2] - rule[0]
		y := (rule[1] + rule[3]) / 2
		if y > p.H*.6 && y < l.Y && width >= 15 && width < p.W*.45 && rule[0] < LEFT+20 {
			return true
		}
	}
	return false
}

// A short block immediately above a caption can be the figure's description;
// do not use it as decisive evidence about the body font or line grid.
func beforeCaption(p *Page, index int) bool {
	l := p.Lines[index]
	if l.Size >= 11.7 {
		return false
	}
	for j := index + 1; j < len(p.Lines) && j <= index+3; j++ {
		next := p.Lines[j]
		if next.Y-l.Y > 55 {
			break
		}
		if styleCaption.MatchString(next.Key) && next.Size < 13 {
			return true
		}
		if next.Size >= 11.7 {
			break
		}
	}
	return false
}

func regularExtremeRun(p *Page, rows []*Line, index int) bool {
	for start := max(0, index-2); start <= index && start+2 < len(rows); start++ {
		a, b, c := rows[start], rows[start+1], rows[start+2]
		g1, g2 := b.Y-a.Y, c.Y-b.Y
		if g1 < 4 || g1 > 120 || math.Abs(g1-g2) > .75 || (g1 >= 11 && g1 <= 33) ||
			math.Abs(a.Size-b.Size) > .75 || math.Abs(b.Size-c.Size) > .75 ||
			math.Abs(a.X-b.X) > 12 || math.Abs(b.X-c.X) > 12 ||
			gapBlocked(p, a, b) || gapBlocked(p, b, c) {
			continue
		}
		return true
	}
	return false
}

func prose(p *Page) []*Line {
	var rows []*Line
	captionY := -100.0
	for index, l := range p.Lines {
		if styleInTable(p, l) {
			continue
		}
		if l.Size < 11.7 && (styleCaption.MatchString(l.Key) || l.Y-captionY < 17 || beforeCaption(p, index)) {
			captionY = l.Y
			continue
		}
		if l.X > p.W*0.31 || entry.MatchString(l.Key) || l.Width() < p.W*0.23 {
			continue
		}
		if len(han.FindAllString(l.Key, 8)) < 8 && len(styleAlpha.FindAllString(l.Key, 32)) < 32 {
			continue
		}
		if styleOtherRow.MatchString(l.Key) {
			continue
		}
		if (level(l) >= 0 && (l.Size >= 13 || hasFamily(principal(l).Font, "黑体"))) || l.Size > 26 {
			continue
		}
		if l.Size < 8.5 || footnoteProse(p, l) {
			continue
		}
		wideGap := false
		for i := 1; i < len(l.Spans); i++ {
			if l.Spans[i].X-l.Spans[i-1].End > 46 {
				wideGap = true
				break
			}
		}
		if !wideGap {
			rows = append(rows, l)
		}
	}
	// Discard isolated captions and art inside the text block.
	var kept []*Line
	for i, l := range rows {
		keep := false
		for _, j := range []int{i - 1, i + 1} {
			if j < 0 || j >= len(rows) {
				continue
			}
			if gap := math.Abs(l.Y - rows[j].Y); gap >= 11 && gap <= 33 {
				keep = true
				break
			}
		}
		if keep || regularExtremeRun(p, rows, i) {
			kept = append(kept, l)
		}
	}
	return kept
}

// Weight the median by the number of Chinese characters, excluding inline
// monospace, math or superscript runs that contain no Chinese characters.
func styleBodySize(l *Line) float64 {
	var sizes []float64
	for _, s := range l.Spans {
		for range han.FindAllString(s.Text, -1) {
			sizes = append(sizes, s.Size)
		}
	}
	if len(sizes) > 0 {
		return median(sizes)
	}
	return l.Size
}

func styleHeadings(p *Page, levels []*Check, numberFont, gap *Check) {
	sizes := [...]float64{16, 15, 14, 12}
	for i, l := range p.Lines {
		j := level(l)
		if j < 0 || utf8.RuneCountInString(l.Key) > 75 {
			continue
		}
		black := hasFamily(principal(l).Font, "黑体")
		if j == 0 {
			if l.Size < 13 && !black {
				continue
			}
			if i > 0 {
				strong := false
				for _, previous := range p.Lines[:i] {
					if previous.Size >= 10.5 && previous.Width() > p.W*.35 &&
						utf8.RuneCountInString(previous.Key) >= 15 && !styleCaption.MatchString(previous.Key) {
						strong = true
						break
					}
				}
				levels[0].Test(false, l, "章标题上方有其他文字，核对是否另起页。", !strong)
			}
		} else if !black && (l.Size < 13 || l.Size > 17) {
			continue
		}
		if j > 0 && !han.MatchString(l.Key) && !styleLatinRun.MatchString(l.Key) {
			continue
		}
		initial, _ := utf8.DecodeRuneInString(l.Key)
		chinese := !unicode.IsDigit(initial)
		align, target := "left", 0.5
		if j == 0 || (j == 1 && chinese) {
			align, target = "center", 1
		} else if chinese {
			align, target = strconv.FormatFloat(2*l.Size, 'f', -1, 64), 0
		}
		lineStyle(levels[j], p, l, sizes[j], "黑体", align, j == 0)
		part := styleHeadingPart.FindString(l.Key)
		if part == "" {
			continue
		}
		rest := utf8.RuneCountInString(part)
		for pos, s := range l.Spans {
			token := strings.Join(strings.Fields(s.Text), "")
			if styleDigit.MatchString(cut(token, rest)) {
				knownWrong := styleOtherLatin.MatchString(s.Font) || hasFamily(s.Font, "宋体") || hasFamily(s.Font, "黑体")
				numberFont.Test(hasFamily(s.Font, "Times New Roman"), l, part+"　"+s.Font, !knownWrong)
			}
			rest -= utf8.RuneCountInString(token)
			if rest > 0 {
				continue
			}
			if rest == 0 && pos+1 < len(l.Spans) {
				space := (l.Spans[pos+1].X - s.End) / l.Size
				gap.Test(math.Abs(space-target) < 0.17, l,
					fmt.Sprintf("%s　实测 %.2f 字，应为 %.6g 字", part, space, target), true)
			}
			break
		}
	}
}

// A numbered theorem may begin with a separately typeset label and
// continue on the very same line. Only the label can be exempted.
var theoremLabel = regexp.MustCompile("^(定理|引理|命题|推论|公理|假设|定义|例)[0-9]+([.][0-9]+)*([(][^()]{1,64}[)])?[:。]$")

func theoremBodyStart(l *Line) int {
	if len(l.Spans) < 2 || !hasFamily(l.Spans[0].Font, "黑体") {
		return 0
	}
	var prefix strings.Builder
	for i, s := range l.Spans {
		if i > 0 && han.MatchString(s.Text) && hasFamily(s.Font, "宋体") {
			if theoremLabel.MatchString(compact(prefix.String())) {
				return i
			}
			return 0
		}
		if prefix.Len() > 300 {
			return 0
		}
		prefix.WriteString(s.Text)
	}
	return 0
}

var pdfSubsetPrefix = regexp.MustCompile("^[A-Z]{6}[+]")

func styleBodyFonts(check *Check, lines []*Line, pattern *regexp.Regexp, name string) {
	type evidence struct {
		line              *Line
		example           string
		characters, lines int
	}
	fonts := make(map[string]*evidence)
	var order []string
	total := 0
	for _, l := range lines {
		seen := make(map[string]bool)
		start := 0
		if name == "宋体" {
			start = theoremBodyStart(l)
		}
		for _, s := range l.Spans[start:] {
			if s.Size < 10 || !pattern.MatchString(s.Text) {
				continue
			}
			n := utf8.RuneCountInString(s.Text)
			if name == "宋体" {
				n = len(han.FindAllString(s.Text, -1))
			} else if name == "Times New Roman" {
				n = len(styleAlpha.FindAllString(s.Text, -1))
			}
			total += n
			if fonts[s.Font] == nil {
				fonts[s.Font] = &evidence{line: l, example: cut(strings.TrimSpace(s.Text), 24)}
				order = append(order, s.Font)
			}
			fonts[s.Font].characters += n
			if !seen[s.Font] {
				fonts[s.Font].lines++
				seen[s.Font] = true
			}
		}
	}
	for _, font := range order {
		ev := fonts[font]
		ok := hasFamily(font, name)
		knownWrong := (name == "宋体" && (hasFamily(font, "黑体") || styleOtherChinese.MatchString(font))) ||
			(name == "Times New Roman" && styleOtherLatin.MatchString(font))
		strong := knownWrong && ev.lines >= 4 && ev.characters >= 80 && ev.characters*2 > total
		msg := "嵌入字体 " + font
		if !ok && !strong {
			label := pdfSubsetPrefix.ReplaceAllString(font, "")
			if label == "" {
				label = "未识别的字体"
			} else if name == "宋体" && hasFamily(font, "黑体") {
				label = "黑体（" + label + "）"
			}
			msg = fmt.Sprintf("“%s”使用%s。请看这段文字是普通正文，还是标题或专名。", ev.example, label)
			if name == "Times New Roman" {
				msg = fmt.Sprintf("“%s”使用 %s。请看它是普通英文，还是代码或专名。", ev.example, label)
			}
		}
		check.Test(ok, ev.line, msg, !strong)
	}
}

// A PDF can expose clipped figure labels at almost the same baseline as
// the paragraph below. Estimate the paragraph edges from its main type size,
// keeping normal-size overhangs and superscript citation markers.
func proseEdges(l *Line) (float64, float64, string) {
	x, end, first := math.Inf(1), math.Inf(-1), ""
	for _, s := range l.Spans {
		if s.Size < .6*l.Size || strings.TrimSpace(s.Text) == "" {
			continue
		}
		if s.X < x {
			x = s.X
			first = s.Text
		}
		end = math.Max(end, s.End)
	}
	if first == "" {
		return l.X, l.End, l.Text
	}
	return x, end, first
}

// Short final lines can outnumber justified lines. Only use the outer
// cluster when multiple lines end there and the header shares both edges.
// A header alone says nothing about the width of the body text.
func visibleRightMargin(p *Page, left float64, edges []float64) float64 {
	sort.Float64s(edges)
	k := 1
	for k < len(edges) && edges[k]-edges[0] < 1.5 {
		k++
	}
	if k >= 2 && k < len(edges) {
		right := median(edges[:k])
		for _, rule := range p.Rules {
			if rule[1] > 0 && rule[3] < TOP && math.Abs(rule[0]-left) < 2 && math.Abs(p.W-rule[2]-right) < 2 {
				return right
			}
		}
	}
	return median(edges)
}

func styleMargins(check *Check, p *Page, lines []*Line) {
	var rightEdges []float64
	var leftLine, allLine *Line
	x, all := math.Inf(1), math.Inf(1)
	for _, l := range lines {
		start, end, first := proseEdges(l)
		if end-start <= p.W*.5 {
			continue
		}
		if start < all {
			all = start
			allLine = l
		}
		if start < x && !styleOpening.MatchString(first) {
			x = start
			leftLine = l
		}
		rightEdges = append(rightEdges, p.W-end)
	}
	if len(rightEdges) < 3 {
		return
	}
	if leftLine == nil {
		x = all
		leftLine = allLine
	}
	right := visibleRightMargin(p, x, rightEdges)
	if right < LEFT+36 {
		ok := math.Abs(x-LEFT) < 4 && math.Abs(right-LEFT) < 7
		msg := fmt.Sprintf("左 %.1f mm，右约 %.1f mm", x/MM, right/MM)
		if !ok {
			msg += "。短行会影响估算，请对照排满的正文行。"
		}
		check.Test(ok, leftLine, msg, true)
	}
}

func bodyStyles(report *Report) {
	d := report.D
	numberFont := report.New("heading_digits", "标题数字字体", "7", "标题序号中的阿拉伯数字用 Times New Roman。")
	gap := report.New("heading_gap", "序号与标题间距", "7", "章空一字。数字式节、条、款空半字，中文式节空一字、条款不空。")
	levels := []*Check{
		report.New("chapter", "章标题", "7", "黑体三号加粗、居中，每章另起页。"),
		report.New("section", "节标题", "7", "黑体小三号，数字式顶格，中文式居中。"),
		report.New("subsection", "条标题", "7", "黑体四号，数字式顶格，中文式缩进 2 字。"),
		report.New("subsubsection", "款标题", "7", "黑体小四号，数字式顶格，中文式缩进 2 字。"),
	}
	size := report.New("body_size", "正文主字号", "7", "小四号（12 磅），按连续段落的行主字号测量。")
	step := report.New("body_leading", "正文行距", "7", "固定 20 磅。测连续正文基线，混排和段间距需复核。")
	family := report.New("body_font", "正文中文字体", "7", "宋体。按中文文字片段的字体名称识别。")
	latin := report.New("body_latin", "正文英文字体", "7", "正文段落中的英文用 Times New Roman 小四号（12 磅）。")
	margin := report.New("margins", "左右页边距", "7", "左右各 31.7 mm。按齐行段落的常见起止位置估计。")
	vertical := report.New("vertical", "上下边界", "7", "上下各 25.4 mm。仅检测文字越界，未排满处无法反推边距。")
	first := report.New("indent", "正文首行", "7", "首行左缩进 2 字（24 磅）。按短行后换段位置抽样。")
	type indentSample struct {
		line  *Line
		value float64
	}
	var indentSamples []indentSample
	for _, p := range d.BodyPages {
		if p.Scan {
			continue
		}
		styleHeadings(p, levels, numberFont, gap)
		lines := prose(p)
		if len(lines) == 0 {
			continue
		}
		var bad []*Line
		for _, l := range lines {
			if math.Abs(styleBodySize(l)-12) > 0.32 {
				bad = append(bad, l)
			}
		}
		if len(bad) > 0 {
			size.Test(false, bad[0], fmt.Sprintf("%d 行中 %d 行偏离，首处 %.6g 磅", len(lines), len(bad), styleBodySize(bad[0])),
				len(bad) < 3 || len(bad)*2 <= len(lines))
		} else {
			size.Test(true, lines[0], fmt.Sprintf("实测 %.6g 磅", styleBodySize(lines[0])))
		}
		leading(step, lines, 20, p)
		styleBodyFonts(family, lines, styleHanRun, "宋体")
		styleBodyFonts(latin, lines, styleLatinRun, "Times New Roman")
		styleMargins(margin, p, lines)
		for _, l := range lines {
			ok := l.Y-l.Size >= TOP-3 && l.Y <= p.H-TOP+1
			msg := "已测正文未见越界；空白区不能证明页边距设置值。"
			if !ok {
				msg = fmt.Sprintf("距页顶 %.1f mm，距页底 %.1f mm", l.Y/MM, (p.H-l.Y)/MM)
			}
			vertical.Test(ok, l, msg, true)
		}
		for i := 1; i < len(lines); i++ {
			a, b := lines[i-1], lines[i]
			if math.Abs(b.Y-a.Y-20) < 1 && a.End < p.W-LEFT-38 && b.Width() > p.W*0.5 &&
				styleSentenceEnd.MatchString(a.Key) && !styleItem.MatchString(b.Text) && theoremBodyStart(b) == 0 {
				indentSamples = append(indentSamples, indentSample{line: b, value: b.X - LEFT})
			}
		}
	}
	missing := 0
	for _, sample := range indentSamples {
		if math.Abs(sample.value) < 3 {
			missing++
		}
	}
	strongMissing := missing >= 3 && missing*2 > len(indentSamples)
	for _, sample := range indentSamples {
		ok := math.Abs(sample.value-24) < 3
		strong := strongMissing && math.Abs(sample.value) < 3
		indent := math.Round(sample.value*10/12) / 10
		if indent == 0 {
			indent = 0 // avoid displaying a negative zero from PDF coordinates
		}
		msg := fmt.Sprintf("短行后缩进 %.1f 字", indent)
		if !ok && !strong {
			start := cut(sample.line.Text, 15)
			if start != sample.line.Text {
				start += "…"
			}
			msg = fmt.Sprintf("“%s”缩进 %g 字。请确认这里是否另起正文段落。", start, indent)
		}
		first.Test(ok, sample.line, msg, !strong)
	}
}

var (
	styleAppLetter     = regexp.MustCompile("^附录([A-Z])")
	styleProseMention  = regexp.MustCompile("[。；，,]|所示|可见|给出")
	styleContinuation  = regexp.MustCompile(`\(续[表图]?\)`)
	styleFormulaEnd    = regexp.MustCompile(`\(\p{Nd}+([-.]\p{Nd}+)?\)$`)
	styleFormulaNumber = regexp.MustCompile(`^\(\p{Nd}+([-.]\p{Nd}+)?\)$`)
)

// Decimal digits in PDF text can include full-width digits. Each run of
// Unicode decimal digits consists of one or more ordered sets of ten.
func styleNumberMatches(number string, expected int) bool {
	value := 0
	for _, r := range number {
		if !unicode.IsDigit(r) {
			return false
		}
		zero := r
		for unicode.IsDigit(zero - 1) {
			zero--
		}
		digit := int(r-zero) % 10
		value = value*10 + digit
		if value > expected {
			return false
		}
	}
	return value == expected
}

func styleCaptions(report *Report, kind, prefix string) {
	d := report.D
	style := report.New(prefix+"_style", kind+"题样式", "7–8", "宋体五号居中，核对可识别的单行题名。")
	seq := report.New(prefix+"_num", kind+"序", "4、7–8", "正文自 1 连续编号。分章编号请结合第 4 页与第 7–8 页核对。")
	seqApp := report.New(prefix+"_app", "附录"+kind+"序", "5、8", "附录单独编排，如 "+kind+" A1。")
	pattern := regexp.MustCompile("^" + kind + styleWhitespace + "([A-Z]?)" + styleWhitespace + `(\p{Nd}+)([.\-–]\p{Nd}+)?(.+)$`)
	i, app, a := 0, "", 0
	// A small but repeated, consistent size difference is stronger evidence
	// than a single ambiguous caption. Group by measured tenth of a point.
	repeatedSizes := make(map[int][]*Line)
	for _, p := range d.Between(d.Body, d.End) {
		if title := d.Titles[p.N]; title != nil {
			app, a = "", 0
			if m := styleAppLetter.FindStringSubmatch(title.Key); m != nil {
				app = m[1]
			}
		}
		if p.N >= d.After && app == "" {
			continue
		}
		for _, l := range p.Lines {
			if !strings.HasPrefix(l.Key, kind) || styleInTable(p, l) {
				continue
			}
			// A title may itself begin with digits. Keep the gap after its number.
			m := pattern.FindStringSubmatch(l.Text)
			offset := math.Abs(l.Mid() - p.W/2)
			if m == nil || l.Size < 8 || l.Size > 14 || offset > 40 {
				continue
			}
			if l.Size >= 11.7 && (offset > 5 || styleProseMention.MatchString(l.Key)) {
				continue
			}
			lineStyle(style, p, l, 10.5, "宋体", "center")
			font := principal(l)
			diff := math.Abs(l.Size - 10.5)
			if diff >= .32 && diff <= .75 && offset < 4 && math.Abs(font.Size-l.Size) < .16 &&
				hasFamily(font.Font, "宋体") && utf8.RuneCountInString(l.Key) >= 5 &&
				!entry.MatchString(l.Key) && !styleProseMention.MatchString(l.Key) && !styleContinuation.MatchString(l.Key) {
				key := int(math.Round(l.Size * 10))
				repeatedSizes[key] = append(repeatedSizes[key], l)
			}
			if styleContinuation.MatchString(l.Key) {
				continue
			}
			if app != "" {
				a++
				seqApp.Test(m[1] == app && styleNumberMatches(m[2], a) && m[3] == "", l,
					fmt.Sprintf("读到 %s%s%s，按识别顺序应为 %s%s%d", kind, m[1], m[2], kind, app, a), true)
			} else {
				i++
				seq.Test(m[1] == "" && styleNumberMatches(m[2], i) && m[3] == "", l,
					fmt.Sprintf("读到 %s%s%s%s，识别顺序 %d", kind, m[1], m[2], m[3], i), true)
			}
		}
	}
	// Stable order ensures reports remain deterministic when several groups
	// of repeated deviations are present.
	keys := make([]int, 0, len(repeatedSizes))
	for key := range repeatedSizes {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	for _, key := range keys {
		lines := repeatedSizes[key]
		if len(lines) >= 3 {
			style.Add("fail", lines[0], fmt.Sprintf("识别到 %d 处%s题主字号均约 %.1f 磅，要求 10.5 磅。", len(lines), kind, float64(key)/10))
		}
	}
}

func objects(report *Report) {
	d := report.D
	appendix := report.New("appendix_title", "附录标题", "5、8", "按 A、B、C 依序编排，附标题，黑体三号居中。")
	nApp := 0
	// Visit titles in page order. A Go map has no defined traversal order.
	for _, p := range d.Pages {
		l := d.Titles[p.N]
		if l == nil || p.N < d.Body || !strings.HasPrefix(l.Key, "附录") {
			continue
		}
		lineStyle(appendix, p, l, 16, "黑体", "center")
		key := []rune(l.Key)
		if len(key) < 4 || key[2] != 'A'+rune(nApp) {
			appendix.Add("review", l, "核对附录字母顺序及名称。")
		}
		nApp++
	}
	styleCaptions(report, "图", "figure")
	styleCaptions(report, "表", "table")
	formula := report.New("equation", "公式编号位置", "4、8", "独立公式的编号置于该行右端。")
	for _, p := range d.BodyPages {
		for _, l := range p.Lines {
			if styleInTable(p, l) || len(l.Spans) == 0 {
				continue
			}
			if styleFormulaEnd.MatchString(l.Key) && !han.MatchString(l.Key) &&
				styleFormulaNumber.MatchString(strings.TrimSpace(l.Spans[len(l.Spans)-1].Text)) && l.End > p.W*0.6 {
				formula.Test(math.Abs(p.W-l.End-LEFT) < 5, l, fmt.Sprintf("编号右边距 %.1f mm", (p.W-l.End)/MM), true)
			}
		}
	}
}
