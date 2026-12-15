package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/blueprint-question-bank-tagger-paper/internal/qbank"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large, and a CSV of a few thousand questions is well inside this.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface, the JSON API and the printable sheets
// over one Store. Everything is same-origin: the interface is served from the
// binary and talks to /api on the same loopback address. There is no other
// origin involved and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	print *printer
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) (*Server, error) {
	p, err := newPrinter()
	if err != nil {
		return nil, err
	}
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), print: p}
	s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's question bank.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/questions", s.handleQuestions)
	s.mux.HandleFunc("GET /api/questions.csv", s.handleExportQuestions)
	s.mux.HandleFunc("GET /api/sample.csv", s.handleSampleCSV)
	s.mux.HandleFunc("GET /api/paper", s.handlePaper)
	s.mux.HandleFunc("GET /api/paper/verify", s.handleVerifyPaper)
	s.mux.HandleFunc("GET /api/key.csv", s.handleExportKey)

	s.mux.HandleFunc("PUT /api/question", s.handlePutQuestion)
	s.mux.HandleFunc("POST /api/question/tag", s.handleTagQuestion)
	s.mux.HandleFunc("POST /api/question/retire", s.handleRetireQuestion)
	s.mux.HandleFunc("POST /api/questions.csv", s.handleImportQuestions)
	s.mux.HandleFunc("PUT /api/blueprint", s.handlePutBlueprint)
	s.mux.HandleFunc("DELETE /api/blueprint", s.handleDeleteBlueprint)
	s.mux.HandleFunc("POST /api/paper/preview", s.handlePreviewPaper)
	s.mux.HandleFunc("POST /api/paper", s.handleSavePaper)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)

	// The printable sheets. The candidate's paper and the answer key are two
	// different addresses serving two different documents, built from two
	// different types, so the key cannot arrive with the paper by accident.
	s.mux.HandleFunc("GET /print/paper", s.handlePrintPaper)
	s.mux.HandleFunc("GET /print/key", s.handlePrintKey)
}

// ---------- reads ----------

type vocabulary struct {
	Difficulties []labelled `json:"difficulties"`
	Blooms       []labelled `json:"blooms"`
	Types        []labelled `json:"types"`
}

type labelled struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type paperSummary struct {
	ID            string `json:"id"`
	Code          string `json:"code,omitempty"`
	Title         string `json:"title"`
	Batch         string `json:"batch,omitempty"`
	SatOn         string `json:"satOn,omitempty"`
	CreatedAt     string `json:"createdAt"`
	Seed          int64  `json:"seed"`
	Questions     int    `json:"questions"`
	Marks         int    `json:"marks"`
	Complete      bool   `json:"complete"`
	AcceptedShort bool   `json:"acceptedShort,omitempty"`
	KeyBroken     int    `json:"keyBroken"`
}

