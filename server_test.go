package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/blueprint-question-bank-tagger-paper/internal/qbank"
)

func testServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "bank.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(store, ui)
	if err != nil {
		t.Fatal(err)
	}
	return server, store
}

func call(t *testing.T, s *Server, method, path string, body any) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch typed := body.(type) {
		case string:
			reader = strings.NewReader(typed)
		default:
			raw, err := json.Marshal(typed)
			if err != nil {
				t.Fatal(err)
			}
			reader = strings.NewReader(string(raw))
		}
	}
	request := httptest.NewRequest(method, path, reader)
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, request)
	return recorder, recorder.Body.Bytes()
}

// seedBank fills a store with enough tagged questions to generate from.
func seedBank(t *testing.T, store *Store, topic string, n int) {
	t.Helper()
	if err := store.Write(func(b *qbank.Bank) error {
		for i := 1; i <= n; i++ {
			q := qbank.Question{
				Topic: topic, Difficulty: qbank.Easy, Bloom: qbank.Remember, Marks: 1, Type: qbank.Single,
				Stem: fmt.Sprintf("%s question %d", topic, i),
				Options: []qbank.Option{
					{Text: fmt.Sprintf("first option for %d", i), Correct: true},
					{Text: fmt.Sprintf("second option for %d", i)},
					{Text: fmt.Sprintf("third option for %d", i)},
				},
			}
			if _, err := b.Put(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func blueprintBody(topic string, count int) map[string]any {
	return map[string]any{
		"blueprint": map[string]any{
			"name":  "",
			"title": "Weekly test",
			"cells": []map[string]any{{"topic": topic, "difficulty": "", "bloom": "", "count": count}},
		},
		"seed": 20287, "excludeRecent": 0, "shuffleOptions": true, "shuffleQuestions": false,
		"code": "SET-A", "batch": "Batch A", "satOn": "2026-03-01", "acceptShortfall": false,
	}
}

func TestStateAndQuestions(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 3)

	recorder, body := call(t, server, "GET", "/api/state", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("state returned %d: %s", recorder.Code, body)
	}
	var state stateResponse
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatal(err)
	}
	if state.Stats.Usable != 3 || len(state.Topics) != 1 || len(state.Grid) != 1 {
		t.Fatalf("state: %+v", state)
	}
	if state.SuggestSeed == 0 {
		t.Error("no seed was suggested, so the operator has nothing to start from")
	}
	if len(state.Vocabulary.Difficulties) != 3 || len(state.Vocabulary.Blooms) != 6 {
		t.Error("the tag vocabulary is not being published to the interface")
	}

	recorder, body = call(t, server, "GET", "/api/questions", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("questions returned %d", recorder.Code)
	}
	var rows []questionRow
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || !rows[0].Usable || rows[0].Answer == "" {
		t.Fatalf("question rows: %+v", rows)
	}
}

// TestSavingAShortPaperIsBlocked is the structural block: a paper that does
// not meet its blueprint cannot reach the history without somebody saying so.
func TestSavingAShortPaperIsBlocked(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 2)

	body := blueprintBody("Optics", 6)
	recorder, payload := call(t, server, "POST", "/api/paper/preview", body)
	if recorder.Code != http.StatusOK {
		t.Fatalf("preview returned %d: %s", recorder.Code, payload)
	}
	var result paperResponse
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal(err)
	}
	if result.Saved {
		t.Error("a preview reported itself saved")
	}
	if len(result.Paper.Shortfalls) != 1 || result.Paper.Shortfalls[0].Short != 4 {
		t.Fatalf("shortfalls: %+v", result.Paper.Shortfalls)
	}

	recorder, payload = call(t, server, "POST", "/api/paper", body)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("saving a short paper returned %d, expected 409: %s", recorder.Code, payload)
	}
	if !strings.Contains(string(payload), "has not been saved") {
		t.Errorf("the refusal did not say the paper was not saved: %s", payload)
	}
	store.Read(func(b *qbank.Bank) {
		if len(b.Papers) != 0 {
			t.Error("the short paper was stored anyway")
		}
	})

	body["acceptShortfall"] = true
	recorder, payload = call(t, server, "POST", "/api/paper", body)
	if recorder.Code != http.StatusOK {
		t.Fatalf("saving an accepted short paper returned %d: %s", recorder.Code, payload)
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal(err)
	}
	if !result.Saved || !result.Paper.AcceptedShort {
		t.Fatalf("saved paper: %+v", result.Paper)
	}
}

