package qbank

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// mcq builds a single-correct question whose correct option is the one whose
// text is given, so the tests below can say what the answer is in words rather
// than by position.
func mcq(id, topic string, d Difficulty, b Bloom, stem string, correct string, others ...string) Question {
	q := Question{ID: id, Topic: topic, Difficulty: d, Bloom: b, Marks: 1, Type: Single, Stem: stem}
	q.Options = append(q.Options, Option{ID: "o1", Text: correct, Correct: true})
	for i, text := range others {
		q.Options = append(q.Options, Option{ID: fmt.Sprintf("o%d", i+2), Text: text})
	}
	q.Normalise()
	return q
}

// bankOf builds n questions on one topic at one difficulty and level.
func bankOf(prefix, topic string, d Difficulty, b Bloom, n int) []Question {
	out := make([]Question, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, mcq(fmt.Sprintf("%s-%d", prefix, i), topic, d, b,
			fmt.Sprintf("%s question %d (%s)", topic, i, prefix),
			fmt.Sprintf("right %d", i), fmt.Sprintf("wrong %da", i), fmt.Sprintf("wrong %db", i), fmt.Sprintf("wrong %dc", i)))
	}
	return out
}

func mustGenerate(t *testing.T, questions []Question, recent map[string]RecentUse, req Request) Paper {
	t.Helper()
	if req.PaperID == "" {
		req.PaperID = "P-1"
	}
	paper, err := Generate(questions, recent, req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return paper
}

func simpleBlueprint(cells ...Cell) Blueprint {
	return Blueprint{Name: "test", Title: "Test paper", Cells: cells}
}

// answerTextOf returns the text of the option the key points at, by taking the
// key's letter and reading the option printed under that letter. This is the
// candidate's-eye view: whatever the key says, this is the answer they would be
// marked against.
func answerTextOf(t *testing.T, it Item) string {
	t.Helper()
	letters, err := it.AnswerLetters()
	if err != nil {
		t.Fatalf("AnswerLetters: %v", err)
	}
	if len(letters) != 1 {
		t.Fatalf("expected one answer letter, got %v", letters)
	}
	for _, o := range it.Options {
		if o.Letter == letters[0] {
			return o.Text
		}
	}
	t.Fatalf("the key points at letter %s, which is not on the paper", letters[0])
	return ""
}

// TestKeyIsBoundToTheOptionNotThePosition is the test this whole tool is
// arranged around. Shuffling the options must move the letter on the key, not
// the answer. A key that stored "C" would pass on the seed where nothing moved
// and be wrong for a whole batch on every other one.
func TestKeyIsBoundToTheOptionNotThePosition(t *testing.T) {
	const theAnswer = "kelvin"
	question := mcq("Q-1", "Thermodynamics", Easy, Remember,
		"The SI unit of thermodynamic temperature is the", theAnswer,
		"degree Celsius", "joule", "calorie")
	blueprint := simpleBlueprint(Cell{Topic: "Thermodynamics", Count: 1})

	moved := 0
	for seed := int64(1); seed <= 40; seed++ {
		paper := mustGenerate(t, []Question{question}, nil, Request{
			Blueprint: blueprint, Seed: seed, ShuffleOptions: true, PaperID: "P-1",
		})
		item := paper.Items[0]
		if got := answerTextOf(t, item); got != theAnswer {
			t.Fatalf("seed %d: the key points at %q, but the correct option is %q", seed, got, theAnswer)
		}
		if item.Options[0].Text != theAnswer {
			moved++
		}
	}
	// If the shuffle never moved the answer off the first position the test
	// above would be vacuous, so prove it moved.
	if moved == 0 {
		t.Fatal("the shuffle never moved the correct option, so this test proved nothing")
	}
	t.Logf("the correct option printed under a letter other than A on %d of 40 seeds", moved)
}

// TestShufflingOptionsKeepsEveryOption makes sure the shuffle is a permutation
// and never drops or duplicates a choice.
func TestShufflingOptionsKeepsEveryOption(t *testing.T) {
	question := mcq("Q-1", "Topic", Easy, Remember, "stem", "a", "b", "c", "d", "e", "f")
	for seed := int64(1); seed <= 25; seed++ {
		paper := mustGenerate(t, []Question{question}, nil, Request{
			Blueprint: simpleBlueprint(Cell{Count: 1}), Seed: seed, ShuffleOptions: true,
		})
		seen := map[string]int{}
		for i, o := range paper.Items[0].Options {
			seen[o.Text]++
			if o.Letter != Letter(i) {
				t.Fatalf("seed %d: option %d printed as %s", seed, i, o.Letter)
			}
		}
		if len(seen) != len(question.Options) {
			t.Fatalf("seed %d: %d distinct options out of %d", seed, len(seen), len(question.Options))
		}
		for text, count := range seen {
			if count != 1 {
				t.Fatalf("seed %d: option %q appears %d times", seed, text, count)
			}
		}
	}
}

// TestNoShuffleKeepsTheAuthorsOrder covers "All of the above": an option that
// is nonsense anywhere but last.
func TestNoShuffleKeepsTheAuthorsOrder(t *testing.T) {
	question := mcq("Q-1", "Topic", Easy, Remember, "Which of these is a metal?",
		"All of the above", "iron", "copper", "zinc")
	question.NoShuffle = true
	for seed := int64(1); seed <= 20; seed++ {
		paper := mustGenerate(t, []Question{question}, nil, Request{
			Blueprint: simpleBlueprint(Cell{Count: 1}), Seed: seed, ShuffleOptions: true,
		})
		if got := paper.Items[0].Options[0].Text; got != "All of the above" {
			t.Fatalf("seed %d: a question marked noShuffle was reordered (%q is first)", seed, got)
		}
		if got := answerTextOf(t, paper.Items[0]); got != "All of the above" {
			t.Fatalf("seed %d: key points at %q", seed, got)
		}
	}
}

// TestSameSeedReproducesThePaper is the audit requirement: the same seed over
// the same bank must rebuild the same paper, question for question and option
// for option, so a stored seed answers "which paper did batch A sit?".
func TestSameSeedReproducesThePaper(t *testing.T) {
	questions := append(bankOf("T", "Thermodynamics", Easy, Remember, 12), bankOf("K", "Kinematics", Hard, Apply, 12)...)
	blueprint := simpleBlueprint(
		Cell{Topic: "Thermodynamics", Difficulty: Easy, Count: 4},
		Cell{Topic: "Kinematics", Difficulty: Hard, Count: 3},
	)
	req := Request{Blueprint: blueprint, Seed: 20287, ShuffleOptions: true, ShuffleQuestions: true, PaperID: "P-1"}

	first := mustGenerate(t, questions, nil, req)
	second := mustGenerate(t, questions, nil, req)
	firstJSON, _ := json.Marshal(first)
	secondJSON, _ := json.Marshal(second)
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("the same seed produced a different paper:\n%s\n%s", firstJSON, secondJSON)
	}

	// The question order in the data file must not change the paper either —
	// candidates are drawn in a fixed order and then shuffled by the seed.
	reversed := make([]Question, len(questions))
	for i := range questions {
		reversed[i] = questions[len(questions)-1-i]
	}
	third := mustGenerate(t, reversed, nil, req)
	thirdJSON, _ := json.Marshal(third)
	if string(thirdJSON) != string(firstJSON) {
		t.Fatal("reordering the bank's data file changed the paper, so a stored seed would not reproduce it")
	}
}

