// BNU Check reads the selected local PDF. No external commands or interpreters.
package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/term"
)

//go:embed LICENSE
var projectLicense string

//go:embed THIRD_PARTY_NOTICES.txt
var notices string

//go:embed BNUThesis.version
var templateVersion string

var version = strings.TrimSpace(templateVersion)

type options struct {
	path, out                                     string
	body                                          int
	cover, check, json, version, licenses, strict bool
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
func userPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[0] == s[len(s)-1] {
		s = s[1 : len(s)-1]
	}
	if os.PathSeparator == '/' {
		s = strings.ReplaceAll(s, "\\ ", " ")
	}
	if strings.HasPrefix(s, "~/") {
		if home, e := os.UserHomeDir(); e == nil {
			s = filepath.Join(home, s[2:])
		}
	}
	return s
}

func parse(args []string, w io.Writer) (options, error) {
	var o options
	f := flag.NewFlagSet("bnu-check", flag.ContinueOnError)
	f.SetOutput(w)
	f.Usage = func() {
		fmt.Fprintln(w, "BNU Check "+version+"   北京师范大学研究生论文 PDF 格式检查 · 2026\n\n用法  bnu-check [论文.pdf] [选项]\n在交互终端中直接启动可以输入 PDF 路径。")
		f.PrintDefaults()
	}
	f.BoolVar(&o.strict, "strict", false, "批处理模式，任何未测项也返回 3")
	f.BoolVar(&o.check, "check", false, "输出文字报告")
	f.BoolVar(&o.json, "json", false, "输出 JSON")
	f.StringVar(&o.out, "output", "", "另存 JSON，不覆盖已有文件")
	f.StringVar(&o.out, "o", "", "同 --output")
	f.Func("body-start", "正文首页在 PDF 中的页序，从 1 开始", func(s string) error {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 {
			return errors.New("正文首页必须为正整数")
		}
		o.body = n
		return nil
	})
	f.BoolVar(&o.cover, "print-cover", false, "首张按 A3 印刷封面检查")
	f.BoolVar(&o.licenses, "licenses", false, "显示项目及第三方软件许可")
	f.BoolVar(&o.version, "version", false, "显示对应的 BNUThesis 模板版本")
	// The PDF path can appear on either side of a switch.
	for len(args) > 0 {
		if err := f.Parse(args); err != nil {
			return o, err
		}
		args = f.Args()
		if len(args) == 0 {
			break
		}
		if o.path != "" {
			return o, errors.New("每次请选择一份 PDF")
		}
		o.path = userPath(args[0])
		args = args[1:]
	}
	if o.json && o.check {
		return o, errors.New("--json 与 --check 只能选择一种")
	}
	return o, nil
}
func run(args []string) int {
	o, e := parse(args, os.Stderr)
	if errors.Is(e, flag.ErrHelp) {
		return 0
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		return 2
	}
	if o.licenses {
		fmt.Print(projectLicense, "\n", notices)
		return 0
	}
	if o.version {
		fmt.Println("BNU Check", version)
		return 0
	}
	if !o.strict && !o.check && !o.json && o.out == "" && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		if e := runUI(o); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 2
		}
		return 0
	}
	if o.path == "" {
		fmt.Fprintln(os.Stderr, "请提供论文 PDF 路径。可用 --help 查看用法。")
		return 2
	}
	r, e := audit(o.path, o.body, o.cover)
	if e == nil && o.out != "" {
		e = saveReport(r, o.out)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, clean(e.Error()))
		return 2
	}
	if o.json {
		if e = r.writeJSON(os.Stdout); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 2
		}
	} else {
		r.plain(os.Stdout)
	}
	return r.exitCode(o.strict)
}

// A report with open questions is distinct from a readable, clean PDF.
func (r *Report) exitCode(strict bool) int {
	if r.Counts["fail"] > 0 {
		return 1
	}
	if r.Counts["review"] > 0 || (strict && r.Counts["skip"] > 0) {
		return 3
	}
	for _, check := range r.Checks {
		switch check.Code {
		case "text", "paper", "body_size", "body_leading", "pagination":
			if check.Status == "skip" {
				return 3
			}
		}
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:])) }
