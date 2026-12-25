package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	req "github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const maxPDF = 512 << 20

type document struct {
	info  os.FileInfo
	pool  pdfium.Pool
	api   pdfium.Pdfium
	ref   references.FPDF_DOCUMENT
	count int
}

func (d *document) close() {
	if d == nil {
		return
	}
	if d.api != nil {
		d.api.Close()
	}
	if d.pool != nil {
		d.pool.Close()
	}
}

func openPDF(ctx context.Context, path string) (*document, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, fmt.Errorf("无法打开 PDF 文件　%w", e)
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("请选择 PDF 文件")
	}
	if info.Size() > maxPDF {
		return nil, errors.New("PDF 超过 512 MiB，请压缩图片后重试")
	}
	data, e := io.ReadAll(io.LimitReader(f, maxPDF+1))
	if e != nil {
		return nil, e
	}
	if len(data) > maxPDF || !bytes.Contains(data[:min(1024, len(data))], []byte("%PDF-")) {
		return nil, errors.New("请选择有效的 PDF 文件")
	}
	// The WASM guest cannot access the host filesystem. Only the selected bytes are provided.
	cfg := wazero.NewRuntimeConfig().WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).WithCloseOnContextDone(true)
	pool, e := webassembly.Init(webassembly.Config{Context: ctx, RuntimeConfig: cfg, FSConfig: wazero.NewFSConfig(), MaxTotal: 1, MaxIdle: 1, Stderr: io.Discard, Stdout: io.Discard})
	if e != nil {
		return nil, fmt.Errorf("PDF 引擎无法启动　%w", e)
	}
	doc := &document{pool: pool, info: info}
	success := false
	defer func() {
		if !success {
			doc.close()
		}
	}()
	doc.api, e = pool.GetInstance(30 * time.Second)
	if e != nil {
		return nil, e
	}
	file, e := doc.api.OpenDocument(&req.OpenDocument{File: &data})
	if e != nil {
		if strings.Contains(strings.ToLower(e.Error()), "password") {
			return nil, errors.New("PDF 有打开密码，请先在本机导出可读取的副本")
		}
		return nil, errors.New("无法解析此 PDF，请检查文件是否完整或需要打开密码")
	}
	doc.ref = file.Document
	n, e := doc.api.FPDF_GetPageCount(&req.FPDF_GetPageCount{Document: doc.ref})
	if e != nil || n.PageCount < 1 {
		return nil, errors.New("PDF 没有可读取的页面")
	}
	if n.PageCount > 10000 {
		return nil, errors.New("文件超过 10000 页，请分册检查")
	}
	doc.count = n.PageCount
	success = true
	return doc, nil
}
func (d *document) withPage(n int, fn func(req.Page) error) error {
	page, err := d.api.FPDF_LoadPage(&req.FPDF_LoadPage{Document: d.ref, Index: n - 1})
	if err != nil {
		return err
	}
	defer d.api.FPDF_ClosePage(&req.FPDF_ClosePage{Page: page.Page})
	return fn(req.Page{ByReference: &page.Page})
}
func (d *document) preview(n int) (im image.Image, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("页面预览失败")
		}
	}()
	err = d.withPage(n, func(page req.Page) error {
		v, e := d.api.RenderPageInPixels(&req.RenderPageInPixels{Page: page, Width: 660, Height: 900})
		if e != nil {
			return e
		}
		defer v.Cleanup()
		src := v.Result.RenderedImage
		dst := image.NewGray(src.Bounds())
		draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
		im = dst
		return nil
	})
	return
}
func (d *document) read(n int) (*Page, error) {
	p := &Page{N: n}
	e := d.withPage(n, func(page req.Page) error {
		dim, e := d.api.GetPageSize(&req.GetPageSize{Page: page})
		if e != nil {
			return e
		}
		p.W = dim.Width
		p.H = dim.Height
		if !(p.W > 0 && p.H > 0) {
			return errors.New("页面尺寸无效")
		}
		rot, e := d.api.FPDFPage_GetRotation(&req.FPDFPage_GetRotation{Page: page})
		if e != nil {
			return e
		}
		if rot.PageRotation != 0 {
			p.Scan = true
			p.Rotated = true
			return nil
		}
		box, e := d.api.FPDF_GetPageBoundingBox(&req.FPDF_GetPageBoundingBox{Page: page})
		if e != nil {
			return e
		}
		left, top := float64(box.Rect.Left), float64(box.Rect.Top)
		strokes := d.readObjects(page, p, left, top)
		text, e := d.api.FPDFText_LoadPage(&req.FPDFText_LoadPage{Page: page})
		if e != nil {
			return e
		}
		handle := text.TextPage
		defer d.api.FPDFText_ClosePage(&req.FPDFText_ClosePage{TextPage: handle})
		count, e := d.api.FPDFText_CountChars(&req.FPDFText_CountChars{TextPage: handle})
		if e != nil {
			return e
		}
		if count.Count > 500000 {
			return errors.New("单页字符过多")
		}
		spans := make([]Span, 0, max(count.Count, 0))
		for i := 0; i < count.Count; i++ {
			ch, e := d.api.FPDFText_GetUnicode(&req.FPDFText_GetUnicode{TextPage: handle, Index: i})
			if e != nil {
				return e
			}
			r := rune(ch.Unicode)
			if !unicode.IsPrint(r) || unicode.IsSpace(r) {
				continue
			}
			origin, e := d.api.FPDFText_GetCharOrigin(&req.FPDFText_GetCharOrigin{TextPage: handle, Index: i})
			if e != nil {
				return e
			}
			x, y := origin.X-left, top-origin.Y
			if x < -1 || x > p.W+1 || y < -1 || y > p.H+1 {
				continue
			}
			size, e := d.api.FPDFText_GetFontSize(&req.FPDFText_GetFontSize{TextPage: handle, Index: i})
			if e != nil {
				return e
			}
			pt := size.FontSize
			if tr, e := d.api.FPDFText_GetMatrix(&req.FPDFText_GetMatrix{TextPage: handle, Index: i}); e == nil {
				m := tr.Matrix
				if m.A <= 0 || math.Abs(float64(m.B)) > .2*float64(m.A) {
					continue
				}
				if scale := math.Hypot(float64(m.C), float64(m.D)); scale > 0 {
					pt *= scale
				}
			}
			if pt < .4 || pt > 2000 || math.IsNaN(pt) {
				continue
			}
			if fill, e := d.api.FPDFText_GetFillColor(&req.FPDFText_GetFillColor{TextPage: handle, Index: i}); e == nil && fill.A == 0 {
				continue
			}
			s := Span{X: x, Y: y, End: x + pt*.5, Text: string(r), Size: math.Round(pt*100) / 100}
			if b, e := d.api.FPDFText_GetLooseCharBox(&req.FPDFText_GetLooseCharBox{TextPage: handle, Index: i}); e == nil && float64(b.Rect.Right)-left > x {
				s.End = float64(b.Rect.Right) - left
			}
			if fi, e := d.api.FPDFText_GetFontInfo(&req.FPDFText_GetFontInfo{TextPage: handle, Index: i}); e == nil {
				s.Font = strings.TrimRight(fi.FontName, "\x00")
				s.Bold = strings.Contains(strings.ToLower(s.Font), "bold") || fi.Flags&(1<<18) != 0
			}
			if !s.Bold {
				if wt, e := d.api.FPDFText_GetFontWeight(&req.FPDFText_GetFontWeight{TextPage: handle, Index: i}); e == nil {
					s.Bold = wt.FontWeight >= 600
				}
			}
			if !s.Bold {
				for _, area := range strokes[int(y/64)] {
					if s.X < area[2]+1 && s.End > area[0]-1 && y >= area[1]-1 && y <= area[3]+pt*.2+1 {
						s.Bold = true
						break
					}
				}
			}
			spans = append(spans, s)
		}
		groupLines(p, spans)
		if utf8.RuneCountInString(p.Text) < 40 {
			for _, rect := range p.Images {
				if (rect[2]-rect[0])*(rect[3]-rect[1]) > .7*p.W*p.H {
					p.Scan = true
				}
			}
		}
		findTables(p)
		return nil
	})
	return p, e
}