// TestDifferentSeedsVary proves the seed is doing something: different seeds
// must select or order differently, or there would be no point storing one.
func TestDifferentSeedsVary(t *testing.T) {
	questions := bankOf("T", "Thermodynamics", Easy, Remember, 20)
	blueprint := simpleBlueprint(Cell{Topic: "Thermodynamics", Count: 5})
	seen := map[string]bool{}
	for seed := int64(1); seed <= 12; seed++ {
		paper := mustGenerate(t, questions, nil, Request{Blueprint: blueprint, Seed: seed, ShuffleOptions: true})
		seen[strings.Join(paper.QuestionIDs(), ",")] = true
	}
	if len(seen) < 2 {
		t.Fatalf("twelve seeds produced %d distinct selections", len(seen))
	}
}

// TestShortfallsAreReportedCellByCell walks the cases a centre actually hits.
func TestShortfallsAreReportedCellByCell(t *testing.T) {
	onlyHard := bankOf("H", "Optics", Hard, Apply, 5)

	cases := []struct {
		name        string
		questions   []Question
		blueprint   Blueprint
		shortOnCell map[int]int // cell index -> how many short
		wantReason  string
		wantWarning string
	}{
		{
			name:        "a topic with only hard questions when the blueprint wants easy ones",
			questions:   onlyHard,
			blueprint:   simpleBlueprint(Cell{Topic: "Optics", Difficulty: Easy, Count: 3}),
			shortOnCell: map[int]int{0: 3},
			wantReason:  "holds no question tagged Optics · easy",
		},
		{
			name:        "a blueprint demanding more questions than the bank holds in total",
			questions:   onlyHard,
			blueprint:   simpleBlueprint(Cell{Topic: "Optics", Count: 9}),
			shortOnCell: map[int]int{0: 4},
			wantReason:  "holds only 5 question(s)",
			wantWarning: "the bank holds 5 fully tagged",
		},
		{
			name:      "a topic the bank has never heard of",
			questions: onlyHard,
			blueprint: simpleBlueprint(Cell{Topic: "Astrophysics", Count: 2}),

			shortOnCell: map[int]int{0: 2},
			wantReason:  "holds no question tagged Astrophysics",
		},
		{
			name:      "one line is met and another is short",
			questions: onlyHard,
			blueprint: simpleBlueprint(
				Cell{Topic: "Optics", Difficulty: Hard, Count: 2},
				Cell{Topic: "Optics", Difficulty: Medium, Count: 4},
			),
			shortOnCell: map[int]int{1: 4},
			wantReason:  "holds no question tagged Optics · medium",
		},
		{
			name:      "two lines competing for the same questions",
			questions: onlyHard,
			blueprint: simpleBlueprint(
				Cell{Topic: "Optics", Count: 4},
				Cell{Topic: "Optics", Bloom: Apply, Count: 3},
			),
			shortOnCell: map[int]int{1: 2},
			wantReason:  "needed by other lines of this blueprint",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paper := mustGenerate(t, tc.questions, nil, Request{Blueprint: tc.blueprint, Seed: 7, ShuffleOptions: true})
			if paper.Complete() {
				t.Fatalf("the paper reported itself complete; it carries %d of %d questions", len(paper.Items), tc.blueprint.Total())
			}
			got := map[int]int{}
			for _, s := range paper.Shortfalls {
				got[s.CellIndex] = s.Short
				if s.Filled+s.Short != s.Required {
					t.Errorf("line %d: filled %d + short %d does not add to the required %d", s.CellIndex, s.Filled, s.Short, s.Required)
				}
				if s.Reason == "" {
					t.Errorf("line %d is short with no reason given", s.CellIndex)
				}
			}
			if len(got) != len(tc.shortOnCell) {
				t.Fatalf("shortfalls on %v, expected on %v", got, tc.shortOnCell)
			}
			for cell, short := range tc.shortOnCell {
				if got[cell] != short {
					t.Errorf("line %d short by %d, expected %d", cell, got[cell], short)
				}
			}
			if tc.wantReason != "" {
				joined := ""
				for _, s := range paper.Shortfalls {
					joined += s.Reason + "\n"
				}
				if !strings.Contains(joined, tc.wantReason) {
					t.Errorf("no shortfall reason mentioned %q; reasons were:\n%s", tc.wantReason, joined)
				}
			}
			if tc.wantWarning != "" && !strings.Contains(strings.Join(paper.Warnings, "\n"), tc.wantWarning) {
				t.Errorf("no warning mentioned %q; warnings were %v", tc.wantWarning, paper.Warnings)
			}
			// However short it is, the paper and its key must still be
			// internally sound, and it must declare itself incomplete to the
			// candidate.
			if problems := paper.KeyBroken(); len(problems) > 0 {
				t.Errorf("the key of a short paper is broken: %v", problems)
			}
			student := paper.ForStudents()
			if !student.Incomplete || len(student.ShortLines) == 0 {
				t.Error("a short paper did not stamp itself incomplete on the candidate's copy")
			}
		})
	}
}

