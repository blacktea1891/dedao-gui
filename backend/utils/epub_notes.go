package utils

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
)

// Numeric damage has been observed in image alt text before EPUB conversion.
// A missing ordinal is only a hypothesis. Never synthesize a number from it.
type noteReview struct {
	Number, Local                    int
	Chapter, Context, Original, Text string
	Evidence                         []string
	Issues                           []string
}

func eachImageNote(doc *goquery.Document, visit func(*goquery.Selection, string)) {
	doc.Find("a.duokan-footnote").Each(func(_ int, a *goquery.Selection) {
		if s, _ := a.Find("img").First().Attr("zy-footnote"); s != "" {
			visit(a, s)
		}
	})
}

// Read only chapters with inline notes. Retain small text snippets, not the
// DOM, and build the evidence index before editing any chapter.
func reviewImageNotes(chapters []HtmlContent) ([]noteReview, error) {
	var notes []noteReview
	for _, ch := range chapters {
		if ch.ChapterID == "cover.xhtml" || !strings.Contains(ch.Content, "duokan-footnote") {
			continue
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(ch.Content))
		if err != nil {
			return nil, err
		}
		local := 0
		eachImageNote(doc, func(a *goquery.Selection, s string) {
			local++
			// Use the containing paragraph, never an unrelated chapter's date.
			ctx := a.Closest("p").First().Text()
			notes = append(notes, noteReview{Number: len(notes) + 1, Local: local, Chapter: ch.ChapterID, Original: s, Text: s, Context: ctx})
		})
	}
	auditNotes(notes)
	return notes, nil
}

var (
	noteParts     = regexp.MustCompile(`[^。；;\n]+`)
	noteDigits    = regexp.MustCompile(`[0-9]+`)
	noteYear      = regexp.MustCompile(`[0-9]+年(?:[0-9]{0,2}月(?:[0-9]{0,2}日)?)?`)
	noteRange     = regexp.MustCompile(`([0-9]+)[—–-]([0-9]+)`)
	notePageRange = regexp.MustCompile(`(?:第|pp?\.\s*)([0-9]+)[—–-]([0-9]+)`)
	noteEmpty     = regexp.MustCompile(`第(?:页|期|版|卷|[—–-][0-9]+页|[0-9]+[—–-]页)|(?:^|[\s,，])(?:pp?|Vol|No)\.\s*[.,;，。]|年(?:月|日)|月(?:0)?日|年0月`)
	noteShortDate = regexp.MustCompile(`(?:^|[^0-9])([0-9]{3}年|[0-9]{1,2}年[0-9]{1,2}月|[0-9]{1,3}—[12][0-9]{3}[）)]|[12][0-9]{3}[–—-][0-9]{1,3}[)）\s]|[0-9]{1,3}[–—-][0-9]{3}[）)]|[0-9]{1,3}年[，,]第|[0-9]{3}\)(?:,|:)|[0-9]{3} as a |0世纪初期)`)
	noteInterview = regexp.MustCompile(`([\p{Han}]{2,5})，([0-9]{2,4}年[0-9]{1,2}月[0-9]{1,2}日)[^。；]{0,12}访谈`)
	noteVenue     = regexp.MustCompile(`《[^《》]+》`)
)

func noteIssues(s string) []string {
	var issues []string
	if m := noteEmpty.FindString(s); m != "" {
		issues = append(issues, "日期、卷期或页码有空缺  "+m)
	}
	if m := noteShortDate.FindStringSubmatch(s); m != nil {
		issues = append(issues, "年份或年代位数可疑  "+m[1])
	}
	for _, r := range notePageRange.FindAllStringSubmatch(s, -1) {
		lo, _ := strconv.Atoi(r[1])
		hi, _ := strconv.Atoi(r[2])
		if lo > hi || hi-lo > 150 && len(r[1]) < len(r[2]) {
			issues = append(issues, "页码范围可疑 "+r[0])
			break
		}
	}
	return issues
}

type noteSource struct {
	text   string
	number int
}
type noteIndex map[string][]noteSource

func citationKey(s string) string {
	return noteDigits.ReplaceAllString(citationText(s), "")
}

func citationText(s string) string {
	return strings.TrimLeft(strings.TrimSpace(s), "．.")
}

// Short phrases such as "同上" don't identify a work.
func strongCitation(s string) bool {
	count := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			count++
			if count >= 8 {
				return true
			}
		}
	}
	return false
}

