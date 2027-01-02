package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func checkFootnoteAudit(t *testing.T) {
	const broken = "．《测试报纸的完整标题》，《样报》928年2月6日，第4页。"
	const good = "．《测试报纸的完整标题》，《样报》1928年12月16日，第41页。"
	chapter := func(id, body, foot string) HtmlContent {
		return HtmlContent{ChapterID: id, Content: `<html><body><p>` + body + `<sup><a class="duokan-footnote"><img zy-footnote="` + foot + `"/></a></sup></p></body></html>`}
	}
	h := HtmlToEpub{EpubOptions: EpubOptions{Output: filepath.Join(t.TempDir(), "sample.epub"), Title: "<示例>", HTML: []HtmlContent{
		chapter("a", "第一段", broken),
		chapter("b", "第二段", "．另见第页。&lt;script&gt;test()&lt;/script&gt;"),
		chapter("c", "第三段", good),
	}}}
	if err := h.Run(); err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(h.doc.chapters[0].content))
	if err != nil {
		t.Fatal(err)
	}
	a := doc.Find("a.duokan-footnote")
	title, _ := a.Attr("title")
	attr, _ := a.Find("img").Attr("zy-footnote")
	if title != good || attr != good || !strings.Contains(h.notes[0], good) || !strings.Contains(h.notes[0], `href="a#ref-dd-note-1"`) || doc.Find("p").Text() != "第一段" {
		t.Fatal(h.notes[0])
	}
	if len(h.notes) != 3 || !strings.Contains(h.notes[1], "另见第页") || len(h.review[1].Issues) == 0 || h.review[1].Local != 1 {
		t.Fatal(h.review)
	}
	file := filepath.Join(filepath.Dir(h.Output), "sample-脚注核对.html")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	report := string(raw)
	if !strings.Contains(report, broken) || !strings.Contains(report, good) || !strings.Contains(report, "第 3 条") || strings.Contains(report, "<script>test()") || !strings.Contains(report, "&lt;示例&gt;") {
		t.Fatal("missing or unsafe review")
	}
	// Equally plausible dates, differing only in the position of a missing 1.
	h.HTML = append(h.HTML, chapter("d", "第四段", strings.Replace(good, "12月16日", "12月6日", 1)))
	review, err := reviewImageNotes(h.HTML)
	if err != nil || review[0].Text != broken || len(review[0].Issues) == 0 {
		t.Fatal("conflicting evidence must stay pending", review, err)
	}
}

func checkFootnoteEvidence(t *testing.T) {
	t.Run("IndependentFields", func(t *testing.T) {
		ns := []noteReview{
			{Number: 1, Local: 1, Original: "．于975年月30日完成（李小江，203年7月9日访谈）。见第页。", Context: "1975年11月30日完成。"},
			{Number: 2, Local: 2, Original: "．李小江，2013年7月9日与作者访谈。"},
		}
		auditNotes(ns)
		if ns[0].Text != "．于1975年11月30日完成（李小江，2013年7月9日访谈）。见第页。" || len(ns[0].Issues) == 0 || len(ns[0].Evidence) != 2 {
			t.Fatalf("missing partial correction or unresolved page: %+v", ns[0])
		}
	})
	for _, tt := range []struct {
		note, body, want string
		pending          bool
	}{
		{"．《样报》928年4月5日。", "《样报》1928年4月5日刊登。", "．《样报》1928年4月5日。", false},
		{"．《样报》928年4月5日。", "《样报》1928年首发，另有1928年4月6日的报道。", "", true},
		{"．据报道，975年月30日。另见第页。", "资料写于1975年11月30日。", "．据报道，1975年11月30日。另见第页。", true},
		{"．据报道，975年月30日。", "1975年1月30日及1975年11月30日。", "", true},
		{"．《其他报》928年4月5日。", "1975年11月30日。", "", true},
		{"．现有1个编号，另有928年4月5日。", "1928年4月5日。", "", true},
		{"．第79—页。", "上下文中有很多数字，如80。", "", true},
		{"．参见第123—12页。", "", "", true},
		{"．2020年出版，第25—26页。", "", "", false},
		{"．比例为2.5%，2013年11月1日。", "", "", false},
	} {
		ns := []noteReview{{Number: 1, Local: 1, Original: tt.note, Text: tt.note, Context: tt.body}}
		auditNotes(ns)
		if tt.want == "" {
			tt.want = tt.note
		}
		if ns[0].Text != tt.want || (len(ns[0].Issues) > 0) != tt.pending {
			t.Errorf("%+v got %+v", tt, ns)
		}
	}
	clean := filepath.Join(t.TempDir(), "clean.epub")
	if err := writeNoteReport(clean, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(strings.TrimSuffix(clean, ".epub") + "-脚注核对.html"); !os.IsNotExist(err) {
		t.Fatal("unexpected report")
	}
}