// TestThePrintedPaperCarriesNoAnswer is the guard at the HTTP layer: whatever
// a candidate is handed must not contain the key, and the key must be a
// separate document.
func TestThePrintedPaperCarriesNoAnswer(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 6)

	// Add a short-answer question, whose model answer is the easiest thing to
	// leak into a printed paper.
	if err := store.Write(func(b *qbank.Bank) error {
		_, err := b.Put(qbank.Question{
			Topic: "Optics", Difficulty: qbank.Easy, Bloom: qbank.Remember, Marks: 5, Type: qbank.Short,
			Stem: "Explain dispersion.", ModelAnswer: "A SECRET MODEL ANSWER",
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	recorder, payload := call(t, server, "POST", "/api/paper", blueprintBody("Optics", 7))
	if recorder.Code != http.StatusOK {
		t.Fatalf("save returned %d: %s", recorder.Code, payload)
	}
	var result paperResponse
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal(err)
	}
	id := result.Paper.ID

	recorder, paperHTML := call(t, server, "GET", "/print/paper?id="+id, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("printing the paper returned %d", recorder.Code)
	}
	html := string(paperHTML)
	if strings.Contains(html, "A SECRET MODEL ANSWER") {
		t.Error("the printed paper carries a model answer")
	}
	for _, leak := range []string{"correctOptionID", "Answer key", "modelAnswer", "data-correct"} {
		if strings.Contains(html, leak) {
			t.Errorf("the printed paper contains %q", leak)
		}
	}
	if !strings.Contains(html, "Weekly test") || !strings.Contains(html, "Roll no.") {
		t.Error("the printed paper is missing its masthead")
	}
	// The option texts have to be there, and so does every question.
	if strings.Count(html, "<article class=\"q\">") != 7 {
		t.Errorf("the printed paper carries %d questions, expected 7", strings.Count(html, "<article class=\"q\">"))
	}

	recorder, keyHTML := call(t, server, "GET", "/print/key?id="+id, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("printing the key returned %d", recorder.Code)
	}
	key := string(keyHTML)
	if !strings.Contains(key, "A SECRET MODEL ANSWER") {
		t.Error("the key is missing the model answer it exists to carry")
	}
	if !strings.Contains(key, "not for candidates") {
		t.Error("the key is not marked as a key")
	}
	if !strings.Contains(key, "Seed") || !strings.Contains(key, "Bank fingerprint") {
		t.Error("the key does not print what the paper is reproducible from")
	}
}

func TestPrintingAPaperThatIsNotThere(t *testing.T) {
	server, _ := testServer(t)
	for _, path := range []string{"/print/paper?id=P-9", "/print/key?id=P-9"} {
		recorder, body := call(t, server, "GET", path, nil)
		if recorder.Code != http.StatusNotFound {
			t.Errorf("%s returned %d, expected 404", path, recorder.Code)
		}
		if !strings.Contains(string(body), "generated and saved before it can be printed") {
			t.Errorf("%s said %q", path, body)
		}
	}
	recorder, _ := call(t, server, "GET", "/api/paper?id=P-9", nil)
	if recorder.Code != http.StatusNotFound {
		t.Errorf("/api/paper returned %d, expected 404", recorder.Code)
	}
	recorder, _ = call(t, server, "GET", "/api/key.csv?id=P-9", nil)
	if recorder.Code != http.StatusNotFound {
		t.Errorf("/api/key.csv returned %d, expected 404", recorder.Code)
	}
}

func TestImportReportsEveryRowItRefused(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 1)

	file := "stem,options,answer,topic,difficulty,bloom\n" +
		"A good new question,a|b,A,Optics,easy,remember\n" +
		"A row with no answer,a|b,,Optics,easy,remember\n" +
		"An untagged row,a|b,A,,,\n" +
		"Optics question 1,first option for 1|second option for 1|third option for 1,A,Optics,easy,remember\n"

	recorder, payload := call(t, server, "POST", "/api/questions.csv", file)
	if recorder.Code != http.StatusOK {
		t.Fatalf("import returned %d: %s", recorder.Code, payload)
	}
	var out importResponse
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatal(err)
	}
	if out.Report.Imported != 2 {
		t.Errorf("imported %d, expected the good row and the untagged one", out.Report.Imported)
	}
	if len(out.Report.Errors) != 1 || !strings.Contains(out.Report.Errors[0], "line 3") {
		t.Errorf("errors %v", out.Report.Errors)
	}
	if len(out.Report.Duplicates) != 1 || !strings.Contains(out.Report.Duplicates[0], "already exists in the bank") {
		t.Errorf("duplicates %v", out.Report.Duplicates)
	}
	if len(out.Report.Warnings) != 1 {
		t.Errorf("warnings %v", out.Report.Warnings)
	}
	if out.Total != 3 {
		t.Errorf("the bank holds %d questions after the import, expected 3", out.Total)
	}

	// A file this tool cannot read at all is a refusal, not a partial import.
	recorder, payload = call(t, server, "POST", "/api/questions.csv", "nothing,useful\n1,2\n")
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("an unreadable file returned %d: %s", recorder.Code, payload)
	}
}