type stateResponse struct {
	Today       string            `json:"today"`
	DataFile    string            `json:"dataFile"`
	Centre      string            `json:"centre"`
	Stats       qbank.Stats       `json:"stats"`
	Topics      []string          `json:"topics"`
	Grid        []qbank.Count     `json:"grid"`
	Untagged    []qbank.Untagged  `json:"untagged"`
	Blueprints  []qbank.Blueprint `json:"blueprints"`
	Papers      []paperSummary    `json:"papers"`
	Vocabulary  vocabulary        `json:"vocabulary"`
	MaxPaper    int               `json:"maxPaperQuestions"`
	SuggestSeed int64             `json:"suggestedSeed"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    time.Now().Format("2006-01-02"),
		DataFile: s.store.Path(),
		MaxPaper: qbank.MaxPaperQuestions,
		// A seed the operator can see and change before generating. It is
		// offered, never applied silently, because the seed is part of the
		// record of what a batch sat.
		SuggestSeed: time.Now().UnixNano() % 1_000_000_000,
		Topics:      []string{},
		Grid:        []qbank.Count{},
		Untagged:    []qbank.Untagged{},
		Blueprints:  []qbank.Blueprint{},
		Papers:      []paperSummary{},
	}
	for _, d := range qbank.Difficulties() {
		out.Vocabulary.Difficulties = append(out.Vocabulary.Difficulties, labelled{string(d), d.Label()})
	}
	for _, b := range qbank.Blooms() {
		out.Vocabulary.Blooms = append(out.Vocabulary.Blooms, labelled{string(b), b.Label()})
	}
	for _, t := range qbank.QTypes() {
		out.Vocabulary.Types = append(out.Vocabulary.Types, labelled{string(t), t.Label()})
	}

	s.store.Read(func(b *qbank.Bank) {
		out.Centre = b.Centre
		out.Stats = b.Stats()
		out.Topics = append(out.Topics, b.Topics()...)
		out.Grid = append(out.Grid, b.Grid()...)
		out.Untagged = append(out.Untagged, b.UntaggedQuestions()...)
		out.Blueprints = append(out.Blueprints, b.Blueprints...)
		for i := len(b.Papers) - 1; i >= 0; i-- {
			out.Papers = append(out.Papers, summarise(b.Papers[i]))
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func summarise(p qbank.Paper) paperSummary {
	return paperSummary{
		ID: p.ID, Code: p.Code, Title: p.Blueprint.Title, Batch: p.Batch, SatOn: p.SatOn,
		CreatedAt: p.CreatedAt, Seed: p.Seed, Questions: len(p.Items), Marks: p.TotalMarks(),
		Complete: p.Complete(), AcceptedShort: p.AcceptedShort, KeyBroken: len(p.KeyBroken()),
	}
}

type questionRow struct {
	qbank.Question
	Gaps     []string        `json:"gaps"`
	Usable   bool            `json:"usable"`
	LastUsed qbank.RecentUse `json:"lastUsed"`
	Answer   string          `json:"answer"`
}

func (s *Server) handleQuestions(w http.ResponseWriter, r *http.Request) {
	rows := []questionRow{}
	s.store.Read(func(b *qbank.Bank) {
		used := b.LastUsed()
		questions := append([]qbank.Question{}, b.Questions...)
		qbank.SortQuestions(questions)
		for _, q := range questions {
			row := questionRow{Question: q, Gaps: q.TagGaps(), Usable: q.Usable(), LastUsed: used[q.ID]}
			if row.Gaps == nil {
				row.Gaps = []string{}
			}
			// The author's own answer, by the letters of the order they typed
			// the options in. This is the tagger's view, never a candidate's.
			if q.Type == qbank.Short {
				row.Answer = q.ModelAnswer
			} else {
				letters := []string{}
				for i, o := range q.Options {
					if o.Correct {
						letters = append(letters, qbank.Letter(i))
					}
				}
				row.Answer = strings.Join(letters, ", ")
			}
			rows = append(rows, row)
		}
	})
	writeJSON(w, http.StatusOK, rows)
}

type paperResponse struct {
	Paper    qbank.Paper         `json:"paper"`
	Key      []qbank.KeyEntry    `json:"key"`
	Coverage []qbank.CoverageRow `json:"coverage"`
	Broken   []string            `json:"keyBroken"`
	Saved    bool                `json:"saved"`
}

func (s *Server) handlePaper(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var out paperResponse
	found := false
	s.store.Read(func(b *qbank.Bank) {
		p, _, ok := b.FindPaper(id)
		if !ok {
			return
		}
		found = true
		out = respondWithPaper(p, true)
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no paper %q in this bank's history", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func respondWithPaper(p qbank.Paper, saved bool) paperResponse {
	out := paperResponse{Paper: p, Key: p.Key(), Coverage: p.Coverage(), Saved: saved, Broken: p.KeyBroken()}
	if out.Broken == nil {
		out.Broken = []string{}
	}
	return out
}

func (s *Server) handleVerifyPaper(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var out qbank.Reproduction
	var err error
	s.store.Read(func(b *qbank.Bank) { out, err = b.Reproduce(id) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExportQuestions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="question-bank.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// bank and the operator simply downloads it again.
	s.store.Read(func(b *qbank.Bank) {
		questions := append([]qbank.Question{}, b.Questions...)
		qbank.SortQuestions(questions)
		_ = qbank.WriteQuestionsCSV(w, questions)
	})
}

func (s *Server) handleSampleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="question-bank-template.csv"`)
	_, _ = io.WriteString(w, qbank.SampleCSV())
}

