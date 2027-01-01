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
	for _, item := range items {
		if item.Name != "text" {
			return epubLine{}
		}
		if item.IsFn || item.IsSub || item.Fn.Href != "" {
			continue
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
	return line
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