func TestEditingAQuestionDoesNotChangeAPastPaper(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 4)

	recorder, payload := call(t, server, "POST", "/api/paper", blueprintBody("Optics", 4))
	if recorder.Code != http.StatusOK {
		t.Fatalf("save returned %d: %s", recorder.Code, payload)
	}
	var saved paperResponse
	if err := json.Unmarshal(payload, &saved); err != nil {
		t.Fatal(err)
	}
	before := saved.Key[0].Answer
	questionID := saved.Paper.Items[0].QuestionID
	stemBefore := saved.Paper.Items[0].Stem

	var edited qbank.Question
	store.Read(func(b *qbank.Bank) { edited, _, _ = b.Find(questionID) })
	edited.Stem = "a completely different question"
	recorder, payload = call(t, server, "PUT", "/api/question", edited)
	if recorder.Code != http.StatusOK {
		t.Fatalf("editing returned %d: %s", recorder.Code, payload)
	}

	recorder, payload = call(t, server, "GET", "/api/paper?id="+saved.Paper.ID, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("re-reading the paper returned %d", recorder.Code)
	}
	var again paperResponse
	if err := json.Unmarshal(payload, &again); err != nil {
		t.Fatal(err)
	}
	if again.Paper.Items[0].Stem != stemBefore || again.Key[0].Answer != before {
		t.Fatalf("editing the bank changed what a past paper says: %q / %q", again.Paper.Items[0].Stem, again.Key[0].Answer)
	}

	// And the audit says the bank has moved on.
	recorder, payload = call(t, server, "GET", "/api/paper/verify?id="+saved.Paper.ID, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("verify returned %d", recorder.Code)
	}
	var report qbank.Reproduction
	if err := json.Unmarshal(payload, &report); err != nil {
		t.Fatal(err)
	}
	if report.Reproduces || !report.BankChanged {
		t.Fatalf("the audit did not notice the bank had changed: %+v", report)
	}
}