// TestAssignmentIsMaximal is why the selection uses augmenting paths rather
// than a greedy fill. The wide line could take the only question the narrow
// line can use; a correct assignment moves it on, and a wrong one reports a
// gap in the bank that is not there.
func TestAssignmentIsMaximal(t *testing.T) {
	questions := []Question{
		mcq("Q-1", "Optics", Hard, Evaluate, "the only evaluate question", "right", "wrong"),
		mcq("Q-2", "Optics", Hard, Apply, "an apply question", "right", "wrong"),
	}
	// The first line matches both questions; the second only matches Q-1. A
	// greedy fill that gave Q-1 to the first line would report the second as
	// unfillable.
	blueprint := simpleBlueprint(
		Cell{Topic: "Optics", Count: 1},
		Cell{Topic: "Optics", Bloom: Evaluate, Count: 1},
	)
	paper := mustGenerate(t, questions, nil, Request{Blueprint: blueprint, Seed: 3, ShuffleOptions: true})
	if !paper.Complete() {
		t.Fatalf("both lines can be filled, but the tool reported %d shortfall(s): %+v", len(paper.Shortfalls), paper.Shortfalls)
	}
	if len(paper.Items) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(paper.Items))
	}
}

// TestNoRepeatWindowHoldsQuestionsBack checks the exclusion itself, and that
// when the exclusion is what makes a blueprint unsatisfiable the tool says so
// and names the trade-off instead of quietly reusing a recent question.
func TestNoRepeatWindowHoldsQuestionsBack(t *testing.T) {
	questions := bankOf("T", "Thermodynamics", Easy, Remember, 6)
	blueprint := simpleBlueprint(Cell{Topic: "Thermodynamics", Count: 4})

	// Four of the six were on the last paper.
	recent := map[string]RecentUse{
		"T-1": {Papers: 1, LastID: "P-1"}, "T-2": {Papers: 1, LastID: "P-1"},
		"T-3": {Papers: 1, LastID: "P-1"}, "T-4": {Papers: 1, LastID: "P-1"},
	}

	paper := mustGenerate(t, questions, recent, Request{
		Blueprint: blueprint, Seed: 11, ExcludeRecent: 1, ShuffleOptions: true,
	})
	for _, id := range paper.QuestionIDs() {
		if recent[id].Papers > 0 {
			t.Fatalf("%s was on a recent paper and was used anyway", id)
		}
	}
	if paper.Complete() {
		t.Fatal("only two questions are outside the no-repeat window, so this blueprint cannot be met")
	}
	if paper.Shortfalls[0].Excluded != 4 || paper.Shortfalls[0].Available != 2 {
		t.Errorf("diagnosis wrong: %+v", paper.Shortfalls[0])
	}
	warnings := strings.Join(paper.Warnings, "\n")
	if !strings.Contains(warnings, "no-repeat window is what makes this blueprint unsatisfiable") {
		t.Errorf("the trade-off was not named; warnings were %v", paper.Warnings)
	}
	if !strings.Contains(warnings, "would fill 2 of the 2 missing") {
		t.Errorf("the trade-off did not say how much relaxing it would buy; warnings were %v", paper.Warnings)
	}

	// With the window switched off the same blueprint is met, and no warning
	// about the window is produced.
	full := mustGenerate(t, questions, recent, Request{Blueprint: blueprint, Seed: 11, ShuffleOptions: true})
	if !full.Complete() {
		t.Fatalf("without the window the blueprint should be met: %+v", full.Shortfalls)
	}
	if len(full.Warnings) != 0 {
		t.Errorf("a complete paper carried warnings: %v", full.Warnings)
	}
}

