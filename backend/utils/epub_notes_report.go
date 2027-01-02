package utils

import (
	"bytes"
	_ "embed"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

//go:embed epub_notes.html
var noteReportHTML string

var noteTemplate = template.Must(template.New("notes").Parse(noteReportHTML))

func writeNoteReport(output, title string, notes []noteReview) error {
	report := struct {
		Title                 string
		Total, Fixed, Pending int
		Items                 []noteReview
	}{Title: title, Total: len(notes)}
	for _, n := range notes {
		if len(n.Evidence) == 0 && len(n.Issues) == 0 {
			continue
		}
		if len(n.Evidence) > 0 {
			report.Fixed++
		}
		if len(n.Issues) > 0 {
			report.Pending++
		}
		report.Items = append(report.Items, n)
	}
	path := strings.TrimSuffix(output, filepath.Ext(output)) + "-脚注核对.html"
	if len(report.Items) == 0 {
		// A fresh, clean export should not leave a stale warning for this book.
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return nil
		}
	}
	var buf bytes.Buffer
	if err := noteTemplate.Execute(&buf, report); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(output), ".epub-notes-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = buf.WriteTo(tmp)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
