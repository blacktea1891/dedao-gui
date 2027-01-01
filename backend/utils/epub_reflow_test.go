package utils

import (
	"strings"
	"testing"
)

func TestEpubReflow(t *testing.T) {
	line := func(x, width int, y, content string, hard bool) string {
		s := strings.Replace(fixtureScreenText(x, width, "", y, content), `len="4"`, `len="18"`, 1)
		if !hard {
			s = strings.Replace(s, `newline="true"`, `newline="false"`, 1)
		}
		return s
	}
	first := line(122, 780, "100", "开头缩进但这一行并没有结束", false)
	next := line(90, 815, "132", "这是接下来的正文末尾跨页", false)
	end := line(90, 160, "30", "接上页。", true)
	sc := &SvgContent{ChapterID: "chapter", Contents: []string{
		fixtureScreenPage(1000, first, next),
		fixtureScreenPage(1000, end,
			line(90, 820, "62", "明确指定应该换行的内容", true),
			line(90, 820, "94", "另一段正文", false),
			line(122, 700, "126", "另起一段有缩进", false),
			line(90, 120, "158", "短句。", false)),
	}}
	for format, want := range map[string]int{eBookTypeEpub: 5, eBookTypePdf: 7} {
		got, _, err := OneByOneHtml(format, 1, sc, nil, nil)
		if err != nil || strings.Count(got, "</p>") != want || strings.Count(got, "</html>") != 1 {
			t.Fatalf("%s: err=%v, want %d paragraphs: %s", format, err, want, got)
		}
		for _, fragment := range []string{"开头缩进", "接下来的正文", "接上页。", "短句。"} {
			if strings.Count(got, fragment) != 1 {
				t.Fatalf("lost or repeated %s", fragment)
			}
		}
	}
}
