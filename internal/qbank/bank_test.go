package qbank

import (
	"strings"
	"testing"
)

func filled(t *testing.T, n int) *Bank {
	t.Helper()
	b := New()
	for _, q := range bankOf("T", "Thermodynamics", Easy, Remember, n) {
		q.ID = ""
		if _, err := b.Put(q); err != nil {
			t.Fatalf("Put: %v", err)
		}
	}
	return b
}

func TestPutRefusesADuplicate(t *testing.T) {
	b := New()
	q := mcq("", "Optics", Easy, Remember, "What is refraction?", "the bending of light", "the reflection of light")
	saved, err := b.Put(q)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != "Q-1" {
		t.Fatalf("first question got id %q", saved.ID)
	}

	// The same question again, under a new id and with different tags and a
	// different option order: still the same question.
	again := mcq("", "Waves", Hard, Analyse, "  What is   REFRACTION? ", "the bending of light", "the reflection of light")
	again.Options[0], again.Options[1] = again.Options[1], again.Options[0]
	if _, err := b.Put(again); err == nil || !strings.Contains(err.Error(), "already says the same thing") {
		t.Fatalf("a duplicate was accepted or refused oddly: %v", err)
	}
	if len(b.Questions) != 1 {
		t.Fatalf("the bank holds %d questions", len(b.Questions))
	}

	// Editing the question that is there is not a duplicate of itself.
	saved.Stem = "What is refraction, in one sentence?"
	if _, err := b.Put(saved); err != nil {
		t.Fatalf("editing a question was refused as a duplicate: %v", err)
	}
}

func TestPutRefusesAnUntaggedQuestion(t *testing.T) {
	b := New()
	_, err := b.Put(mcq("", "", Easy, Remember, "untagged", "a", "b"))
	if err == nil || !strings.Contains(err.Error(), "has no topic") {
		t.Fatalf("an untagged question was accepted through the form: %v", err)
	}
}

func TestRetireKeepsTheQuestion(t *testing.T) {
	b := filled(t, 3)
	if err := b.Retire("Q-2", true); err != nil {
		t.Fatal(err)
	}
	if len(b.Questions) != 3 {
		t.Fatal("retiring removed the question from the bank")
	}
	if b.Stats().Usable != 2 || b.Stats().Retired != 1 {
		t.Errorf("stats after retiring: %+v", b.Stats())
	}
	if err := b.Retire("Q-9", true); err == nil {
		t.Error("retiring a question that is not there was accepted")
	}
	if err := b.Retire("Q-2", false); err != nil {
		t.Fatal(err)
	}
	if b.Stats().Usable != 3 {
		t.Errorf("un-retiring did not restore it: %+v", b.Stats())
	}
}

func TestTagFillsGapsWithoutClearingWhatIsThere(t *testing.T) {
	b := New()
	b.Questions = append(b.Questions, mcq("Q-1", "", "", "", "an imported question", "a", "b"))
	b.Normalise()
	if len(b.UntaggedQuestions()) != 1 {
		t.Fatalf("expected one untagged question, got %d", len(b.UntaggedQuestions()))
	}

	if _, err := b.Tag("Q-1", "Optics", Hard, Analyse, 3); err != nil {
		t.Fatal(err)
	}
	q, _, _ := b.Find("Q-1")
	if q.Topic != "Optics" || q.Difficulty != Hard || q.Bloom != Analyse || q.Marks != 3 {
		t.Fatalf("tags not applied: %+v", q)
	}
	// An empty value leaves that tag alone, so the form can change one thing.
	if _, err := b.Tag("Q-1", "", "", Create, 0); err != nil {
		t.Fatal(err)
	}
	q, _, _ = b.Find("Q-1")
	if q.Topic != "Optics" || q.Difficulty != Hard || q.Bloom != Create || q.Marks != 3 {
		t.Fatalf("a partial tag cleared something: %+v", q)
	}
	if len(b.UntaggedQuestions()) != 0 {
		t.Error("the question is still reported as untagged")
	}
	if _, err := b.Tag("Q-9", "Optics", Easy, Apply, 1); err == nil {
		t.Error("tagging a question that is not there was accepted")
	}
}