func (s *Server) handleExportKey(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var paper qbank.Paper
	found := false
	s.store.Read(func(b *qbank.Bank) { paper, _, found = b.FindPaper(id) })
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no paper %q in this bank's history", id))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The paper's code, not its title or its batch: a filename gets read out
	// in a corridor and should not say whose answers these are.
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "answer-key-"+paper.ID+".csv"))
	_ = qbank.WriteKeyCSV(w, paper)
}

// ---------- writes ----------

func (s *Server) handlePutQuestion(w http.ResponseWriter, r *http.Request) {
	var in qbank.Question
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved qbank.Question
	if err := s.store.Write(func(b *qbank.Bank) error {
		if in.AddedOn == "" {
			in.AddedOn = time.Now().Format("2006-01-02")
		}
		var err error
		saved, err = b.Put(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type tagRequest struct {
	ID         string           `json:"id"`
	Topic      string           `json:"topic"`
	Difficulty qbank.Difficulty `json:"difficulty"`
	Bloom      qbank.Bloom      `json:"bloom"`
	Marks      int              `json:"marks"`
}

func (s *Server) handleTagQuestion(w http.ResponseWriter, r *http.Request) {
	var in tagRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if _, err := qbank.ParseDifficulty(string(in.Difficulty)); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if _, err := qbank.ParseBloom(string(in.Bloom)); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved qbank.Question
	if err := s.store.Write(func(b *qbank.Bank) error {
		var err error
		saved, err = b.Tag(in.ID, in.Topic, in.Difficulty, in.Bloom, in.Marks)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleRetireQuestion(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	id := strings.TrimSpace(query.Get("id"))
	retired := query.Get("retired") != "false"
	if err := s.store.Write(func(b *qbank.Bank) error { return b.Retire(id, retired) }); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "retired": retired})
}

type importResponse struct {
	Mode   string             `json:"mode"`
	Report qbank.ImportReport `json:"report"`
	Total  int                `json:"total"`
}

func (s *Server) handleImportQuestions(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	imported, report, err := qbank.ReadQuestionsCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	out := importResponse{Mode: "merge", Report: report}
	if err := s.store.Write(func(b *qbank.Bank) error {
		for i, q := range imported {
			if q.ID == "" {
				q.ID = b.NextQuestionID()
			}
			if q.AddedOn == "" {
				q.AddedOn = time.Now().Format("2006-01-02")
			}
			// An imported question may be untagged, which Put refuses, so an
			// import appends and reports rather than going through Put. The
			// duplicate check still runs, against the bank as well as the file.
			if other, dup := b.DuplicateOf(q); dup {
				out.Report.Duplicates = append(out.Report.Duplicates,
					fmt.Sprintf("row %d of the file already exists in the bank as %s, so it was not imported again", i+1, other))
				continue
			}
			if _, _, exists := b.Find(q.ID); exists {
				out.Report.Errors = append(out.Report.Errors,
					fmt.Sprintf("row %d of the file carries the id %s, which is already in this bank; clear the id column to add it as a new question", i+1, q.ID))
				continue
			}
			b.Questions = append(b.Questions, q)
			out.Report.Imported++
		}
		b.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.store.Read(func(b *qbank.Bank) { out.Total = len(b.Questions) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutBlueprint(w http.ResponseWriter, r *http.Request) {
	var in qbank.Blueprint
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *qbank.Bank) error { return b.PutBlueprint(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleDeleteBlueprint(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if err := s.store.Write(func(b *qbank.Bank) error {
		if !b.RemoveBlueprint(name) {
			return fmt.Errorf("there is no saved blueprint called %q", name)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": name})
}

type generateRequest struct {
	Blueprint        qbank.Blueprint `json:"blueprint"`
	Seed             int64           `json:"seed"`
	ExcludeRecent    int             `json:"excludeRecent"`
	ShuffleOptions   bool            `json:"shuffleOptions"`
	ShuffleQuestions bool            `json:"shuffleQuestions"`
	Code             string          `json:"code"`
	Batch            string          `json:"batch"`
	SatOn            string          `json:"satOn"`
	AcceptShortfall  bool            `json:"acceptShortfall"`
}

// handlePreviewPaper generates a paper without storing it, so the operator can
// see the shortfalls before deciding. The preview carries a provisional id and
// is not in the history: only a saved paper is a record of what was sat.
func (s *Server) handlePreviewPaper(w http.ResponseWriter, r *http.Request) {
	var in generateRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var paper qbank.Paper
	var err error
	s.store.Read(func(b *qbank.Bank) {
		paper, err = qbank.Generate(b.Questions, b.Recent(in.ExcludeRecent), in.request("(preview)"))
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, respondWithPaper(paper, false))
}

// handleSavePaper generates and stores. A paper that is short of its blueprint
// is refused unless the request says, in so many words, that the shortfall has
// been seen and accepted — the structural block that stops an unbalanced paper
// going out by accident.
func (s *Server) handleSavePaper(w http.ResponseWriter, r *http.Request) {
	var in generateRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var paper qbank.Paper
	status := http.StatusBadRequest
	if err := s.store.Write(func(b *qbank.Bank) error {
		req := in.request(b.NextPaperID())
		built, err := qbank.Generate(b.Questions, b.Recent(in.ExcludeRecent), req)
		if err != nil {
			return err
		}
		built.AcceptedShort = in.AcceptShortfall && !built.Complete()
		if !built.Complete() && !built.AcceptedShort {
			status = http.StatusConflict
			return fmt.Errorf("this paper is short of its blueprint on %d line(s); it has not been saved. Fix the blueprint or the bank, or accept the shortfall explicitly — an accepted paper prints stamped INCOMPLETE with every short line named on it", len(built.Shortfalls))
		}
		if err := b.AddPaper(built); err != nil {
			return err
		}
		paper = built
		return nil
	}); err != nil {
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, respondWithPaper(paper, true))
}

func (g generateRequest) request(id string) qbank.Request {
	return qbank.Request{
		Blueprint:        g.Blueprint,
		Seed:             g.Seed,
		ExcludeRecent:    g.ExcludeRecent,
		ShuffleOptions:   g.ShuffleOptions,
		ShuffleQuestions: g.ShuffleQuestions,
		PaperID:          id,
		Code:             g.Code,
		Batch:            g.Batch,
		SatOn:            g.SatOn,
		CreatedAt:        time.Now().Format("2006-01-02 15:04"),
	}
}

type settingsRequest struct {
	Centre string `json:"centre"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *qbank.Bank) error {
		b.Centre = strings.TrimSpace(in.Centre)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- printing ----------

func (s *Server) handlePrintPaper(w http.ResponseWriter, r *http.Request) {
	paper, centre, ok := s.lookupPaper(w, r)
	if !ok {
		return
	}
	s.print.paper(w, paper, centre)
}

func (s *Server) handlePrintKey(w http.ResponseWriter, r *http.Request) {
	paper, centre, ok := s.lookupPaper(w, r)
	if !ok {
		return
	}
	s.print.key(w, paper, centre)
}

func (s *Server) lookupPaper(w http.ResponseWriter, r *http.Request) (qbank.Paper, string, bool) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var paper qbank.Paper
	var centre string
	found := false
	s.store.Read(func(b *qbank.Bank) {
		paper, _, found = b.FindPaper(id)
		centre = b.Centre
	})
	if !found {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, "There is no paper %q in this bank's history. A paper has to be generated and saved before it can be printed.\n", id)
		return qbank.Paper{}, "", false
	}
	return paper, centre, true
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
