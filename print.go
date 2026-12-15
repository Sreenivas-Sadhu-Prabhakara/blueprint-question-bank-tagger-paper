package main

import (
	"fmt"
	"html/template"
	"net/http"

	"github.com/sreenivas-sadhu-prabhakara/blueprint-question-bank-tagger-paper/internal/qbank"
)

// printer renders the two printable sheets: the candidate's paper and the
// answer key.
//
// They are two templates fed two different types. The paper template is given
// a qbank.StudentPaper, which has no field an answer could travel in, so no
// template mistake can print the key on the candidate's sheet. The key
// template is given the key.
type printer struct {
	templates *template.Template
}

func newPrinter() (*printer, error) {
	t, err := template.ParseFS(templateFiles, "templates/*.gohtml")
	if err != nil {
		return nil, fmt.Errorf("could not read the printable sheets: %w", err)
	}
	return &printer{templates: t}, nil
}

type paperPage struct {
	Centre string
	Paper  qbank.StudentPaper
}

type keyPage struct {
	Centre     string
	Paper      qbank.Paper
	Key        []qbank.KeyEntry
	Coverage   []qbank.CoverageRow
	Broken     []string
	TotalMarks int
}

func (p *printer) paper(w http.ResponseWriter, paper qbank.Paper, centre string) {
	p.render(w, "paper.gohtml", paperPage{Centre: centre, Paper: paper.ForStudents()})
}

func (p *printer) key(w http.ResponseWriter, paper qbank.Paper, centre string) {
	p.render(w, "key.gohtml", keyPage{
		Centre:     centre,
		Paper:      paper,
		Key:        paper.Key(),
		Coverage:   paper.Coverage(),
		Broken:     paper.KeyBroken(),
		TotalMarks: paper.TotalMarks(),
	})
}

func (p *printer) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// A failed render has already sent its status line, so all it can do is
	// stop. The browser shows a truncated page, which is loud, and nothing
	// has been changed.
	if err := p.templates.ExecuteTemplate(w, name, data); err != nil {
		fmt.Fprintf(w, "\n<p><strong>This sheet could not be finished: %s</strong></p>\n", template.HTMLEscapeString(err.Error()))
	}
}
