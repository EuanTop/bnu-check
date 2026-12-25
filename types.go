package main

import "regexp"

const (
	MM   = 72.0 / 25.4
	LEFT = 31.7 * MM
	TOP  = 25.4 * MM
)

var chapter = regexp.MustCompile("^第[0-9一二三四五六七八九十百〇零]+章")

const achievementsAnchor = "攻读学位期间取得的学位论文相关成果"

var endHeading = regexp.MustCompile("^(参考文献|附录[A-Z]?|索引|致谢|后记|攻读学位期间取得的学位论文相关成果|攻读学位期间取得的学术成果|在学期间完成的相关学术成果|答辩委员会名单)")
var titlePattern = regexp.MustCompile("^(绪论|引言|参考文献|索引|致谢|后记|攻读学位期间取得的学位论文相关成果|攻读学位期间取得的学术成果|在学期间完成的相关学术成果|答辩委员会名单)$|^附录[A-Z]")
var frontNames = []string{"摘要", "ABSTRACT", "目录", "插图清单", "附表清单", "主要符号对照表", "算法清单"}
var entry = regexp.MustCompile("[.·…．]{2,}[0-9]+$")
var han = regexp.MustCompile("[㐀-鿿]")

type Span struct {
	Text, Font      string
	Size, X, End, Y float64
	Bold            bool
}
type Line struct {
	Page         int
	Spans        []Span
	Y            float64
	Text, Key    string
	Size, X, End float64
}

func (l *Line) Mid() float64   { return (l.X + l.End) / 2 }
func (l *Line) Width() float64 { return l.End - l.X }

type Page struct {
	N                 int
	W, H              float64
	Lines, Head, Foot []*Line
	Number            *Line
	Scan, Rotated     bool
	Tables            [][2]float64
	// Visible horizontal rules, images and plausible graphical Form XObjects,
	// in page coordinates (x0, y0, x1, y1) from the upper-left corner. Forms
	// provide tentative location evidence only; their bounds do not prove the
	// visible content or its relation to a caption. Absence is not proof that
	// graphics are absent from nested forms or clipped content.
	Rules, Images, Forms [][4]float64
	// Bounds of top-level paths, forms and shadings. These may be clipping
	// paths or decoration and are only negative evidence against a confident
	// figure-position failure, never proof that a figure exists.
	Graphics          [][4]float64
	ObjectsIncomplete bool
	Header, Tag, Text string
}
type Layout struct {
	Pages, BodyPages, RefPages, TocPages       []*Page
	End, Zh, En, Toc, Body, Refs, After, Front int
	Anchors                                    map[string]int
	Titles                                     map[int]*Line
}

func (d *Layout) Page(n int) *Page { return d.Pages[n-1] }
func (d *Layout) Between(start, stop int) []*Page {
	if start == 0 || start >= d.End {
		return nil
	}
	if stop == 0 || stop > d.End {
		stop = d.End
	}
	if stop <= start {
		return nil
	}
	return d.Pages[start-1 : stop-1]
}
func (d *Layout) NextSection(n int) int {
	to := d.End
	for _, p := range d.Anchors {
		if p > n && p < to {
			to = p
		}
	}
	if d.Body > n && d.Body < to {
		to = d.Body
	}
	return to
}

type Observation struct {
	Page   int      `json:"page,omitempty"`
	Detail string   `json:"detail"`
	Status string   `json:"status"`
	Y      *float64 `json:"y"`
}
type Check struct {
	Code         string        `json:"code"`
	Title        string        `json:"title"`
	Rule         string        `json:"rule"`
	Expected     string        `json:"expected"`
	Status       string        `json:"status"`
	Observations []Observation `json:"observations"`
	Samples      int           `json:"samples"`
}
type Report struct {
	D          *Layout        `json:"-"`
	File       string         `json:"file"`
	Source     string         `json:"source"`
	PageCount  int            `json:"page_count"`
	BodyStart  *int           `json:"body_start"`
	Sections   map[string]int `json:"sections"`
	Printed    map[int]string `json:"printed"`
	Counts     map[string]int `json:"counts"`
	Checks     []*Check       `json:"checks"`
	PrintCover bool           `json:"print_cover"`
}