// TestUntaggedQuestionsAreNeverSelected: a question with a missing tag stays in
// the bank, is reported, and never silently fills a blueprint line — including
// a line that asks for "any topic".
func TestUntaggedQuestionsAreNeverSelected(t *testing.T) {
	noTopic := mcq("Q-1", "", Easy, Remember, "a question nobody tagged", "right", "wrong")
	noDifficulty := mcq("Q-2", "Optics", "", Remember, "no difficulty", "right", "wrong")
	noBloom := mcq("Q-3", "Optics", Easy, "", "no level", "right", "wrong")
	tagged := mcq("Q-4", "Optics", Easy, Remember, "a properly tagged question", "right", "wrong")
	retired := mcq("Q-5", "Optics", Easy, Remember, "a retired question", "right", "wrong")
	retired.Retired = true

	questions := []Question{noTopic, noDifficulty, noBloom, tagged, retired}
	paper := mustGenerate(t, questions, nil, Request{
		Blueprint: simpleBlueprint(Cell{Count: 4}), Seed: 5, ShuffleOptions: true,
	})
	if len(paper.Items) != 1 || paper.Items[0].QuestionID != "Q-4" {
		t.Fatalf("expected only the tagged question, got %v", paper.QuestionIDs())
	}
	if paper.Complete() {
		t.Fatal("three of the four questions asked for could not be filled, and the paper said it was complete")
	}
	if paper.Shortfalls[0].Short != 3 {
		t.Errorf("expected to be 3 short, was %d", paper.Shortfalls[0].Short)
	}
}

