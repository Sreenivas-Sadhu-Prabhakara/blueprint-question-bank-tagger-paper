package qbank

import (
	"strings"
	"testing"
)

func TestValidateRefusesWhatCannotBePrinted(t *testing.T) {
	good := func() Question {
		return mcq("Q-1", "Optics", Easy, Remember, "stem", "right", "wrong")
	}
	cases := []struct {
		name string
		edit func(*Question)
		want string
	}{
		{"no id", func(q *Question) { q.ID = "" }, "needs an id"},
		{"no text", func(q *Question) { q.Stem = "" }, "has no text"},
		{"no marks", func(q *Question) { q.Marks = 0 }, "marks must be at least 1"},
		{"one option", func(q *Question) { q.Options = q.Options[:1] }, "at least 2"},
		{"empty option", func(q *Question) { q.Options[1].Text = "" }, "is empty"},
		{"unknown type", func(q *Question) { q.Type = "essay" }, "use single, multi or short"},
		{"single with two answers", func(q *Question) { q.Options[1].Correct = true }, "2 of its options are flagged correct"},
		{"single with no answer", func(q *Question) { q.Options[0].Correct = false }, "0 of its options are flagged correct"},
		{"multi with one answer", func(q *Question) { q.Type = Multi }, "only 1 is flagged correct"},
		{"multi with every answer", func(q *Question) {
			q.Type = Multi
			for i := range q.Options {
				q.Options[i].Correct = true
			}
		}, "every option flagged correct"},
		{"colliding option ids", func(q *Question) { q.Options[1].ID = q.Options[0].ID }, "share the id"},
		{"short with options", func(q *Question) { q.Type = Short; q.ModelAnswer = "x" }, "cannot carry options"},
		{"short with no model answer", func(q *Question) { q.Type = Short; q.Options = nil }, "no model answer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := good()
			tc.edit(&q)
			err := q.Validate()
			if err == nil {
				t.Fatalf("expected a refusal mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
	if err := good().Validate(); err != nil {
		t.Fatalf("a sound question was refused: %v", err)
	}
}

func TestTagGapsAndUsable(t *testing.T) {
	cases := []struct {
		name string
		q    Question
		gaps []string
	}{
		{"fully tagged", mcq("Q-1", "Optics", Easy, Remember, "s", "a", "b"), nil},
		{"no topic", mcq("Q-1", "", Easy, Remember, "s", "a", "b"), []string{"topic"}},
		{"whitespace topic", mcq("Q-1", "   ", Easy, Remember, "s", "a", "b"), []string{"topic"}},
		{"no difficulty", mcq("Q-1", "Optics", "", Remember, "s", "a", "b"), []string{"difficulty"}},
		{"no bloom", mcq("Q-1", "Optics", Easy, "", "s", "a", "b"), []string{"Bloom's level"}},
		{"nothing at all", mcq("Q-1", "", "", "", "s", "a", "b"), []string{"topic", "difficulty", "Bloom's level"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.q.TagGaps()
			if strings.Join(got, ",") != strings.Join(tc.gaps, ",") {
				t.Fatalf("gaps %v, expected %v", got, tc.gaps)
			}
			if tc.q.Usable() != (len(tc.gaps) == 0) {
				t.Fatalf("Usable() = %t with gaps %v", tc.q.Usable(), got)
			}
		})
	}
	retired := mcq("Q-1", "Optics", Easy, Remember, "s", "a", "b")
	retired.Retired = true
	if retired.Usable() {
		t.Error("a retired question reported itself usable")
	}
}

func TestFingerprintIdentifiesTheSameQuestion(t *testing.T) {
	base := mcq("Q-1", "Optics", Easy, Remember, "What is the speed of light in a vacuum?", "3 x 10^8 m/s", "3 x 10^6 m/s", "zero")

	same := []struct {
		name string
		edit func(*Question)
	}{
		{"a different id", func(q *Question) { q.ID = "Q-99" }},
		{"different whitespace", func(q *Question) { q.Stem = "What is  the speed of light   in a vacuum? " }},
		{"different case", func(q *Question) { q.Stem = strings.ToUpper(q.Stem) }},
		{"different tags", func(q *Question) { q.Topic = "Waves"; q.Difficulty = Hard; q.Bloom = Create }},
		{"different marks and source", func(q *Question) { q.Marks = 9; q.Source = "another file" }},
		{"the options typed in another order", func(q *Question) {
			q.Options[0], q.Options[2] = q.Options[2], q.Options[0]
		}},
	}
	for _, tc := range same {
		t.Run("same: "+tc.name, func(t *testing.T) {
			other := mcq("Q-1", "Optics", Easy, Remember, "What is the speed of light in a vacuum?", "3 x 10^8 m/s", "3 x 10^6 m/s", "zero")
			tc.edit(&other)
			if other.Fingerprint() != base.Fingerprint() {
				t.Fatal("the same question fingerprinted differently")
			}
		})
	}

	different := []struct {
		name string
		edit func(*Question)
	}{
		{"a changed word", func(q *Question) { q.Stem = "What is the speed of sound in a vacuum?" }},
		{"a changed inequality", func(q *Question) { q.Stem = "Is x > 2?" }},
		{"an extra option", func(q *Question) { q.Options = append(q.Options, Option{ID: "o9", Text: "one"}) }},
		{"a reworded option", func(q *Question) { q.Options[1].Text = "3 x 10^7 m/s" }},
	}
	for _, tc := range different {
		t.Run("different: "+tc.name, func(t *testing.T) {
			other := mcq("Q-1", "Optics", Easy, Remember, "What is the speed of light in a vacuum?", "3 x 10^8 m/s", "3 x 10^6 m/s", "zero")
			tc.edit(&other)
			if other.Fingerprint() == base.Fingerprint() {
				t.Fatal("two different questions fingerprinted the same")
			}
		})
	}
}

// TestNormaliseGivesEveryOptionItsOwnIdentity: without this the answer key
// could not be bound to an option at all.
func TestNormaliseGivesEveryOptionItsOwnIdentity(t *testing.T) {
	q := Question{
		ID: "Q-1", Stem: "stem", Topic: "Optics", Difficulty: Easy, Bloom: Remember,
		Options: []Option{
			{Text: "a", Correct: true},
			{ID: "dup", Text: "b"},
			{ID: "dup", Text: "c"},
			{ID: " ", Text: "d"},
		},
	}
	q.Normalise()
	seen := map[string]bool{}
	for i, o := range q.Options {
		if o.ID == "" {
			t.Fatalf("option %d has no id", i)
		}
		if seen[o.ID] {
			t.Fatalf("option %d reuses the id %q", i, o.ID)
		}
		seen[o.ID] = true
	}
	if err := q.Validate(); err != nil {
		t.Fatalf("after normalising, the question is still invalid: %v", err)
	}
	if q.Marks != 1 || q.Type != Single {
		t.Errorf("defaults not applied: marks %d type %q", q.Marks, q.Type)
	}
}

func TestLetter(t *testing.T) {
	cases := map[int]string{0: "A", 1: "B", 25: "Z", 26: "?", -1: "?"}
	for position, want := range cases {
		if got := Letter(position); got != want {
			t.Errorf("Letter(%d) = %q, want %q", position, got, want)
		}
	}
}

func TestSortQuestionsIsStableAcrossTopics(t *testing.T) {
	qs := []Question{
		mcq("Q-3", "optics", Hard, Create, "s", "a", "b"),
		mcq("Q-1", "Optics", Easy, Remember, "s", "a", "b"),
		mcq("Q-2", "Acoustics", Medium, Apply, "s", "a", "b"),
	}
	SortQuestions(qs)
	want := []string{"Q-2", "Q-1", "Q-3"}
	for i, id := range want {
		if qs[i].ID != id {
			t.Fatalf("order %v, expected %v", []string{qs[0].ID, qs[1].ID, qs[2].ID}, want)
		}
	}
}