func TestNormaliseNeverReissuesAnId(t *testing.T) {
	b := &Bank{Questions: []Question{mcq("Q-7", "Optics", Easy, Remember, "s", "a", "b")},
		Papers: []Paper{{ID: "P-4"}}}
	b.Normalise()
	if b.NextQuest != 8 || b.NextPaper != 5 {
		t.Fatalf("next ids are Q-%d and P-%d, which would collide", b.NextQuest, b.NextPaper)
	}
	if got := b.NextQuestionID(); got != "Q-8" {
		t.Errorf("NextQuestionID = %q", got)
	}
}

func TestGridAndStatsCountOnlyWhatCanBeUsed(t *testing.T) {
	b := New()
	for _, q := range append(bankOf("E", "Optics", Easy, Remember, 3), bankOf("H", "Optics", Hard, Apply, 2)...) {
		q.ID = ""
		if _, err := b.Put(q); err != nil {
			t.Fatal(err)
		}
	}
	b.Questions = append(b.Questions, mcq("Q-99", "", "", "", "untagged", "a", "b"))
	if err := b.Retire("Q-1", true); err != nil {
		t.Fatal(err)
	}

	stats := b.Stats()
	if stats.Total != 6 || stats.Usable != 4 || stats.Retired != 1 || stats.Untagged != 1 || stats.Topics != 1 {
		t.Fatalf("stats %+v", stats)
	}
	grid := b.Grid()
	total := 0
	for _, row := range grid {
		total += row.Questions
	}
	if total != 4 {
		t.Fatalf("the grid counts %d questions, expected the 4 usable ones", total)
	}
}

func TestAddPaperRefusesAnUnacceptedShortPaper(t *testing.T) {
	b := filled(t, 2)
	blueprint := simpleBlueprint(Cell{Topic: "Thermodynamics", Count: 5})
	paper, err := Generate(b.Questions, nil, Request{Blueprint: blueprint, Seed: 1, PaperID: b.NextPaperID(), ShuffleOptions: true})
	if err != nil {
		t.Fatal(err)
	}
	if paper.Complete() {
		t.Fatal("the paper should be short")
	}
	if err := b.AddPaper(paper); err == nil || !strings.Contains(err.Error(), "not been accepted as incomplete") {
		t.Fatalf("a short paper was saved without being accepted: %v", err)
	}
	if len(b.Papers) != 0 {
		t.Fatal("the short paper was stored anyway")
	}

	paper.AcceptedShort = true
	if err := b.AddPaper(paper); err != nil {
		t.Fatalf("an accepted short paper was refused: %v", err)
	}
	if err := b.AddPaper(paper); err == nil || !strings.Contains(err.Error(), "never overwritten") {
		t.Fatalf("a paper was overwritten: %v", err)
	}
}

func TestRecentWindowLooksBackTheRightDistance(t *testing.T) {
	b := New()
	b.Papers = []Paper{
		{ID: "P-1", Code: "A", SatOn: "2026-01-05", Items: []Item{{QuestionID: "Q-1"}, {QuestionID: "Q-2"}}},
		{ID: "P-2", Code: "B", SatOn: "2026-02-05", Items: []Item{{QuestionID: "Q-2"}, {QuestionID: "Q-3"}}},
		{ID: "P-3", Code: "C", SatOn: "2026-03-05", Items: []Item{{QuestionID: "Q-4"}}},
	}
	cases := []struct {
		window int
		want   map[string]int
	}{
		{0, map[string]int{}},
		{1, map[string]int{"Q-4": 1}},
		{2, map[string]int{"Q-2": 1, "Q-3": 1, "Q-4": 1}},
		{3, map[string]int{"Q-1": 1, "Q-2": 2, "Q-3": 1, "Q-4": 1}},
		{99, map[string]int{"Q-1": 1, "Q-2": 2, "Q-3": 1, "Q-4": 1}},
	}
	for _, tc := range cases {
		got := b.Recent(tc.window)
		if len(got) != len(tc.want) {
			t.Fatalf("window %d: %d questions, expected %d (%v)", tc.window, len(got), len(tc.want), got)
		}
		for id, papers := range tc.want {
			if got[id].Papers != papers {
				t.Errorf("window %d: %s used on %d paper(s), expected %d", tc.window, id, got[id].Papers, papers)
			}
		}
	}
	// The most recent paper is the one named, not the first one found.
	if use := b.Recent(3)["Q-2"]; use.LastID != "P-2" || use.Code != "B" || use.LastSat != "2026-02-05" {
		t.Errorf("last use of Q-2 reported as %+v", use)
	}
}