// Collect page objects once. A same-colour fill-and-stroke text object with a
// small positive stroke is evidence of visually emboldened text; outline-only
// or differently coloured strokes are not treated as bold.
func (d *document) readObjects(page req.Page, p *Page, left, top float64) map[int][][4]float64 {
	strokes := make(map[int][][4]float64)
	n, e := d.api.FPDFPage_CountObjects(&req.FPDFPage_CountObjects{Page: page})
	if e != nil || n.Count > 100000 {
		p.ObjectsIncomplete = true
		return strokes
	}
	p.Rules = make([][4]float64, 0)
	p.Images = make([][4]float64, 0)
	p.Forms = make([][4]float64, 0)
	p.Graphics = make([][4]float64, 0)
	for i := 0; i < n.Count; i++ {
		obj, e := d.api.FPDFPage_GetObject(&req.FPDFPage_GetObject{Page: page, Index: i})
		if e != nil {
			p.ObjectsIncomplete = true
			continue
		}
		kind, e := d.api.FPDFPageObj_GetType(&req.FPDFPageObj_GetType{PageObject: obj.PageObject})
		if e != nil {
			p.ObjectsIncomplete = true
			continue
		}
		if kind.Type == enums.FPDF_PAGEOBJ_UNKNOWN {
			p.ObjectsIncomplete = true
			continue
		}
		if kind.Type != enums.FPDF_PAGEOBJ_PATH && kind.Type != enums.FPDF_PAGEOBJ_IMAGE && kind.Type != enums.FPDF_PAGEOBJ_TEXT && kind.Type != enums.FPDF_PAGEOBJ_FORM && kind.Type != enums.FPDF_PAGEOBJ_SHADING {
			continue
		}
		if kind.Type == enums.FPDF_PAGEOBJ_TEXT {
			mode, e := d.api.FPDFTextObj_GetTextRenderMode(&req.FPDFTextObj_GetTextRenderMode{PageObject: obj.PageObject})
			if e != nil || (mode.TextRenderMode != enums.FPDF_TEXTRENDERMODE_FILL_STROKE && mode.TextRenderMode != enums.FPDF_TEXTRENDERMODE_FILL_STROKE_CLIP) {
				continue
			}
			width, we := d.api.FPDFPageObj_GetStrokeWidth(&req.FPDFPageObj_GetStrokeWidth{PageObject: obj.PageObject})
			size, ze := d.api.FPDFTextObj_GetFontSize(&req.FPDFTextObj_GetFontSize{PageObject: obj.PageObject})
			fill, fe := d.api.FPDFPageObj_GetFillColor(&req.FPDFPageObj_GetFillColor{PageObject: obj.PageObject})
			stroke, se := d.api.FPDFPageObj_GetStrokeColor(&req.FPDFPageObj_GetStrokeColor{PageObject: obj.PageObject})
			if we != nil || ze != nil || fe != nil || se != nil || size.FontSize <= 0 ||
				width.StrokeWidth < size.FontSize*.005 || width.StrokeWidth > size.FontSize*.12 ||
				fill.FillColor.A == 0 || fill.FillColor != stroke.StrokeColor {
				continue
			}
		}
		b, e := d.api.FPDFPageObj_GetBounds(&req.FPDFPageObj_GetBounds{PageObject: obj.PageObject})
		if e != nil {
			p.ObjectsIncomplete = true
			continue
		}
		r := [4]float64{math.Max(0, float64(b.Left)-left), math.Max(0, top-float64(b.Top)),
			math.Min(p.W, float64(b.Right)-left), math.Min(p.H, top-float64(b.Bottom))}
		w, h := r[2]-r[0], r[3]-r[1]
		if w < 0 || h < 0 || (w == 0 && h == 0) {
			continue
		}
		if kind.Type == enums.FPDF_PAGEOBJ_PATH || kind.Type == enums.FPDF_PAGEOBJ_FORM || kind.Type == enums.FPDF_PAGEOBJ_SHADING {
			p.Graphics = append(p.Graphics, r)
		}
		switch kind.Type {
		case enums.FPDF_PAGEOBJ_IMAGE:
			if w > 0 && h > 0 {
				p.Images = append(p.Images, r)
			}
		case enums.FPDF_PAGEOBJ_FORM:
			// A form may just wrap an entire page, a watermark, or whitespace.
			// Keep only figure-sized forms containing some painted graphics.
			// Form bounds are tentative evidence, never enough to infer failure.
			if w >= 45 && h >= 24 && w*h >= 2000 && w*h < .65*p.W*p.H &&
				!(w >= .85*p.W && h >= .85*p.H) {
				budget := 256
				if d.formHasGraphics(obj.PageObject, 0, &budget) {
					p.Forms = append(p.Forms, r)
				}
			}
		case enums.FPDF_PAGEOBJ_PATH:
			if w >= 3 && h < 4 {
				p.Rules = append(p.Rules, r)
			}
		case enums.FPDF_PAGEOBJ_TEXT:
			// Extremely tall bounds are not a reliable text run.
			if h <= 256 {
				for bucket := max(0, int((r[1]-16)/64)); bucket <= int((r[3]+16)/64); bucket++ {
					strokes[bucket] = append(strokes[bucket], r)
				}
			}
		}
	}
	return strokes
}

