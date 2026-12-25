package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

func roman(n int) string {
	var out strings.Builder
	for _, numeral := range []struct {
		value  int
		symbol string
	}{
		{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"},
		{100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"},
		{10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"},
	} {
		for n >= numeral.value {
			out.WriteString(numeral.symbol)
			n -= numeral.value
		}
	}
	return out.String()
}

// Alternative labels occur in the school's Word examples and older LaTeX
// templates. They denote the same section, but the printed header should not
// be required to use the current rules' exact wording.
func structureHeadingKey(s string) string {
	s = compact(strings.ToUpper(s))
	switch s {
	case "攻读学位期间取得的学术成果", "在学期间完成的相关学术成果", "攻读学位期间取得的学位论文相关成果":
		return "攻读学位期间取得的学位论文相关成果"
	}
	return s
}

func structure(report *Report, printCover bool) {
	d := report.D
	text := report.New("text", "文字层", "2、7", "检查页面是否可测。扫描件、转曲文字和旋转页需目检。")
	paperExpected := "内页 A4（210 × 297 mm）。单独印制的 A3 封面请用 --print-cover 核对。"
	if printCover {
		paperExpected = "首张印刷封面 A3，其余 A4。"
	}
	paper := report.New("paper", "纸张尺寸", "5", paperExpected)
	for _, p := range d.Pages {
		if p.Scan {
			msg := "缺少可靠文字，可能为空白页或扫描页。"
			if p.Rotated {
				msg = "旋转页，仅测纸张。"
			}
			text.Add("review", p.N, msg)
		} else {
			text.Add("pass", p.N, "已提取水平排印的文字。")
		}
		w, h := p.W/MM, p.H/MM
		ok := math.Abs(w-210) < 1 && math.Abs(h-297) < 1
		cover := p.N == 1 && math.Abs(math.Min(w, h)-297) < 1 && math.Abs(math.Max(w, h)-420) < 1
		msg := fmt.Sprintf("%.1f × %.1f mm", w, h)
		if cover {
			msg += "，按封面识别"
		}
		if printCover && p.N == 1 {
			ok = cover
		}
		paper.Test(ok || cover, p.N, msg)
	}
	if printCover && len(d.Pages) == 1 {
		return
	}

	anchors := d.Anchors
	section := report.New("sections", "篇章定位与顺序", "2、5–6", "声明、中文摘要、外文摘要、目录、正文、参考文献依序排列。")
	prev := 0
	for _, part := range []struct {
		name string
		n    int
	}{
		{"声明", anchors["声明"]}, {"摘要", d.Zh}, {"外文摘要", d.En},
		{"目录", d.Toc}, {"正文", d.Body}, {"参考文献", d.Refs},
	} {
		name, n := part.name, part.n
		if n != 0 {
			msg := fmt.Sprintf("%s起于 PDF 第 %d 页", name, n)
			if n < prev {
				msg += "，请检查顺序"
			}
			switch {
			case n < prev:
				section.Add("fail", n, msg)
			case n == prev:
				section.Add("review", n, msg+"；两个标题在同页，请核对先后。")
			default:
				section.Add("pass", n, msg)
			}
			prev = max(prev, n)
		} else {
			suffix := "，请核对是否需要或是否可提取。"
			if name == "正文" {
				suffix = "首页。可用 --body-start 指定。"
			}
			section.Add("review", nil, "未识别"+name+suffix)
		}
	}
	front := report.New("cover", "封面、题名页", "2、6", "核对作者、学号、导师、专业、培养单位、提交日期及题名页的申请学位。")
	for _, p := range d.Pages {
		if p.N >= d.Front || p.N > 3 {
			break
		}
		if p.Scan || !strings.Contains(p.Text, "学位论文") || strings.Contains(p.Text, "声明") {
			continue
		}
		fields := []string{"作者", "学号", "导师", "专业", "培养单位", "提交日期"}
		if p.N > 1 {
			fields = append(fields, "申请学位")
		}
		var missing []string
		for _, field := range fields {
			if !strings.Contains(p.Text, field) {
				missing = append(missing, field)
			}
		}
		msg := "已识别主要字段名称，请另核填写内容。"
		if len(missing) > 0 {
			msg = "未识别字段 " + strings.Join(missing, "、")
		}
		front.Test(len(missing) == 0, p.N, msg, true)
	}
	if front.Samples < 2 && front.Status != "review" {
		front.Add("review", nil, "未能分别确认封面和题名页。分册或匿名稿请按用途核对。")
	}
	tail := report.New("back", "后置材料", "5–6、8", "成果、致谢、答辩委员会名单按提交阶段核对。附录、索引可选。")
	var missing, pages []string
	ordered, samePage := true, false
	prev = 0
	for _, name := range []string{"攻读学位期间取得的学位论文相关成果", "致谢", "答辩委员会名单"} {
		n := anchors[name]
		if n == 0 {
			missing = append(missing, name)
			continue
		}
		pages = append(pages, strconv.Itoa(n))
		if n < prev || (d.Refs > 0 && n < d.Refs) {
			ordered = false
		}
		if n == prev || (d.Refs > 0 && n == d.Refs) {
			samePage = true
		}
		prev = n
	}
	tailMsg := "各部分 PDF 页序 [" + strings.Join(pages, ", ") + "]"
	if len(missing) > 0 {
		tailMsg = "未识别 " + strings.Join(missing, "、")
	}
	switch {
	case !ordered:
		tail.Add("fail", nil, tailMsg+"，已识别部分的先后顺序不符。")
	case len(missing) > 0 || samePage:
		if samePage && len(missing) == 0 {
			tailMsg += "；部分标题位于同一页，请核对顺序。"
		}
		tail.Add("review", nil, tailMsg)
	default:
		tail.Add("pass", nil, tailMsg)
	}

	number := report.New("pagination", "正文连续页码", "7", "从正文首页以阿拉伯数字 1 连续编至全文结束。")
	pre := report.New("roman", "前置页码", "7", "从中文摘要到正文前使用连续大写罗马数字，从 I 开始。")
	center := report.New("footer", "页码位置", "7", "页码在页面底端居中。")
	header := report.New("header", "页眉内容", "7", "自摘要起，页眉与所在部分的标题相同。")
	current := ""
	for _, p := range d.Pages {
		if d.Body == 0 || (p.N < d.Body && (d.Zh == 0 || p.N < d.Zh)) {
			continue
		}
		main := p.N >= d.Body
		if title := d.Titles[p.N]; title != nil {
			current = title.Key
		} else if !main {
			for _, key := range frontNames {
				if anchors[key] == p.N {
					current = key
					break
				}
			}
		} else if p.N == d.Body {
			current = ""
		}
		rule := number
		target := strconv.Itoa(p.N - d.Body + 1)
		if !main {
			rule = pre
			target = roman(p.N - d.Zh + 1)
		}
		if p.Number == nil {
			rule.Add("review", p.N, fmt.Sprintf("未读到底部页码，按页序应为 %s。", target))
		} else {
			rule.Test(target == p.Tag, p.Number, fmt.Sprintf("预期 %s，读取到 %s", target, p.Tag))
			dx := math.Abs(p.Number.Mid() - p.W/2)
			center.Test(dx < 4, p.Number, fmt.Sprintf("距页面中线 %.1f 磅", dx))
		}
		if p.Header == "" {
			header.Add("review", p.N, "未提取到顶部页眉。")
		} else if current != "" {
			a := chapter.ReplaceAllString(structureHeadingKey(p.Header), "")
			b := chapter.ReplaceAllString(structureHeadingKey(current), "")
			var where any = p.N
			if len(p.Head) > 0 {
				where = p.Head[0]
			}
			header.Test(a == b && (!chapter.MatchString(p.Header) || p.Header == current), where,
				fmt.Sprintf("页眉为「%s」，标题为「%s」", cut(p.Header, 38), cut(current, 38)), true)
		}
	}
	checkTOC(report)
	checkReferences(report)
}

func checkTOC(report *Report) {
	d := report.D
	heading := report.New("toc_title", "目录标题", "6–7", "小二号黑体，居中。")
	indent := report.New("toc_indent", "目录层级缩进", "7", "章顶格，节、条分别缩进 1、2 个汉字符。款不指定数值。")
	spacing := report.New("toc_leading", "目录行距", "7", "目录标题行之间为 18 磅。")
	right := report.New("toc_right", "目录页码对齐", "7", "页码右对齐。")
	links := report.New("toc_pages", "目录与起始页", "7", "从绪论起收录，核对可辨认章、参考文献及附录的起始页码。")
	font := report.New("toc_size", "目录条目字号", "7", "章、节、条使用小四号。")
	type tocEntry struct {
		num  int
		line *Line
	}
	mapping := make(map[string]tocEntry)
	pageNumber := regexp.MustCompile(`[0-9]{1,4}$`)
	romanEntry := regexp.MustCompile(`(?i)[.·…．]{2,}[IVXLCDM]{1,12}$`)
	numericLevel := regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){1,3}`)
	sectionLevel := regexp.MustCompile(`^第.+?节`)
	itemLevel := regexp.MustCompile(`^[一二三四五六七八九十]+、`)
	type measuredIndent struct {
		line  *Line
		name  string
		level int
		diff  float64
	}
	var indents []measuredIndent
	for _, p := range d.TocPages {
		var lines []*Line
		carry := ""
		for _, l := range p.Lines {
			if l.Key == "目录" {
				lineStyle(heading, p, l, 18, "黑体", "center")
				continue
			}
			if l.Size < 9 {
				continue
			}
			lines = append(lines, l)
			// A front-matter entry may have a Roman page number. It must not
			// become a continuation of the following Arabic-numbered entry.
			if romanEntry.MatchString(l.Key) {
				carry = ""
				continue
			}
			m := pageNumber.FindStringIndex(l.Key)
			if m == nil || l.End < p.W*0.72 {
				carry += l.Key
				continue
			}
			name := strings.TrimRight(carry+l.Key[:m[0]], ".·…")
			wrapped := carry != ""
			carry = ""
			num, _ := strconv.Atoi(l.Key[m[0]:m[1]])
			mapping[name] = tocEntry{num, l}
			font.Test(math.Abs(l.Size-12) < 0.32, l, fmt.Sprintf("%.6g 磅", l.Size))
			right.Test(math.Abs(p.W-LEFT-l.End) < 4, l, fmt.Sprintf("页码右边距 %.1f mm", (p.W-l.End)/MM), true)
			if wrapped {
				continue
			}
			level := -1
			switch number := numericLevel.FindString(name); {
			case chapter.MatchString(name):
				level = 0
			case number != "":
				level = strings.Count(number, ".")
			case sectionLevel.MatchString(name):
				level = 1
			case itemLevel.MatchString(name):
				level = 2
			}
			if level < 0 || level > 2 {
				continue
			}
			diff := l.X - LEFT
			indents = append(indents, measuredIndent{l, name, level, diff})
		}
		leading(spacing, lines, 18)
	}
	// A single line may be a wrapped continuation or an atypical heading.
	// Repeated large errors in the same direction at the same level, however,
	// provide stronger evidence of a real indentation setting mismatch.
	badDirections := map[[2]int]int{}
	for _, m := range indents {
		error := m.diff - float64(m.level)*12
		if math.Abs(error) >= 6 {
			direction := 1
			if error < 0 {
				direction = -1
			}
			badDirections[[2]int{m.level, direction}]++
		}
	}
	for _, m := range indents {
		error := m.diff - float64(m.level)*12
		status := "pass"
		if math.Abs(error) >= 3 {
			status = "review"
			direction := 1
			if error < 0 {
				direction = -1
			}
			if math.Abs(error) >= 6 && badDirections[[2]int{m.level, direction}] >= 3 {
				status = "fail"
			}
		}
		indent.Add(status, m.line, fmt.Sprintf("%s　实测缩进 %.1f 字，应为 %d 字", cut(m.name, 15), m.diff/12, m.level))
	}
	if len(mapping) == 0 || d.Body == 0 {
		return
	}
	for _, p := range d.Pages {
		n := p.N
		l := d.Titles[n]
		if n < d.Body || l == nil {
			continue
		}
		hit, ok := mapping[l.Key]
		if !ok {
			links.Add("review", l, "未匹配目录条目「"+cut(l.Text, 32)+"」，请核对跨行标题。")
			continue
		}
		tag := p.Tag
		if tag == "" {
			tag = "未识别"
		}
		links.Test(strconv.Itoa(hit.num) == p.Tag, hit.line,
			fmt.Sprintf("「%s」目录标 %d，PDF 第 %d 页页码 %s", cut(l.Text, 24), hit.num, n, tag), true)
	}
}

func checkReferences(report *Report) {
	d := report.D
	title := report.New("ref_title", "参考文献标题", "4、8", "另起页，标题黑体三号居中。")
	size := report.New("ref_size", "参考文献字号", "8", "条目五号（10.5 磅）。")
	step := report.New("ref_leading", "参考文献行距", "8", "参考文献正文行距 16 磅。")
	nums := report.New("ref_numbers", "参考文献序号", "4、8", "顺序编码制依编号排列。著者出版年制需另核。")
	idPattern := regexp.MustCompile(`^\[([0-9]{1,4})\]`)
	known := make(map[int]bool)
	count, firstID := 0, 0
	for _, p := range d.RefPages {
		var rows []*Line
		var sizeRows []*Line
		for _, l := range p.Lines {
			if l.Key == "参考文献" {
				lineStyle(title, p, l, 16, "黑体", "center")
				continue
			}
			if l.Size < 7 {
				continue
			}
			rows = append(rows, l)
			if l.Width() > 60 && len(l.Key) > 8 {
				sizeRows = append(sizeRows, l)
			}
			if m := idPattern.FindStringSubmatch(l.Key); m != nil && l.X < LEFT+25 {
				id, _ := strconv.Atoi(m[1])
				if count == 0 {
					firstID = id
				}
				known[id] = true
				count++
				if id == count {
					nums.Add("pass", l, fmt.Sprintf("第 %d 条标为 [%d]。", count, id))
				} else if count > 1 && firstID == 1 {
					nums.Add("fail", l, fmt.Sprintf("已识别的顺序编码从 [1] 开始，第 %d 条标为 [%d]。", count, id))
				} else {
					nums.Add("review", l, fmt.Sprintf("第 %d 条识别为 [%d]，请确认采用的著录方式。", count, id))
				}
			}
		}
		if len(sizeRows) > 0 {
			bad, run, longestRun := 0, 0, 0
			var badSizes []float64
			var firstBad *Line
			for _, l := range sizeRows {
				v := styleBodySize(l)
				if math.Abs(v-10.5) >= .32 {
					bad++
					run++
					longestRun = max(longestRun, run)
					badSizes = append(badSizes, v)
					if firstBad == nil {
						firstBad = l
					}
				} else {
					run = 0
				}
			}
			status, where := "pass", sizeRows[0]
			if bad > 0 {
				status, where = "review", firstBad
				if longestRun >= 3 && bad*3 >= len(sizeRows)*2 && math.Abs(median(badSizes)-10.5) >= .8 {
					status = "fail"
				}
			}
			size.Add(status, where, fmt.Sprintf("本页识别条目 %d 行，其中 %d 行主字号偏离 10.5 磅。", len(sizeRows), bad))
		}
		leading(step, rows, 16)
	}
	if d.Refs != 0 && count == 0 {
		nums.Add("review", d.Refs, "未识别方括号序号。若采用著者出版年制，请核对排序。")
	}
	cited := report.New("ref_links", "顺序编码引文对应", "4", "正文方括号引文序号应出现在参考文献表中。")
	if count == 0 {
		return
	}
	citation := regexp.MustCompile(`\[([0-9]{1,4}(?:[,、–—−-][0-9]{1,4})*)\]`)
	digits := regexp.MustCompile(`[0-9]+`)
	// Skip only the optional arguments of a TeX command, e.g. \cite[42]{key}
	// or \cite[see][42]{key}. A real citation on the same line still counts.
	texPrefix := regexp.MustCompile(`\\[a-zA-Z@]+\*?\s*(?:\[[^\[\]]*\]\s*)*$`)
	seen := make(map[int]bool)
	for _, p := range d.BodyPages {
		for _, l := range p.Lines {
			matches := citation.FindAllStringSubmatchIndex(l.Key, -1)
			if len(matches) == 0 {
				continue
			}
			mathBrackets := false
			for _, s := range l.Spans {
				if strings.Contains(strings.ToLower(s.Font), "math") && strings.Contains(s.Text, "[") {
					mathBrackets = true
					break
				}
			}
			if mathBrackets {
				continue
			}
			for _, m := range matches {
				group := l.Key[m[2]:m[3]]
				if strings.HasPrefix(group, "0") || texPrefix.MatchString(l.Key[:m[0]]) {
					continue
				}
				for _, raw := range digits.FindAllString(group, -1) {
					x, _ := strconv.Atoi(raw)
					if seen[x] {
						continue
					}
					seen[x] = true
					msg := "未匹配文末序号，核对是否为引文"
					if known[x] {
						msg = "已列出"
					}
					cited.Test(known[x], l, fmt.Sprintf("[%d] %s", x, msg), true)
				}
			}
		}
	}
}