func TestBadRequestsAreRefusedNotGuessed(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 2)

	cases := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{"a question with no options", "PUT", "/api/question",
			map[string]any{"stem": "x", "topic": "Optics", "difficulty": "easy", "bloom": "remember", "marks": 1, "type": "single"}, http.StatusBadRequest},
		{"an unknown field", "PUT", "/api/question", map[string]any{"stem": "x", "colour": "blue"}, http.StatusBadRequest},
		{"a bad difficulty on a tag", "POST", "/api/question/tag",
			map[string]any{"id": "Q-1", "topic": "", "difficulty": "fiendish", "bloom": "", "marks": 0}, http.StatusBadRequest},
		{"tagging a question that is not there", "POST", "/api/question/tag",
			map[string]any{"id": "Q-99", "topic": "Optics", "difficulty": "easy", "bloom": "apply", "marks": 1}, http.StatusBadRequest},
		{"retiring a question that is not there", "POST", "/api/question/retire?id=Q-99", nil, http.StatusNotFound},
		{"a blueprint with no title", "PUT", "/api/blueprint",
			map[string]any{"name": "x", "title": "", "cells": []map[string]any{{"count": 1}}}, http.StatusBadRequest},
		{"deleting a blueprint that is not there", "DELETE", "/api/blueprint?name=nope", nil, http.StatusNotFound},
		{"a preview with no cells", "POST", "/api/paper/preview",
			map[string]any{"blueprint": map[string]any{"title": "t", "cells": []map[string]any{}}, "seed": 1}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder, body := call(t, server, tc.method, tc.path, tc.body)
			if recorder.Code != tc.status {
				t.Fatalf("returned %d, expected %d: %s", recorder.Code, tc.status, body)
			}
			var payload map[string]string
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("the refusal was not JSON: %s", body)
			}
			if payload["error"] == "" {
				t.Errorf("the refusal carried no explanation: %s", body)
			}
		})
	}
}

func TestExportsAreServedAsFiles(t *testing.T) {
	server, store := testServer(t)
	seedBank(t, store, "Optics", 2)
	recorder, payload := call(t, server, "POST", "/api/paper", blueprintBody("Optics", 2))
	if recorder.Code != http.StatusOK {
		t.Fatalf("save returned %d: %s", recorder.Code, payload)
	}
	var saved paperResponse
	if err := json.Unmarshal(payload, &saved); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		path     string
		contains string
	}{
		{"/api/questions.csv", "Optics question 1"},
		{"/api/sample.csv", "kelvin"},
		{"/api/key.csv?id=" + saved.Paper.ID, "answer"},
	}
	for _, tc := range cases {
		recorder, body := call(t, server, "GET", tc.path, nil)
		if recorder.Code != http.StatusOK {
			t.Errorf("%s returned %d", tc.path, recorder.Code)
			continue
		}
		if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
			t.Errorf("%s served %q", tc.path, got)
		}
		if disposition := recorder.Header().Get("Content-Disposition"); !strings.Contains(disposition, "attachment") {
			t.Errorf("%s is not served as a download: %q", tc.path, disposition)
		}
		if !strings.Contains(string(body), tc.contains) {
			t.Errorf("%s did not contain %q", tc.path, tc.contains)
		}
	}
	// The answer key's filename names the paper, never the batch or the title:
	// a filename is read over somebody's shoulder.
	recorder, _ = call(t, server, "GET", "/api/key.csv?id="+saved.Paper.ID, nil)
	if strings.Contains(recorder.Header().Get("Content-Disposition"), "Batch A") {
		t.Error("the key filename names the batch")
	}
}

func TestTheInterfaceIsServedFromTheBinary(t *testing.T) {
	server, _ := testServer(t)
	for _, path := range []string{"/", "/assets/app.js", "/assets/print.css", "/assets/style.css"} {
		recorder, _ := call(t, server, "GET", path, nil)
		if recorder.Code != http.StatusOK {
			t.Errorf("%s returned %d", path, recorder.Code)
		}
	}
	// No page or asset may reach out to anything that is not this binary.
	index, err := fs.ReadFile(webFiles, "web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "http://") || strings.Count(string(index), "https://") > 2 {
		t.Error("the interface links out to something other than the project's own pages")
	}
	entries, err := os.ReadDir("web/assets")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		raw, err := os.ReadFile(filepath.Join("web/assets", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		// An SVG's own XML namespace is a name, not an address to fetch.
		text := strings.ReplaceAll(string(raw), "http://www.w3.org/", "")
		for _, outbound := range []string{"https://", "http://", "fonts.googleapis", "cdn."} {
			if strings.Contains(text, outbound) {
				t.Errorf("web/assets/%s contains %q, which would be an outbound request", entry.Name(), outbound)
			}
		}
	}
}
