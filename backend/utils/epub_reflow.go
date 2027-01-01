package utils

import (
	"math"
	"strconv"
	"strings"
)

// Measure a physical line before rendering. Keep original inline spans,
// footnotes and anchors; only remove a paragraph boundary for soft wraps.
type epubLine struct {
	page                int
	y, width, x, end, h float64
	hardBreak           bool
}

func describeEpubLine(items []HtmlEle, width float64, page int, y float64) epubLine {
	var line epubLine
	allBold := true
	for _, item := range items {
		if item.Name == "image" && item.Class != "" && item.Alt != "" {
			if w, err := strconv.ParseFloat(item.Width, 64); err == nil && w < footNoteImgW {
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
			if strings.HasPrefix(item.Content, "　") || strings.HasPrefix(item.Content, "  ") {
				line.x += width * 0.03
			}
		}
		line.end = math.Max(line.end, x+w)
		line.hardBreak = line.hardBreak || item.Newline
	}
	// 独立粗体行可能是未列入目录的小标题，不能接到前一段或吞掉下一段。
	if allBold {
		return epubLine{}
	}
	return line
}

// Only compare the last and first rows of adjacent screens. Avoid deleting
// repeated text in the body or distinct lines at known different offsets.
func epubPageOverlap(a, b []HtmlEle) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	var text strings.Builder
	sameOffset := false
	for i, x := range a {
		y := b[i]
		if x.Name != y.Name || x.Content != y.Content || x.Alt != y.Alt ||
			x.Style != y.Style || x.ID != y.ID || x.AnchorName != y.AnchorName ||
			x.AnchorChapter != y.AnchorChapter || x.IsBold != y.IsBold || x.IsItalic != y.IsItalic {
			return false
		}
		if x.Name == "image" && (x.Alt == "" || x.Class != y.Class) {
			return false
		}
		if x.Offset != "" && y.Offset != "" && x.Offset != "0" && y.Offset != "0" {
			if x.Offset != y.Offset {
				return false
			}
			sameOffset = true
		}
		text.WriteString(x.Content)
	}
	n := len([]rune(strings.TrimSpace(text.String())))
	return n >= 6 || (sameOffset && n > 0)
}

func (a epubLine) continues(b epubLine) bool {
	if a.width <= 0 || a.width != b.width || a.hardBreak || math.Abs(a.h-b.h) > a.h*0.2 {
		return false
	}
	// A continuation starts at the left margin. An indent, short previous
	// line, centered heading or unusually large vertical gap starts a block.
	if b.x < 0 || b.x > b.width*0.105 || a.x > a.width*0.19 || a.x+3 < b.x {
		return false
	}
	if a.end < a.width-b.x-math.Max(a.width*0.035, a.h) {
		return false
	}
	return b.page == a.page+1 || (b.page == a.page && b.y > a.y && b.y-a.y <= a.h*2.3)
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
