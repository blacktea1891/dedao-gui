package utils

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var smallPrint = regexp.MustCompile(`(?i)font-size\s*:\s*1[123]px\b`)

// The SVG parser marks individual small glyphs as scripts. A parenthetical
// run spanning a screen line still occupies width and shares the baseline.
// Work on copies so EPUB corrections cannot change PDF or HTML rendering.
func normalizeEpubRows(pages []chapterPage) []chapterPage {
	out := append([]chapterPage(nil), pages...)
	for pi, pg := range pages {
		rows := make(map[float64][]HtmlEle, len(pg.keys))
		keys := make([]float64, 0, len(pg.keys))
		for _, y := range pg.keys {
			row := pg.lineContent[y]
			copied := false
			for i := 0; i < len(row); {
				if !smallInlineText(row[i]) {
					i++
					continue
				}
				j := i
				var run strings.Builder
				for j < len(row) && smallInlineText(row[j]) {
					run.WriteString(row[j].Content)
					j++
				}
				if strings.ContainsAny(run.String(), "（）()") {
					if !copied {
						row = append([]HtmlEle(nil), row...)
						copied = true
					}
					for k := i; k < j; k++ {
						row[k].IsSub, row[k].IsFn = false, false
					}
				}
				i = j
			}
			// At page top the leading small run and its main text may
			// have slightly different baselines. Restore one physical row
			// before comparing adjacent screens for overlap.
			if len(keys) > 0 && len(row) > 0 {
				last := keys[len(keys)-1]
				before := rows[last]
				if y-last <= 4 && len(before) > 0 && canAlignEpubRows(before, row) {
					rows[last] = append(append([]HtmlEle(nil), before...), row...)
					continue
				}
			}
			keys = append(keys, y)
			rows[y] = row
		}
		out[pi].keys, out[pi].lineContent = keys, rows
	}
	return out
}

func smallInlineText(e HtmlEle) bool {
	return e.Name == "text" && e.Fn.Href == "" && e.AnchorName == "" &&
		(strings.Contains(e.Style, "11px") || strings.Contains(e.Style, "12px") || strings.Contains(e.Style, "13px")) &&
		smallPrint.MatchString(e.Style)
}

func canAlignEpubRows(a, b []HtmlEle) bool {
	last, next := a[len(a)-1], b[0]
	if !smallInlineText(last) || last.Newline || next.Name != "text" || next.ID != "" ||
		!strings.HasSuffix(last.Content, "）") && !strings.HasSuffix(last.Content, ")") {
		return false
	}
	x, err1 := strconv.ParseFloat(last.X, 64)
	w, err2 := strconv.ParseFloat(last.Width, 64)
	left, err3 := strconv.ParseFloat(next.X, 64)
	return err1 == nil && err2 == nil && err3 == nil && w > 0 && math.Abs(left-x-w) <= 4
}

// Measure a physical line before rendering. Keep original inline spans,
// footnotes and anchors; only remove a paragraph boundary for soft wraps.
type epubLine struct {
	page                                    int
	y, width, x, end, h                     float64
	hardBreak                               bool
	startByte, endByte                      float64
	hasStart, hasEnd                        bool
	startsSmall, endsSmall                  bool
	first, last                             byte
	trailingNote, closingPunct, sentenceEnd bool
}