func TestReproduceAnswersWhichPaperABatchSat(t *testing.T) {
	b := filled(t, 10)
	blueprint := simpleBlueprint(Cell{Topic: "Thermodynamics", Count: 4})

	// Two papers, both with the no-repeat window switched on. A stored paper
	// must be replayed against the history as it stood before it, or it counts
	// itself in its own window, excludes the questions it chose, and never
	// reproduces.
	var paper Paper
	for round := 0; round < 2; round++ {
		built, err := Generate(b.Questions, b.Recent(2), Request{
			Blueprint: blueprint, Seed: int64(4242 + round), PaperID: b.NextPaperID(), Code: "SET-A",
			Batch: "Batch A", SatOn: "2026-03-01", ShuffleOptions: true, ExcludeRecent: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !built.Complete() {
			t.Fatalf("round %d: %+v", round, built.Shortfalls)
		}
		if err := b.AddPaper(built); err != nil {
			t.Fatal(err)
		}
		paper = built
	}
	for _, id := range []string{"P-1", "P-2"} {
		got, err := b.Reproduce(id)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Reproduces {
			t.Fatalf("%s did not reproduce from its own seed: %+v", id, got.Differences)
		}
	}

	got, err := b.Reproduce(paper.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Reproduces || got.BankChanged {
		t.Fatalf("an untouched bank did not reproduce its own paper: %+v", got)
	}

	// Reword a question that is on the paper. The stored paper must still
	// reprint exactly as it was sat, and the audit must say what changed.
	id := paper.Items[0].QuestionID
	q, at, _ := b.Find(id)
	q.Stem = q.Stem + " (reworded after the exam)"
	b.Questions[at] = q

	got, err = b.Reproduce(paper.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Reproduces {
		t.Fatal("a reworded question still reproduced")
	}
	if !got.BankChanged {
		t.Error("the bank fingerprint did not change")
	}
	if len(got.Differences) == 0 || !strings.Contains(strings.Join(got.Differences, " "), "reworded") {
		t.Errorf("differences %v", got.Differences)
	}
	stored, _, _ := b.FindPaper(paper.ID)
	if strings.Contains(stored.Items[0].Stem, "reworded") {
		t.Error("editing the bank changed what the stored paper says the batch sat")
	}

	if _, err := b.Reproduce("P-99"); err == nil {
		t.Error("reproducing a paper that is not in the history was accepted")
	}
}

func TestBlueprintsAreSavedByName(t *testing.T) {
	b := New()
	bp := Blueprint{Name: "Weekly", Title: "Weekly test", Cells: []Cell{{Topic: "Optics", Count: 3}}}
	if err := b.PutBlueprint(bp); err != nil {
		t.Fatal(err)
	}
	bp.Cells[0].Count = 5
	if err := b.PutBlueprint(bp); err != nil {
		t.Fatal(err)
	}
	if len(b.Blueprints) != 1 || b.Blueprints[0].Cells[0].Count != 5 {
		t.Fatalf("blueprints %+v", b.Blueprints)
	}
	if err := b.PutBlueprint(Blueprint{Title: "no name", Cells: []Cell{{Count: 1}}}); err == nil {
		t.Error("a blueprint with no name was saved")
	}
	if !b.RemoveBlueprint("weekly") {
		t.Error("removing by a differently-cased name failed")
	}
	if b.RemoveBlueprint("weekly") {
		t.Error("removing a blueprint twice reported success")
	}
}
