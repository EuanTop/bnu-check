package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var states = []string{"fail", "review", "pass", "skip"}
var statusName = map[string]string{"fail": "异常", "review": "复核", "pass": "符合", "skip": "未测"}

func priority(s string) int {
	for i, k := range states {
		if k == s {
			return i
		}
	}
	return len(states)
}
func (o Observation) MarshalJSON() ([]byte, error) {
	type row Observation
	var page *int
	if o.Page != 0 {
		page = &o.Page
	}
	return json.Marshal(struct {
		row
		Page *int `json:"page"`
	}{row(o), page})
}
func (r *Report) New(code, title, rule, expected string) *Check {
	c := &Check{Code: code, Title: title, Rule: rule, Expected: expected, Status: "skip"}
	r.Checks = append(r.Checks, c)
	return c
}
func (c *Check) Add(status string, where any, msg string) {
	o := Observation{Detail: msg, Status: status}
	switch v := where.(type) {
	case int:
		o.Page = v
	case *Line:
		if v != nil {
			o.Page = v.Page
			y := math.Round(v.Y*10) / 10
			o.Y = &y
		}
	}
	if priority(status) < priority(c.Status) {
		if c.Status == "pass" || c.Status == "skip" {
			c.Observations = nil
		}
		c.Status = status
	}
	if status == "pass" {
		c.Samples++
		if c.Status != "pass" || len(c.Observations) > 0 {
			return
		}
	}
	if status == "skip" && c.Status != "skip" {
		return
	}
	c.Observations = append(c.Observations, o)
}
func (c *Check) Test(ok bool, where any, msg string, weak ...bool) {
	status := "fail"
	if ok {
		status = "pass"
	} else if len(weak) > 0 && weak[0] {
		status = "review"
	}
	c.Add(status, where, msg)
}
func makeReport(path string, d *Layout, printCover bool) *Report {
	r := &Report{D: d, File: filepath.Base(path), Source: "北京师范大学研究生学位论文编写规则（2026 版）", PageCount: len(d.Pages), Sections: d.Anchors, PrintCover: printCover, Printed: map[int]string{}, Counts: map[string]int{}}
	if d.Body > 0 {
		r.BodyStart = &d.Body
	}
	for _, p := range d.Pages {
		if p.Tag != "" {
			r.Printed[p.N] = p.Tag
		}
	}
	for _, s := range states {
		r.Counts[s] = 0
	}
	structure(r, printCover)
	if !printCover || len(d.Pages) != 1 {
		preliminaries(r)
		abstracts(r)
		bodyStyles(r)
		objects(r)
		extras(r)
	}
	for _, c := range r.Checks {
		if len(c.Observations) == 0 {
			c.Add("skip", nil, "未找到可测对象，或所在页面没有可读取的文字。")
		}
		sort.SliceStable(c.Observations, func(i, j int) bool { return priority(c.Observations[i].Status) < priority(c.Observations[j].Status) })
		r.Counts[c.Status]++
	}
	return r
}
func (r *Report) ordered() []*Check {
	list := append([]*Check(nil), r.Checks...)
	sort.SliceStable(list, func(i, j int) bool { return priority(list[i].Status) < priority(list[j].Status) })
	return list
}
func (r *Report) summary() string {
	var counts []string
	for _, s := range states {
		counts = append(counts, fmt.Sprintf("%s %d", statusName[s], r.Counts[s]))
	}
	return strings.Join(counts, "   ")
}
func (r *Report) location(n int) string {
	if n == 0 {
		return "全篇"
	}
	loc := fmt.Sprintf("PDF %d", n)
	if v := r.Printed[n]; v != "" {
		loc += " · 页码 " + v
	}
	return loc
}
func (r *Report) plain(w io.Writer) {
	fmt.Fprintf(w, "%s    %d 页    %s\n%s    符合仅指已测样本\n", clean(r.File), r.PageCount, r.summary(), r.Source)
	for _, c := range r.ordered() {
		fmt.Fprintf(w, "\n%s  %s    规则第 %s 页\n  要求    %s\n", statusName[c.Status], c.Title, c.Rule, c.Expected)
		for _, o := range c.Observations {
			fmt.Fprintf(w, "  %s    %s    %s\n", statusName[o.Status], r.location(o.Page), clean(o.Detail))
		}
	}
}
func (r *Report) MarshalJSON() ([]byte, error) {
	type reportData Report
	return json.Marshal(struct {
		*reportData
		Version string `json:"version"`
	}{(*reportData)(r), version})
}
func (r *Report) writeJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}
func saveReport(r *Report, out string) error {
	if !strings.EqualFold(filepath.Ext(out), ".json") {
		return fmt.Errorf("导出文件请使用 .json 后缀")
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = r.writeJSON(f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