func describeEpubLine(items []HtmlEle, width float64, page int, y float64) epubLine {
	var line epubLine
	var text strings.Builder
	allBold := true
	for _, item := range items {
		if item.Name == "image" && item.Class != "" && item.Alt != "" {
			if w, err := strconv.ParseFloat(item.Width, 64); err == nil && w < footNoteImgW {
				line.trailingNote = line.width > 0 && epubNoteImage(item)
				continue // 行内脚注不应断开正文
			}
		}
		if item.Name != "text" {
			return epubLine{}
		}
		if item.IsFn || item.IsSub || item.Fn.Href != "" {
			continue
		}
		if strings.TrimSpace(item.Content) != "" && !item.IsBold {
			allBold = false
		}
		x, _ := strconv.ParseFloat(item.X, 64)
		w, _ := strconv.ParseFloat(item.Width, 64)
		h, _ := strconv.ParseFloat(item.Height, 64)
		if h <= 0 || w <= 0 {
			return epubLine{}
		}
		if line.width == 0 {
			line = epubLine{page: page, y: y, width: width, x: x, h: h}
			line.startByte, line.hasStart = epubOffset(item)
			if strings.HasPrefix(item.Content, "　") || strings.HasPrefix(item.Content, "  ") {
				line.x += width * 0.03
			}
		}
		if item.Content != "&nbsp;" && strings.TrimSpace(item.Content) != "" {
			line.trailingNote = false
			text.WriteString(item.Content)
		}
		if len(item.Content) > 0 {
			if line.first == 0 {
				line.first, line.startsSmall = item.Content[0], smallInlineText(item)
			}
			line.last, line.endsSmall = item.Content[len(item.Content)-1], smallInlineText(item)
		}
		line.h = math.Max(line.h, h)
		line.end = math.Max(line.end, x+w)
		// Only the last normal glyph carries the block boundary. Trailing
		// footnotes, scripts and inline icons were skipped above.
		line.hardBreak = item.Newline
		offset, ok := epubOffset(item)
		length, err := strconv.ParseFloat(item.Len, 64)
		line.hasEnd = ok && err == nil && length > 0 && !math.IsInf(length, 0)
		line.endByte = offset + length
	}
	// 独立粗体行可能是未列入目录的小标题，不能接到前一段或吞掉下一段。
	if allBold {
		return epubLine{}
	}
	plain := strings.TrimSpace(text.String())
	if plain != "" {
		line.closingPunct = strings.IndexAny(plain, "。！？；，、：,.!?;:）】》」』”’") == 0
		end := strings.TrimRight(plain, "）】》」』”’")
		last, _ := utf8.DecodeLastRuneInString(end)
		line.sentenceEnd = strings.ContainsRune("。！？；….!?;", last)
	}
	return line
}

func epubOffset(item HtmlEle) (float64, bool) {
	if item.inheritedOffset || item.Offset == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(item.Offset, 64)
	return value, err == nil && value >= 0 && !math.IsInf(value, 0)
}

// Compare screens from the end so a note seen only on the last of three
// copies survives. normalizeEpubRows gives us private row maps.
func reconcileEpubScreens(pages []chapterPage) []int {
	skip := make([]int, len(pages))
	for i := len(pages) - 1; i > 0; i-- {
		prev, cur := pages[i-1], pages[i]
		n := epubOverlapCount(prev, cur)
		skip[i] = n
		for j := 0; j < n; j++ {
			y := prev.keys[len(prev.keys)-n+j]
			row := cur.lineContent[cur.keys[j]]
			if len(row) > len(prev.lineContent[y]) {
				prev.lineContent[y] = row
			}
		}
	}
	// A wrapped marker can appear both at the preceding line's end and
	// at the start of the surviving row. Only collapse the same source ID.
	var last HtmlEle
	for i, p := range pages {
		for _, y := range p.keys[skip[i]:] {
			row := p.lineContent[y]
			if len(row) == 0 {
				continue
			}
			if len(row) > 1 && epubNoteImage(row[0]) && epubNoteImage(last) &&
				last.Alt == row[0].Alt && last.ID == row[0].ID && last.Href == row[0].Href {
				a, ok := epubOffset(last)
				b, valid := epubOffset(row[0])
				if ok && valid && a > 0 && a == b {
					row = row[1:]
					p.lineContent[y] = row
				}
			}
			last = row[len(row)-1]
		}
	}
	return skip
}

func epubNoteImage(e HtmlEle) bool {
	if e.Name != "image" || e.Alt == "" || !strings.Contains(" "+e.Class+" ", " epub-footnote ") {
		return false
	}
	w, err := strconv.ParseFloat(e.Width, 64)
	return err == nil && w > 0 && w < footNoteImgW
}