// TestMultiCorrectAndShortAnswerKeys covers the two question shapes beyond a
// plain MCQ.
func TestMultiCorrectAndShortAnswerKeys(t *testing.T) {
	multi := Question{
		ID: "Q-1", Topic: "Optics", Difficulty: Medium, Bloom: Understand, Marks: 2, Type: Multi,
		Stem: "Which of these are transverse waves?",
		Options: []Option{
			{ID: "o1", Text: "light", Correct: true},
			{ID: "o2", Text: "sound in air"},
			{ID: "o3", Text: "a wave on a string", Correct: true},
			{ID: "o4", Text: "a longitudinal pressure wave"},
		},
	}
	short := Question{
		ID: "Q-2", Topic: "Optics", Difficulty: Hard, Bloom: Analyse, Marks: 5, Type: Short,
		Stem: "Explain why a prism disperses white light.", ModelAnswer: "The refractive index varies with wavelength.",
	}
	for _, q := range []Question{multi, short} {
		if err := q.Validate(); err != nil {
			t.Fatalf("%s: %v", q.ID, err)
		}
	}

	for seed := int64(1); seed <= 20; seed++ {
		paper := mustGenerate(t, []Question{multi, short}, nil, Request{
			Blueprint: simpleBlueprint(Cell{Topic: "Optics", Count: 2}), Seed: seed, ShuffleOptions: true,
		})
		for _, it := range paper.Items {
			answer, err := it.Answer()
			if err != nil {
				t.Fatalf("seed %d, %s: %v", seed, it.QuestionID, err)
			}
			switch it.QuestionID {
			case "Q-1":
				letters := strings.Split(answer, ", ")
				if len(letters) != 2 {
					t.Fatalf("seed %d: a multi-correct key printed %q", seed, answer)
				}
				texts := map[string]bool{}
				for _, letter := range letters {
					for _, o := range it.Options {
						if o.Letter == letter {
							texts[o.Text] = true
						}
					}
				}
				if !texts["light"] || !texts["a wave on a string"] {
					t.Fatalf("seed %d: the key %q points at %v, not at the two transverse waves", seed, answer, texts)
				}
			case "Q-2":
				if answer != short.ModelAnswer {
					t.Fatalf("seed %d: short answer key was %q", seed, answer)
				}
				if len(it.Options) != 0 {
					t.Fatalf("seed %d: a short answer question was given options", seed)
				}
			}
		}
		if paper.TotalMarks() != 7 {
			t.Fatalf("seed %d: total marks %d, expected 7", seed, paper.TotalMarks())
		}
	}
}

// TestStudentPaperCarriesNoAnswer is the commercial-asset guard: whatever is
// handed to a candidate must not contain the key, in any field, under any
// name.
func TestStudentPaperCarriesNoAnswer(t *testing.T) {
	questions := []Question{
		mcq("Q-1", "Optics", Easy, Remember, "stem one", "the correct answer text", "wrong one", "wrong two"),
		{ID: "Q-2", Topic: "Optics", Difficulty: Hard, Bloom: Analyse, Marks: 5, Type: Short,
			Stem: "stem two", ModelAnswer: "a model answer nobody should see"},
	}
	paper := mustGenerate(t, questions, nil, Request{
		Blueprint: simpleBlueprint(Cell{Topic: "Optics", Count: 2}), Seed: 9, ShuffleOptions: true,
	})

	encoded, err := json.Marshal(paper.ForStudents())
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	// The field names, not the word: an option's own text is allowed to
	// contain "correct", and on this question it does.
	for _, forbidden := range []string{"a model answer nobody should see", "correctOptionID", "modelAnswer", `"correct"`} {
		if strings.Contains(text, forbidden) {
			t.Errorf("the candidate's copy contains %q:\n%s", forbidden, text)
		}
	}
	// The option texts themselves must still be there, including the right
	// one — it is an option, after all.
	if !strings.Contains(text, "the correct answer text") {
		t.Error("the candidate's copy lost an option")
	}
}

