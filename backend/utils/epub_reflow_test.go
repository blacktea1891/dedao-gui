package utils

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestEpubReflow(t *testing.T) {
	t.Run("ScreenBoundaryAndNotes", checkScreenBoundaryAndNotes)
	t.Run("MixedTypography", checkMixedTypography)
	t.Run("SmallPrint", checkSmallPrint)
	t.Run("ByteOffsets", checkByteOffsets)
	t.Run("MultiRowOverlap", checkMultiRowOverlap)
	t.Run("AnnotatedOverlap", checkAnnotatedOverlap)
	t.Run("NoteContinuation", checkNoteContinuation)
	t.Run("NoteDigits", checkNoteDigits)
	t.Run("FootnoteAudit", checkFootnoteAudit)
	t.Run("FootnoteEvidence", checkFootnoteEvidence)
	last := HtmlEle{Name: "text", X: "888", Width: "16"}
	if wrappedNoteX(last, "90") != "904" || wrappedNoteX(last, "906") != "906" {
		t.Fatal("misplaced wrapped annotation")
	}
	if epubParagraphClass(epubLine{width: 1000}, "正文", 122, 1000, "") != ` class="dd-body"` ||
		epubParagraphClass(epubLine{}, "小标题", 90, 1000, "font-weight: bold") != ` class="dd-heading"` {
		t.Fatal("paragraph classification failed")
	}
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

func checkScreenBoundaryAndNotes(t *testing.T) {
	body := HtmlEle{Name: "text", Content: "这一行正文刚好排满一行", X: "90", Width: "820", Height: "20", Style: "font-size:16px"}
	heading := body
	heading.Content, heading.IsBold, heading.Width = "小标题", true, "48"
	note := HtmlEle{Name: "image", Class: "epub-footnote", Alt: "提示内容", Width: "11", Height: "11", X: "220", Href: "note.png"}
	tail := body
	tail.Content, tail.Width = "这句延续上页", "130"
	sc := &SvgContent{ChapterID: "test.xhtml"}
	pages := []chapterPage{
		{width: 1000, keys: []float64{10}, lineContent: map[float64][]HtmlEle{10: {body}}},
		{width: 1000, keys: []float64{10, 42, 74, 106, 138}, lineContent: map[float64][]HtmlEle{
			10: {body}, 42: {tail, note}, 74: {body}, 106: {heading}, 138: {tail, note},
		}},
	}
	got, _, err := OneByOneHtml(eBookTypeEpub, 1, sc, nil, pages)
	if err != nil || strings.Count(got, "</p>") != 4 || strings.Count(got, body.Content) != 2 || strings.Contains(got, "<aside") {
		t.Fatalf("incorrect page join or heading: %v %s", err, got)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	h := HtmlToEpub{doc: newEpubDoc("title", "author", "", kindleSafeCSS), notesFile: "notes.xhtml"}
	h.linkImageNotes(doc, sc.ChapterID)
	h.finishNotes()
	if len(h.notes) != 2 || !strings.Contains(h.doc.contentOPF(), `linear="no"`) ||
		doc.Find("p").Eq(2).Text() != "小标题" || strings.Contains(doc.Find("body").Text(), note.Alt) {
		t.Fatalf("notes or heading in body: %s", got)
	}
	for i, id := range []string{"dd-note-1", "dd-note-2"} {
		href, _ := doc.Find("sup a").Eq(i).Attr("href")
		if href != "notes.xhtml#"+id || !strings.Contains(h.notes[i], "test.xhtml#ref-"+id) {
			t.Errorf("broken note link: %s", href)
		}
	}
}

func checkMixedTypography(t *testing.T) {
	normal := HtmlEle{Name: "text", Content: "普通", Style: "font-family:'PingFang SC';font-size:16px;", X: "90", Width: "32", Height: "20"}
	bold := normal
	bold.Content, bold.IsBold, bold.Style = "重点", true, "font-weight:700;"
	italic := normal
	italic.Content, italic.IsItalic, italic.Style = "Book", true, "font-family:'FZKai-Z03';font-style:italic;"
	pages := []chapterPage{{width: 1000, keys: []float64{10}, lineContent: map[float64][]HtmlEle{10: {normal, bold, italic, normal, bold}}}}
	got, _, err := OneByOneHtml(eBookTypeEpub, 1, &SvgContent{ChapterID: "test.xhtml"}, nil, pages)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	h := HtmlToEpub{}
	h.sanitizeFontStyles(doc)
	if doc.Find("p").Text() != "普通重点Book普通重点" || doc.Find("b").Text() != "重点重点" ||
		doc.Find("i").Text() != "Book" || doc.Find("[style*='font-weight']").Text() != "重点重点" ||
		doc.Find("[style*='KaiTi']").Text() != "Book" || doc.Find("[style*='PingFang']").Length() != 0 {
		t.Fatal(got)
	}
}

func checkSmallPrint(t *testing.T) {
	body := HtmlEle{Name: "text", Content: "正文", Style: "font-size:16px", X: "122", Width: "680", Height: "20"}
	open := HtmlEle{Name: "text", Content: "（示例", Style: "font-size:13px", X: "802", Width: "98", Height: "15", IsSub: true}
	closeText := open
	closeText.X, closeText.Width, closeText.Content = "90", "52", "说明）"
	end := body
	end.X, end.Width, end.Content, end.Newline = "142", "100", "结束。", true
	dup := closeText
	dup.IsSub, dup.IsFn = false, true
	script := open
	script.Content = "2"
	pages := []chapterPage{
		{width: 1000, keys: []float64{10, 42}, lineContent: map[float64][]HtmlEle{
			10: {body, open}, 42: {closeText, end},
		}},
		{width: 1000, keys: []float64{10, 13, 44}, lineContent: map[float64][]HtmlEle{
			10: {dup}, 13: {end}, 44: {body, script},
		}},
	}
	render := func() *goquery.Document {
		got, _, err := OneByOneHtml(eBookTypeEpub, 1, &SvgContent{ChapterID: "test.xhtml"}, nil, pages)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(got))
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	doc := render()
	if doc.Find("p").Length() != 2 || doc.Find("p").First().Text() != "正文（示例说明）结束。" ||
		doc.Find("sub").Text() != "2" || doc.Find("sup").Length() != 0 ||
		!pages[0].lineContent[10][1].IsSub {
		t.Fatal(doc.Text())
	}
	pages = pages[:1]
	pages[0].lineContent[10][1].Content = "（Test"
	pages[0].lineContent[42][0].Content = "Name）"
	if got := render().Find("p").Text(); got != "正文（Test Name）结束。" {
		t.Fatal(got)
	}
	pages[0].lineContent[10][1].Newline = true
	if render().Find("p").Length() != 2 {
		t.Fatal("explicit line break lost")
	}
}

func checkByteOffsets(t *testing.T) {
	glyph := func(y, content, offset string, width int, hard bool) string {
		s := fixtureScreenText(90, width, "", y, content)
		s = strings.Replace(s, `offset="0" len="4"`, `offset="`+offset+`" len="3"`, 1)
		if !hard {
			s = strings.Replace(s, ` newline="true"`, "", 1)
		}
		return s
	}
	// Gap of 5 after a full line cannot override a true paragraph end.
	// Gap of 24 after a full line separates paragraphs even without newline.
	// Gap of 5 after a short line is a wrap across the screen boundary.
	sc := &SvgContent{ChapterID: "test.xhtml", Contents: []string{
		fixtureScreenPage(1000, glyph("10", "甲", "100", 820, true),
			glyph("42", "乙", "108", 820, false), glyph("74", "丙", "135", 400, false)),
		fixtureScreenPage(1000, glyph("10", "丁", "143", 200, true)),
	}}
	got, _, err := OneByOneHtml(eBookTypeEpub, 1, sc, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	paras := doc.Find("p")
	if paras.Length() != 3 || paras.Eq(0).Text() != "甲" || paras.Eq(1).Text() != "乙" || paras.Eq(2).Text() != "丙丁" {
		t.Fatal(got)
	}
	normal := HtmlEle{Name: "text", Content: "文", X: "90", Width: "820", Height: "20", Newline: true}
	script := HtmlEle{Name: "text", IsFn: true, Content: "1"}
	if !describeEpubLine([]HtmlEle{normal, script}, 1000, 0, 10).hardBreak {
		t.Fatal("lost newline before annotation")
	}
}

func checkMultiRowOverlap(t *testing.T) {
	row := func(y, s string) string {
		return fixtureScreenText(90, 200, "", y, s)
	}
	sc := &SvgContent{ChapterID: "test.xhtml", Contents: []string{
		fixtureScreenPage(1000, row("10", "前文"), row("42", "甲行"), row("74", "乙行")),
		fixtureScreenPage(1000, row("10", "甲行"), row("42", "乙行"), row("74", "后文")),
	}}
	got, _, err := OneByOneHtml(eBookTypeEpub, 1, sc, nil, nil)
	if err != nil || strings.Count(got, "</p>") != 4 || strings.Count(got, "甲行") != 1 ||
		strings.Count(got, "乙行") != 1 || !strings.Contains(got, "后文") {
		t.Fatalf("bad page overlap: %v %s", err, got)
	}
	line := HtmlEle{Name: "text", Content: "刻意重复的句子", Offset: "10"}
	other := line
	other.Offset = "25"
	if sameEpubRow([]HtmlEle{line}, []HtmlEle{other}, true) {
		t.Fatal("different byte positions merged")
	}
	other = line
	other.Fn.Href = "#another"
	if sameEpubRow([]HtmlEle{line}, []HtmlEle{other}, true) {
		t.Fatal("different note targets merged")
	}
}

func checkAnnotatedOverlap(t *testing.T) {
	text := HtmlEle{Name: "text", Content: "同一行正文的内容", Offset: "250", Len: "24", X: "90", Width: "800", Height: "20"}
	note := HtmlEle{Name: "image", Class: "epub-footnote", Alt: "资料摘录", Href: "note.png", Width: "11", Offset: "274"}
	page := func(row ...HtmlEle) chapterPage {
		return chapterPage{width: 1000, keys: []float64{10}, lineContent: map[float64][]HtmlEle{10: row}}
	}
	for _, pages := range [][]chapterPage{
		{page(text, note), page(text)},
		{page(text), page(text, note)},
		{page(text), page(text), page(text, note)},
		{page(text, note, text), page(text, text)},
	} {
		originalLen := len(pages[0].lineContent[10])
		got, _, err := OneByOneHtml(eBookTypeEpub, 1, &SvgContent{ChapterID: "test.xhtml"}, nil, pages)
		if err != nil || strings.Count(got, "</p>") != 1 || strings.Count(got, "<sup>") != 1 || len(pages[0].lineContent[10]) != originalLen {
			t.Fatalf("overlap lost note or modified input: %v %s", err, got)
		}
	}
	for _, offset := range []string{"350", ""} {
		other := text
		other.Offset = offset
		if epubOverlapCount(page(text, note), page(other)) != 0 {
			t.Fatal("unrelated repetitions merged")
		}
	}
	other := note
	other.Alt = "另一条注释"
	if epubOverlapCount(page(text, note), page(text, other)) != 0 {
		t.Fatal("conflicting notes merged")
	}
	other.Class = "illustration"
	if epubOverlapCount(page(text, other), page(text)) != 0 {
		t.Fatal("illustration lost")
	}
	// The same marker wraps to the next screen. Its source position, not
	// its wording (e.g. two separate notes saying 同上), identifies it.
	tail := text
	tail.Content, tail.Offset, tail.X = "。接下来的句子", "600", "113"
	pg := page(text, note)
	pg.keys = append(pg.keys, 42)
	pg.lineContent[42] = []HtmlEle{tail}
	got, _, err := OneByOneHtml(eBookTypeEpub, 1, &SvgContent{ChapterID: "test.xhtml"}, nil, []chapterPage{pg, page(note, tail)})
	if err != nil || strings.Count(got, "<sup>") != 1 || strings.Count(got, "</p>") != 1 || strings.Count(got, tail.Content) != 1 {
		t.Fatalf("wrapped note: %v %s", err, got)
	}
}

func checkNoteContinuation(t *testing.T) {
	note := HtmlEle{Name: "image", Class: "epub-footnote", Alt: "注释", Width: "11", Offset: "200"}
	for _, tc := range []struct {
		end, next, x, width string
		hard, want          bool
	}{
		{"前文", "。下句", "113", "820", false, true},
		{"前文", "与后文", "90", "797", false, true},
		{"前文。", "下一段", "90", "797", false, false},
		{"前文。”", "下一段", "90", "797", false, false},
		{"前文", "另起一段", "122", "820", false, false},
		{"短句", "另起一段", "90", "160", false, false},
		{"保留换段", "。下句", "113", "820", true, false},
	} {
		a := HtmlEle{Name: "text", Content: tc.end, X: "90", Width: tc.width, Height: "20", Offset: "194", Len: "6", Newline: tc.hard}
		b := HtmlEle{Name: "text", Content: tc.next, X: tc.x, Width: "300", Height: "20", Offset: "450", Len: "9"}
		before := describeEpubLine([]HtmlEle{a, note}, 1000, 0, 10)
		after := describeEpubLine([]HtmlEle{b}, 1000, 0, 42)
		if before.continues(after) != tc.want {
			t.Errorf("unexpected wrap: %+v", tc)
		}
	}
}

func checkNoteDigits(t *testing.T) {
	const original = "1．1928年1月11日，第101—111页。2013年，编号101。"
	sc := &SvgContent{ChapterID: "digits.xhtml", Contents: []string{fixtureScreenPage(1000,
		fixtureScreenText(90, 300, "", "100", "资料来源"),
		`<image x="390" y="100" width="11" height="11" offset="102" class="epub-footnote" alt="`+original+`" href="note.png"/>`)}}
	got, _, err := OneByOneHtml(eBookTypeEpub, 1, sc, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	h := HtmlToEpub{notesFile: "notes.xhtml"}
	h.linkImageNotes(doc, sc.ChapterID)
	title, _ := doc.Find("a.duokan-footnote").Attr("title")
	if title != original || len(h.notes) != 1 || !strings.Contains(h.notes[0], original) {
		t.Fatalf("changed digits: %q %v", title, h.notes)
	}
}