// One screen can omit the inline notes of an otherwise identical row.
// Require matching source positions, not just matching words. Never choose
// between conflicting notes or remove an ordinary illustration.
func sameEpubAnnotatedRow(a, b []HtmlEle) bool {
	if len(a) == len(b) {
		return false
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(b) == 0 || !slices.ContainsFunc(a, epubNoteImage) {
		return false
	}
	var plain []HtmlEle
	for _, x := range a {
		if epubNoteImage(x) {
			continue
		}
		if x.Name != "text" || len(plain) >= len(b) {
			return false
		}
		y := b[len(plain)]
		left, ok := epubOffset(x)
		right, valid := epubOffset(y)
		if !ok || !valid || left != right || left <= 0 {
			return false
		}
		plain = append(plain, x)
	}
	return sameEpubRow(plain, b, false)
}

// Only a complete suffix/prefix match may remove rows.
func epubOverlapCount(prev, cur chapterPage) int {
	for n := min(len(prev.keys), len(cur.keys)); n > 0; n-- {
		match := true
		for k := 0; k < n; k++ {
			a := prev.lineContent[prev.keys[len(prev.keys)-n+k]]
			b := cur.lineContent[cur.keys[k]]
			if !sameEpubRow(a, b, n > 1) && !sameEpubAnnotatedRow(a, b) {
				match = false
				break
			}
		}
		if match {
			return n
		}
	}
	return 0
}

func sameEpubRow(a, b []HtmlEle, multi bool) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	var text strings.Builder
	sameOffset := false
	for i, x := range a {
		y := b[i]
		if x.Name != y.Name || x.Content != y.Content || x.Alt != y.Alt ||
			x.Style != y.Style || x.ID != y.ID || x.AnchorName != y.AnchorName ||
			x.AnchorChapter != y.AnchorChapter || x.IsBold != y.IsBold || x.IsItalic != y.IsItalic ||
			x.IsFn != y.IsFn || x.IsSub != y.IsSub || x.Fn.Href != y.Fn.Href || x.Href != y.Href {
			return false
		}
		if x.Name == "image" && (x.Alt == "" || x.Class != y.Class) {
			return false
		}
		left, okLeft := epubOffset(x)
		right, okRight := epubOffset(y)
		if okLeft && okRight {
			if left != right {
				return false
			}
			sameOffset = sameOffset || left > 0
		}
		text.WriteString(x.Content)
	}
	n := len([]rune(strings.TrimSpace(text.String())))
	return n > 0 && (multi || n >= 6 || sameOffset)
}

// dedao-dl 28b8e41: observed byte gaps are 5 on wraps and >=24 on
// separate paragraphs. The layout check remains a fallback for older SVG.
const wrapGapContinuationMax = 12

func (a epubLine) continues(b epubLine) bool {
	smallWrap := a.endsSmall && b.startsSmall
	if a.width <= 0 || a.width != b.width || a.hardBreak || (!smallWrap && math.Abs(a.h-b.h) > a.h*0.2) {
		return false
	}
	// A continuation starts at the left margin. An indent, short previous
	// line, centered heading or unusually large vertical gap starts a block.
	// A wrapped footnote takes up the left margin before punctuation.
	// Never treat an ordinary indented paragraph as a continuation.
	notePunctuation := a.trailingNote && b.closingPunct && b.x <= b.width*0.125
	if b.x < 0 || a.x > a.width*0.19 || (!notePunctuation && (b.x > b.width*0.105 || a.x+3 < b.x)) {
		return false
	}
	if b.page != a.page+1 && !(b.page == a.page && b.y > a.y && b.y-a.y <= a.h*2.3) {
		return false
	}
	// A note can occupy hundreds of source bytes. The gap after the
	// last normal glyph then measures the annotation, not a paragraph.
	if notePunctuation {
		return true
	}
	if a.trailingNote && !a.sentenceEnd && a.end >= a.width-b.x-math.Max(a.width*0.035, a.h) {
		return true
	}
	// Offsets that reset across screens or are absent cannot prove a wrap.
	if a.hasEnd && b.hasStart && b.startByte >= a.endByte {
		return b.startByte-a.endByte <= wrapGapContinuationMax
	}
	slack := math.Max(a.width*0.035, a.h)
	if smallWrap && asciiLetter(b.first) {
		// A whole Latin word may have moved to the next physical row.
		slack = math.Max(slack, a.width*0.12)
	}
	return a.end >= a.width-b.x-slack
}

func asciiLetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func wrappedNoteX(last HtmlEle, x string) string {
	left, err := strconv.ParseFloat(last.X, 64)
	pos, err2 := strconv.ParseFloat(x, 64)
	width, _ := strconv.ParseFloat(last.Width, 64)
	if last.Name != "text" || err != nil || err2 != nil || pos >= left || width <= 0 {
		return x
	}
	return strconv.FormatFloat(left+width, 'f', -1, 64)
}

func epubParagraphClass(line epubLine, content string, x, width float64, style string) string {
	t := strings.TrimSpace(content)
	if strings.Contains(strings.ReplaceAll(style, " ", ""), "font-weight:bold") && line.width == 0 {
		return ` class="dd-heading"`
	}
	if strings.HasPrefix(t, "——") && x > width*0.45 {
		return ` class="dd-credit"`
	}
	if strings.HasPrefix(t, "资料来源：") || strings.HasPrefix(t, "数据来源：") || strings.HasPrefix(t, "注：") {
		return ` class="dd-source"`
	}
	if line.width > 0 && width < 3000 && x >= width*0.11 && x <= width*0.145 &&
		!strings.HasPrefix(content, "　") && !strings.HasPrefix(content, "  ") {
		return ` class="dd-body"`
	}
	return ""
}