// Look for more than a single painted path, or an embedded image. Text-only
// forms, an isolated decorative rule and empty forms are not figure evidence.
// The limit prevents very large or recursive forms from slowing an audit.
func (d *document) formHasGraphics(form references.FPDF_PAGEOBJECT, depth int, budget *int) bool {
	if depth >= 4 || *budget <= 0 {
		return false
	}
	n, e := d.api.FPDFFormObj_CountObjects(&req.FPDFFormObj_CountObjects{PageObject: form})
	if e != nil || n.Count <= 0 {
		return false
	}
	paths := 0
	// Long forms often put all text objects before their vector paths. Sample
	// across the whole form rather than only inspecting the first objects.
	sample := min(n.Count, 128)
	for j := 0; j < sample && *budget > 0; j++ {
		i := 0
		if sample > 1 {
			i = j * (n.Count - 1) / (sample - 1)
		}
		*budget--
		obj, e := d.api.FPDFFormObj_GetObject(&req.FPDFFormObj_GetObject{PageObject: form, Index: uint64(i)})
		if e != nil {
			continue
		}
		kind, e := d.api.FPDFPageObj_GetType(&req.FPDFPageObj_GetType{PageObject: obj.PageObject})
		if e != nil {
			continue
		}
		switch kind.Type {
		case enums.FPDF_PAGEOBJ_IMAGE:
			return true
		case enums.FPDF_PAGEOBJ_FORM:
			if d.formHasGraphics(obj.PageObject, depth+1, budget) {
				return true
			}
		case enums.FPDF_PAGEOBJ_PATH:
			mode, e := d.api.FPDFPath_GetDrawMode(&req.FPDFPath_GetDrawMode{PageObject: obj.PageObject})
			if e != nil {
				continue
			}
			visible := false
			if mode.FillMode != enums.FPDF_FILLMODE_NONE {
				if c, e := d.api.FPDFPageObj_GetFillColor(&req.FPDFPageObj_GetFillColor{PageObject: obj.PageObject}); e == nil {
					visible = c.FillColor.A > 0 && (c.FillColor.R < 250 || c.FillColor.G < 250 || c.FillColor.B < 250)
				}
			}
			if !visible && mode.Stroke {
				if c, e := d.api.FPDFPageObj_GetStrokeColor(&req.FPDFPageObj_GetStrokeColor{PageObject: obj.PageObject}); e == nil {
					visible = c.StrokeColor.A > 0 && (c.StrokeColor.R < 250 || c.StrokeColor.G < 250 || c.StrokeColor.B < 250)
				}
			}
			if visible {
				paths++
				if paths >= 2 {
					return true
				}
			}
		}
	}
	return false
}

