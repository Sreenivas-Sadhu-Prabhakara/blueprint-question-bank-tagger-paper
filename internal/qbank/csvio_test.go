package qbank

import (
	"strings"
	"testing"
)

const goodCSV = `id,topic,difficulty,bloom,marks,type,noshuffle,stem,options,answer,source,notes
,Thermodynamics,easy,remember,1,single,n,The SI unit of temperature is the,kelvin|degree Celsius|joule,A,textbook,
Q-50,Kinematics,hard,apply,2,multi,n,Which of these are vectors?,velocity|speed|force|mass,A|C,,
,Optics,medium,analyse,5,short,,Explain dispersion.,,Refractive index varies with wavelength.,,
`

func TestReadQuestionsCSV(t *testing.T) {
	questions, report, err := ReadQuestionsCSV(strings.NewReader(goodCSV))
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed() {
		t.Fatalf("a sound file reported problems: %+v", report)
	}
	if len(questions) != 3 || report.Rows != 3 {
		t.Fatalf("read %d questions from %d rows", len(questions), report.Rows)
	}

	// The answer letters are read against the options in the same row and
	// bound to those options' identity.
	first := questions[0]
	if first.Type != Single || len(first.CorrectIDs()) != 1 {
		t.Fatalf("first question %+v", first)
	}
	if first.Options[0].Text != "kelvin" || !first.Options[0].Correct {
		t.Errorf("the answer did not land on the kelvin option: %+v", first.Options)
	}
	if first.ID != "" {
		t.Errorf("a blank id column should stay blank for the bank to fill, got %q", first.ID)
	}

	second := questions[1]
	if second.ID != "Q-50" || second.Type != Multi || second.Marks != 2 {
		t.Fatalf("second question %+v", second)
	}
	correct := map[string]bool{}
	for _, o := range second.Options {
		if o.Correct {
			correct[o.Text] = true
		}
	}
	if !correct["velocity"] || !correct["force"] || len(correct) != 2 {
		t.Errorf("multi-correct answers landed on %v", correct)
	}

	third := questions[2]
	if third.Type != Short || third.ModelAnswer != "Refractive index varies with wavelength." || len(third.Options) != 0 {
		t.Fatalf("third question %+v", third)
	}
}

func TestReadQuestionsCSVNamesEveryBadRow(t *testing.T) {
	cases := []struct {
		name string
		row  string
		want string
	}{
		{"no question text", `,Optics,easy,remember,1,single,n,,a|b,A,,`, "no question text"},
		{"a bad difficulty", `,Optics,fiendish,remember,1,single,n,stem,a|b,A,,`, "not a difficulty"},
		{"a bad level", `,Optics,easy,pondering,1,single,n,stem,a|b,A,,`, "not a Bloom's level"},
		{"a bad type", `,Optics,easy,remember,1,essay,n,stem,a|b,A,,`, "not a question type"},
		{"bad marks", `,Optics,easy,remember,x,single,n,stem,a|b,A,,`, "not a number of marks"},
		{"zero marks", `,Optics,easy,remember,0,single,n,stem,a|b,A,,`, "not a number of marks"},
		{"one option", `,Optics,easy,remember,1,single,n,stem,a,A,,`, "at least 2 options"},
		{"no answer", `,Optics,easy,remember,1,single,n,stem,a|b,,,`, "no answer for this question"},
		{"an answer letter past the options", `,Optics,easy,remember,1,single,n,stem,a|b,D,,`, "only 2 option(s)"},
		{"an answer that is not a letter", `,Optics,easy,remember,1,single,n,stem,a|b,first,,`, "not an option letter"},
		{"the same answer twice", `,Optics,easy,remember,1,multi,n,stem,a|b|c,A|A,,`, "names option A twice"},
		{"single contradicted by two answers", `,Optics,easy,remember,1,single,n,stem,a|b|c,A|B,,`, "set the type to multi"},
		{"a short question with options", `,Optics,easy,remember,1,short,n,stem,a|b,an answer,,`, "cannot have options"},
		{"a short question with no model answer", `,Optics,easy,remember,1,short,n,stem,,,,`, "needs a model answer"},
		{"a bad noshuffle", `,Optics,easy,remember,1,single,maybe,stem,a|b,A,,`, "not yes or no"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			questions, report, err := ReadQuestionsCSV(strings.NewReader(strings.SplitN(goodCSV, "\n", 2)[0] + "\n" + tc.row + "\n"))
			if err != nil {
				t.Fatalf("the file itself was rejected: %v", err)
			}
			if len(questions) != 0 {
				t.Fatalf("a bad row was imported anyway: %+v", questions)
			}
			if len(report.Errors) != 1 {
				t.Fatalf("errors %v", report.Errors)
			}
			if !strings.Contains(report.Errors[0], tc.want) {
				t.Errorf("error %q does not mention %q", report.Errors[0], tc.want)
			}
			if !strings.HasPrefix(report.Errors[0], "line 2:") {
				t.Errorf("error %q does not name the line it came from", report.Errors[0])
			}
			if !report.Failed() {
				t.Error("the report did not declare itself failed")
			}
		})
	}
}