// TestKeyReportsABrokenPaperLoudly: if a stored paper's correct option is not
// among the options printed on it, the key must say so rather than print a
// shorter list that reads as fine.
func TestKeyReportsABrokenPaperLoudly(t *testing.T) {
	paper := Paper{ID: "P-1", Items: []Item{{
		Number: 1, QuestionID: "Q-1", Type: Single, Marks: 1,
		Options:          []ItemOption{{OptionID: "o1", Letter: "A", Text: "a"}, {OptionID: "o2", Letter: "B", Text: "b"}},
		CorrectOptionIDs: []string{"o9"},
	}}}
	if _, err := paper.Items[0].AnswerLetters(); err == nil {
		t.Fatal("a correct option that is not on the paper was accepted")
	}
	problems := paper.KeyBroken()
	if len(problems) != 1 || !strings.Contains(problems[0], "cannot be trusted") {
		t.Fatalf("expected one loud problem, got %v", problems)
	}
	key := paper.Key()
	if key[0].Answer != "" || key[0].Broken == "" {
		t.Fatalf("the key printed an answer for a broken item: %+v", key[0])
	}

	// A paper that records no correct option at all is just as broken.
	none := Item{Number: 2, Type: Single, Options: []ItemOption{{OptionID: "o1", Letter: "A"}}}
	if _, err := none.Answer(); err == nil {
		t.Fatal("an item with no recorded answer produced a key entry")
	}
	empty := Item{Number: 3, Type: Short}
	if _, err := empty.Answer(); err == nil {
		t.Fatal("a short answer item with no model answer produced a key entry")
	}
}

// TestGenerateRejectsAnImpossibleRequest covers the refusals.
func TestGenerateRejectsAnImpossibleRequest(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"no cells", Request{Blueprint: Blueprint{Title: "t"}, PaperID: "P-1"}, "at least one line"},
		{"no title", Request{Blueprint: Blueprint{Cells: []Cell{{Count: 1}}}, PaperID: "P-1"}, "paper title"},
		{"no id", Request{Blueprint: simpleBlueprint(Cell{Count: 1})}, "needs an id"},
		{"too many questions", Request{Blueprint: simpleBlueprint(Cell{Count: MaxPaperQuestions + 1}), PaperID: "P-1"}, "at most"},
		{"two identical lines", Request{Blueprint: simpleBlueprint(Cell{Topic: "Optics", Count: 1}, Cell{Topic: "optics", Count: 2}), PaperID: "P-1"}, "ask for the same thing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Generate(nil, nil, tc.req)
			if err == nil {
				t.Fatal("expected a refusal")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

// TestCoverageCountsWhatThePaperActuallyCovers.
func TestCoverageCountsWhatThePaperActuallyCovers(t *testing.T) {
	questions := append(bankOf("E", "Optics", Easy, Remember, 4), bankOf("H", "Optics", Hard, Apply, 4)...)
	paper := mustGenerate(t, questions, nil, Request{
		Blueprint: simpleBlueprint(
			Cell{Topic: "Optics", Difficulty: Easy, Count: 3},
			Cell{Topic: "Optics", Difficulty: Hard, Count: 2},
		),
		Seed: 4, ShuffleOptions: true,
	})
	rows := paper.Coverage()
	if len(rows) != 2 {
		t.Fatalf("expected two coverage rows, got %+v", rows)
	}
	if rows[0].Difficulty != Easy || rows[0].Questions != 3 {
		t.Errorf("first row %+v", rows[0])
	}
	if rows[1].Difficulty != Hard || rows[1].Questions != 2 {
		t.Errorf("second row %+v", rows[1])
	}
}