// Horizontal paths below a table caption delimit its rows. Exclude them from prose.
func findTables(p *Page) {
	var captions, lines []float64
	for _, l := range p.Lines {
		if tableCaption.MatchString(l.Key) && l.Size < 13 {
			captions = append(captions, l.Y)
		}
	}
	for _, rect := range p.Rules {
		if rect[2]-rect[0] > .35*p.W {
			lines = append(lines, (rect[1]+rect[3])/2)
		}
	}
	sort.Float64s(lines)
	for i, y := range captions {
		limit := p.H - TOP + 5
		if i+1 < len(captions) {
			limit = captions[i+1]
		}
		start, end := sort.SearchFloat64s(lines, y), sort.SearchFloat64s(lines, limit)
		if end-start >= 2 && lines[start]-y <= 44 && lines[end-1]-lines[start] > 4 {
			p.Tables = append(p.Tables, [2]float64{lines[start], lines[end-1]})
		}
	}
}
func inspect(ctx context.Context, path string, bodyStart int, printCover bool, progress func(int, int)) (report *Report, doc *document, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("无法读取 PDF 数据，请重新导出")
		}
		if err != nil {
			doc.close()
			doc = nil
		}
	}()
	doc, err = openPDF(ctx, path)
	if err != nil {
		return
	}
	pages := make([]*Page, 0, doc.count)
	for n := 1; n <= doc.count; n++ {
		if err = ctx.Err(); err != nil {
			return
		}
		p, e := doc.read(n)
		if e != nil {
			err = fmt.Errorf("读取 PDF 第 %d 页失败　%w", n, e)
			return
		}
		pages = append(pages, p)
		if progress != nil {
			progress(n, doc.count)
		}
	}
	d, e := assemble(pages, bodyStart)
	if e != nil {
		err = e
		return
	}
	report = makeReport(path, d, printCover)
	return
}
func audit(path string, bodyStart int, printCover bool) (*Report, error) {
	r, d, e := inspect(context.Background(), path, bodyStart, printCover, nil)
	d.close()
	return r, e
}