// TestImportingTheSameQuestionTwiceIsCaught: two teachers' files merged into
// one is exactly how a bank fills up with duplicates.
func TestImportingTheSameQuestionTwiceIsCaught(t *testing.T) {
	file := strings.SplitN(goodCSV, "\n", 2)[0] + "\n" +
		`,Optics,easy,remember,1,single,n,What is refraction?,bending|reflecting,A,,` + "\n" +
		`,Waves,hard,analyse,3,single,n,  what IS   refraction? ,reflecting|bending,B,,` + "\n"
	questions, report, err := ReadQuestionsCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(questions) != 1 {
		t.Fatalf("imported %d questions, expected the duplicate to be held back", len(questions))
	}
	if len(report.Duplicates) != 1 || !strings.Contains(report.Duplicates[0], "line 3 says the same thing as line 2") {
		t.Fatalf("duplicates %v", report.Duplicates)
	}
	if !report.Failed() {
		t.Error("a file with a duplicate in it reported success")
	}
}

func TestUntaggedRowsAreImportedAndReported(t *testing.T) {
	file := strings.SplitN(goodCSV, "\n", 2)[0] + "\n" +
		`,,,,1,single,n,A question nobody tagged,a|b,A,,` + "\n"
	questions, report, err := ReadQuestionsCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(questions) != 1 {
		t.Fatalf("an untagged row was dropped: %+v", report)
	}
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], "cannot be put on a paper until it is tagged") {
		t.Fatalf("warnings %v", report.Warnings)
	}
	if len(report.Errors) != 0 {
		t.Errorf("an untagged row was treated as an error: %v", report.Errors)
	}
}