func auditNotes(notes []noteReview) {
	cites, ranges, interviews := noteIndex{}, noteIndex{}, noteIndex{}
	for _, n := range notes {
		for _, m := range noteInterview.FindAllStringSubmatch(n.Original, -1) {
			if strings.Index(m[2], "年") == 4 {
				interviews[m[1]] = append(interviews[m[1]], noteSource{m[2], n.Number})
			}
		}
		for _, part := range noteParts.FindAllString(n.Original, -1) {
			key := citationKey(part)
			if !strongCitation(key) {
				continue
			}
			if len(noteIssues(part)) == 0 {
				cites[key] = append(cites[key], noteSource{citationText(part), n.Number})
			}
			for _, m := range noteRange.FindAllStringSubmatchIndex(part, -1) {
				key := citationText(part[:m[0]])
				if strongCitation(key) && m[3]-m[2] == 4 && m[5]-m[4] == 4 {
					ranges[key] = append(ranges[key], noteSource{part[m[2]:m[3]] + "-" + part[m[4]:m[5]], n.Number})
				}
			}
		}
	}
	for i := range notes {
		n := &notes[i]
		n.Text = n.Original
		n.Evidence, n.Issues = nil, nil
		if len(noteIssues(n.Original)) == 0 {
			continue
		}
		ord := strconv.Itoa(n.Local)
		if !strings.Contains(n.Original, ord) {
			n.Text = noteParts.ReplaceAllStringFunc(n.Original, func(part string) string {
				if len(noteIssues(part)) == 0 {
					return part
				}
				core := citationText(part)
				if end := strings.LastIndex(core, "页，"); end >= 0 {
					core = core[:end+len("页")]
				}
				if src, ok := uniqueSource(cites[citationKey(core)], n.Number, core, ord); ok && len(noteIssues(core)) > 0 {
					n.Evidence = append(n.Evidence, fmt.Sprintf("第 %d 条有完整同文引注", src.number))
					return strings.Replace(part, core, src.text, 1)
				} else if src.number != 0 {
					return part // Conflicting citations override weaker paragraph evidence.
				}
				if m := noteRange.FindStringSubmatchIndex(part); m != nil && m[3]-m[2] == 4 && m[5]-m[4] < 4 {
					key := citationText(part[:m[0]])
					old := part[m[2]:m[3]] + "-" + part[m[4]:m[5]]
					if src, ok := uniqueSource(ranges[key], n.Number, old, ord); ok {
						n.Evidence = append(n.Evidence, fmt.Sprintf("第 %d 条同名引文的年代范围", src.number))
						return part[:m[4]] + src.text[5:] + part[m[5]:]
					}
				}
				if m := noteInterview.FindStringSubmatch(part); m != nil {
					if src, ok := uniqueSource(interviews[m[1]], n.Number, m[2], ord); ok {
						n.Evidence = append(n.Evidence, fmt.Sprintf("第 %d 条同一受访者的访谈日期", src.number))
						part = strings.Replace(part, m[0], strings.Replace(m[0], m[2], src.text, 1), 1)
					} else if src.number != 0 {
						return part
					}
				}
				return n.repairDates(part, ord)
			})
			// A repair may only reinsert the missing chapter-local number.
			if strings.ReplaceAll(n.Text, ord, "") != n.Original {
				n.Text, n.Evidence = n.Original, nil
			}
		}
		n.Issues = noteIssues(n.Text)
	}
}

// A nonzero result with ok=false denotes conflicting original sources.
func uniqueSource(list []noteSource, number int, damaged, ord string) (noteSource, bool) {
	var found noteSource
	for _, src := range list {
		if src.number == number || src.text == damaged || strings.ReplaceAll(src.text, ord, "") != damaged {
			continue
		}
		if found.text != "" && src.text != found.text {
			return found, false
		}
		if found.number == 0 {
			found = src
		}
	}
	return found, found.text != ""
}

func (n *noteReview) repairDates(part, ord string) string {
	dates := noteYear.FindAllString(n.Context, -1)
	return noteYear.ReplaceAllStringFunc(part, func(old string) string {
		year, rest, _ := strings.Cut(old, "年")
		if len(year) > 3 || len(year) < 2 || len(year) == 2 && !strings.Contains(rest, "月") {
			return old
		}
		choices := map[string]bool{}
		for _, date := range dates {
			y, _, _ := strings.Cut(date, "年")
			if len(y) != 4 || strings.ReplaceAll(y, ord, "") != year {
				continue
			}
			full := y + "年" + rest
			switch {
			case strings.Contains(rest, "日") && strings.HasSuffix(date, "日") && strings.ReplaceAll(date, ord, "") == old:
				choices[date] = true
			case strings.HasSuffix(rest, "日") && !noteEmpty.MatchString(old) && strings.Contains(n.Context, rest) && sameNoteVenue(part, n.Context):
				choices[full] = true
			case rest == "" && len(year) == 3 && (strings.Contains(part, old+"报章") || sameNoteVenue(part, n.Context)):
				choices[full] = true
			}
		}
		if len(choices) == 1 {
			for replacement := range choices {
				if strings.ReplaceAll(replacement, ord, "") != old {
					return old
				}
				label := "同段正文日期 " + replacement
				if !slices.Contains(n.Evidence, label) {
					n.Evidence = append(n.Evidence, label)
				}
				return replacement
			}
		}
		return old
	})
}

func sameNoteVenue(part, paragraph string) bool {
	for _, s := range noteVenue.FindAllString(part, -1) {
		if strings.Contains(paragraph, s) {
			return true
		}
	}
	return false
}