func TestReadQuestionsCSVRejectsAFileItCannotReadWhole(t *testing.T) {
	cases := []struct {
		name string
		file string
		want string
	}{
		{"empty", "", "empty"},
		{"no stem column", "id,topic,difficulty\n1,Optics,easy\n", "no \"stem\" column"},
		{"a column this tool does not read", "stem,options,answer,answer_key\na,b|c,A,B\n", "does not read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ReadQuestionsCSV(strings.NewReader(tc.file))
			if err == nil {
				t.Fatalf("expected a refusal mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestColumnsMayBeInAnyOrder(t *testing.T) {
	file := "Stem,Answer,Options,Topic,Difficulty,Bloom\n" +
		"What is refraction?,B,reflecting|bending,Optics,easy,remember\n"
	questions, report, err := ReadQuestionsCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed() || len(questions) != 1 {
		t.Fatalf("questions %+v report %+v", questions, report)
	}
	q := questions[0]
	if !q.Options[1].Correct || q.Options[1].Text != "bending" {
		t.Fatalf("the answer landed on the wrong option: %+v", q.Options)
	}
	if q.Marks != 1 || q.Type != Single {
		t.Errorf("defaults not applied: %+v", q)
	}
}

func TestQuestionsCSVRoundTrip(t *testing.T) {
	original, _, err := ReadQuestionsCSV(strings.NewReader(goodCSV))
	if err != nil {
		t.Fatal(err)
	}
	for i := range original {
		if original[i].ID == "" {
			original[i].ID = Letter(i)
		}
	}
	var out strings.Builder
	if err := WriteQuestionsCSV(&out, original); err != nil {
		t.Fatal(err)
	}
	again, report, err := ReadQuestionsCSV(strings.NewReader(out.String()))
	if err != nil {
		t.Fatalf("the tool could not read back its own export: %v", err)
	}
	if report.Failed() {
		t.Fatalf("reading back its own export reported problems: %+v", report)
	}
	if len(again) != len(original) {
		t.Fatalf("exported %d questions and read back %d", len(original), len(again))
	}
	for i := range original {
		if original[i].Fingerprint() != again[i].Fingerprint() {
			t.Errorf("question %d changed across the round trip", i+1)
		}
		if original[i].Topic != again[i].Topic || original[i].Difficulty != again[i].Difficulty ||
			original[i].Bloom != again[i].Bloom || original[i].Marks != again[i].Marks {
			t.Errorf("question %d lost a tag: %+v vs %+v", i+1, original[i], again[i])
		}
		// The point of the round trip: the same options are still the correct
		// ones after a trip through letters and back.
		before, after := map[string]bool{}, map[string]bool{}
		for _, o := range original[i].Options {
			if o.Correct {
				before[o.Text] = true
			}
		}
		for _, o := range again[i].Options {
			if o.Correct {
				after[o.Text] = true
			}
		}
		if len(before) != len(after) {
			t.Fatalf("question %d: %d correct options became %d", i+1, len(before), len(after))
		}
		for text := range before {
			if !after[text] {
				t.Errorf("question %d: %q was correct and is not any more", i+1, text)
			}
		}
	}
}

func TestSampleCSVReadsBackCleanly(t *testing.T) {
	questions, report, err := ReadQuestionsCSV(strings.NewReader(SampleCSV()))
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed() || len(questions) != 2 {
		t.Fatalf("the sample file this tool hands out does not import: %+v / %+v", report, questions)
	}
}

func TestWriteKeyCSVMarksABrokenEntryLoudly(t *testing.T) {
	paper := Paper{ID: "P-1", Code: "SET-A", Seed: 7, Items: []Item{
		{Number: 1, QuestionID: "Q-1", Type: Single, Marks: 1, Topic: "Optics",
			Options:          []ItemOption{{OptionID: "o1", Letter: "A", Text: "a"}, {OptionID: "o2", Letter: "B", Text: "b"}},
			CorrectOptionIDs: []string{"o2"}},
		{Number: 2, QuestionID: "Q-2", Type: Single, Marks: 1, Topic: "Optics",
			Options:          []ItemOption{{OptionID: "o1", Letter: "A", Text: "a"}},
			CorrectOptionIDs: []string{"gone"}},
	}}
	var out strings.Builder
	if err := WriteKeyCSV(&out, paper); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("key CSV has %d lines", len(lines))
	}
	if !strings.Contains(lines[1], ",B") {
		t.Errorf("the sound entry did not print its letter: %s", lines[1])
	}
	if !strings.Contains(lines[2], "!!") {
		t.Errorf("a broken entry was written as if it were an answer: %s", lines[2])
	}
}

// TestARowWithUnquotedCommasIsRefused: a model answer or a stem with a comma
// in it, typed without quotes, shifts every later column along. Reading it
// against the header positions would put half a sentence in the source column
// and lose the rest, and the key would be short of an answer that looked fine.
func TestARowWithUnquotedCommasIsRefused(t *testing.T) {
	file := strings.SplitN(goodCSV, "\n", 2)[0] + "\n" +
		`,Optics,hard,evaluate,5,short,,Explain dispersion.,,Refractive index varies, so colours separate,,` + "\n"
	questions, report, err := ReadQuestionsCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(questions) != 0 {
		t.Fatalf("a row with unquoted commas was imported with its answer cut short: %+v", questions[0])
	}
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "inside \"quotes\"") {
		t.Fatalf("errors %v", report.Errors)
	}
	if !strings.Contains(report.Errors[0], "has 13 fields where the header has 12") {
		t.Errorf("the error does not say how the row is malformed: %s", report.Errors[0])
	}

	// Quoted properly, the same row imports whole.
	quoted := strings.SplitN(goodCSV, "\n", 2)[0] + "\n" +
		`,Optics,hard,evaluate,5,short,,Explain dispersion.,,"Refractive index varies, so colours separate",,` + "\n"
	questions, report, err = ReadQuestionsCSV(strings.NewReader(quoted))
	if err != nil || report.Failed() {
		t.Fatalf("the quoted row was refused: %v / %+v", err, report)
	}
	if questions[0].ModelAnswer != "Refractive index varies, so colours separate" {
		t.Fatalf("model answer came through as %q", questions[0].ModelAnswer)
	}
}

func TestTwoColumnsOfTheSameNameAreRefused(t *testing.T) {
	_, _, err := ReadQuestionsCSV(strings.NewReader("stem,answer,stem,options\na,A,b,x|y\n"))
	if err == nil || !strings.Contains(err.Error(), "two \"stem\" columns") {
		t.Fatalf("a file with a repeated column was accepted: %v", err)
	}
}
