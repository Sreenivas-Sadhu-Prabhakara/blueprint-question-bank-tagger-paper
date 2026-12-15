package qbank

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The CSV shape below is THIS TOOL'S OWN working layout. It is not a standard
// and no examination board publishes one; it exists so a bank living in Word
// files and spreadsheets can be got in and out of this tool in one piece. It
// is defined here, in one file, and nowhere else.
//
//	id          optional; blank means "give it a new one"
//	topic       the operator's own words
//	difficulty  easy | medium | hard
//	bloom       remember | understand | apply | analyse | evaluate | create
//	marks       whole number, at least 1 (blank means 1)
//	type        single | multi | short (blank means single)
//	noshuffle   y to keep the options in the order written
//	stem        the question text
//	options     the choices, separated by |
//	answer      the correct letters (A, or A|C), or the model answer for a short question
//	source      where the question came from
//	notes       anything else
//
// The answer column holds letters because that is how a question is typed in a
// Word file. They are read against the order of the options column in the same
// row and immediately converted into the identity of those options, so a later
// shuffle moves the letter and never the answer.
var csvHeader = []string{
	"id", "topic", "difficulty", "bloom", "marks", "type", "noshuffle",
	"stem", "options", "answer", "source", "notes",
}

// optionSeparator splits the options and the answer letters in a cell.
const optionSeparator = "|"

// ImportReport is what an import tells the operator. Nothing is counted as
// imported that was not, and nothing is dropped without a line here naming the
// row it came from: a silent import of 380 rows out of 400 is the worst thing
// this file could do.
type ImportReport struct {
	Rows       int      `json:"rows"`
	Imported   int      `json:"imported"`
	Updated    int      `json:"updated"`
	Duplicates []string `json:"duplicates"`
	Errors     []string `json:"errors"`
	Warnings   []string `json:"warnings"`
}

// Failed reports whether anything was rejected. The interface leads with this
// rather than with the count that succeeded.
func (r ImportReport) Failed() bool { return len(r.Errors) > 0 || len(r.Duplicates) > 0 }

func (r *ImportReport) init() {
	r.Duplicates = []string{}
	r.Errors = []string{}
	r.Warnings = []string{}
}

// ReadQuestionsCSV reads the tool's own CSV layout.
//
// It returns the rows it could read and a report naming every row it could
// not, so a file with three bad rows imports the other three hundred and
// ninety-seven and says exactly which three were left out.
func ReadQuestionsCSV(r io.Reader) ([]Question, ImportReport, error) {
	report := ImportReport{}
	report.init()

	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, report, fmt.Errorf("that file is not readable as CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, report, fmt.Errorf("that file is empty")
	}

	column, err := headerIndex(records[0])
	if err != nil {
		return nil, report, err
	}
	width := len(records[0])

	questions := []Question{}
	seen := map[string]int{} // fingerprint -> the line it was first seen on
	for line, record := range records[1:] {
		lineNo := line + 2 // 1-based, and the header is line 1
		if blankRecord(record) {
			continue
		}
		report.Rows++
		// A row with more fields than the header has columns is a row whose
		// commas were not quoted, and reading it against the header positions
		// would quietly put half a sentence in the wrong column. One of these
		// cost a model answer in testing, so it is an error and not a shrug.
		if len(record) > width {
			report.Errors = append(report.Errors, fmt.Sprintf(
				"line %d has %d fields where the header has %d — a comma inside a cell has to be inside \"quotes\", or every column after it is read as the wrong one. The text that has shifted begins %q",
				lineNo, len(record), width, shiftedText(record, column)))
			continue
		}
		q, err := questionFromRecord(record, column)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			continue
		}
		if first, dup := seen[q.Fingerprint()]; dup {
			report.Duplicates = append(report.Duplicates,
				fmt.Sprintf("line %d says the same thing as line %d, so it was not imported twice", lineNo, first))
			continue
		}
		seen[q.Fingerprint()] = lineNo
		if gaps := q.TagGaps(); len(gaps) > 0 {
			report.Warnings = append(report.Warnings,
				fmt.Sprintf("line %d has no %s, so it is in the bank but cannot be put on a paper until it is tagged", lineNo, strings.Join(gaps, " and no ")))
		}
		questions = append(questions, q)
	}
	return questions, report, nil
}

// headerIndex maps the column names in the file to their positions, so the
// columns may be in any order and a file may leave out the ones it does not
// use. Anything not in the layout is reported rather than ignored: a column
// called "answer_key" that this tool skipped silently would be an answer key
// thrown away.
func headerIndex(header []string) (map[string]int, error) {
	known := map[string]bool{}
	for _, name := range csvHeader {
		known[name] = true
	}
	column := map[string]int{}
	var unknown []string
	for i, raw := range header {
		name := normaliseTag(raw)
		switch {
		case name == "":
			continue
		case known[name]:
			if _, repeated := column[name]; repeated {
				return nil, fmt.Errorf("that file has two %q columns; this tool will not guess which one holds the data", name)
			}
			column[name] = i
		default:
			unknown = append(unknown, strings.TrimSpace(raw))
		}
	}
	if _, ok := column["stem"]; !ok {
		return nil, fmt.Errorf("that file has no \"stem\" column, so there is nothing to read as a question; the columns this tool reads are: %s", strings.Join(csvHeader, ", "))
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("this file has column(s) this tool does not read: %s. Rename or remove them so nothing in them is silently dropped; the columns it reads are: %s",
			strings.Join(unknown, ", "), strings.Join(csvHeader, ", "))
	}
	return column, nil
}

// shiftedText finds something from the overlong row to quote back, so the
// operator can see which cell their stray comma is in. It takes the first
// field after the stem that is not where a column expects it.
func shiftedText(record []string, column map[string]int) string {
	after := column["stem"]
	for i := after + 1; i < len(record); i++ {
		if text := strings.TrimSpace(record[i]); text != "" && strings.ContainsAny(text, " ") {
			return text
		}
	}
	for i := len(record) - 1; i >= 0; i-- {
		if text := strings.TrimSpace(record[i]); text != "" {
			return text
		}
	}
	return ""
}

func blankRecord(record []string) bool {
	for _, field := range record {
		if strings.TrimSpace(field) != "" {
			return false
		}
	}
	return true
}

func field(record []string, column map[string]int, name string) string {
	at, ok := column[name]
	if !ok || at >= len(record) {
		return ""
	}
	return strings.TrimSpace(record[at])
}

// questionFromRecord builds one question from one CSV row, binding the answer
// letters to the identity of the options in the same row.
func questionFromRecord(record []string, column map[string]int) (Question, error) {
	q := Question{
		ID:     field(record, column, "id"),
		Stem:   field(record, column, "stem"),
		Topic:  field(record, column, "topic"),
		Source: field(record, column, "source"),
		Notes:  field(record, column, "notes"),
	}
	if q.Stem == "" {
		return Question{}, fmt.Errorf("there is no question text in the stem column")
	}

	var err error
	if q.Difficulty, err = ParseDifficulty(field(record, column, "difficulty")); err != nil {
		return Question{}, err
	}
	if q.Bloom, err = ParseBloom(field(record, column, "bloom")); err != nil {
		return Question{}, err
	}
	rawType := field(record, column, "type")
	if q.Type, err = ParseQType(rawType); err != nil {
		return Question{}, err
	}
	if raw := field(record, column, "marks"); raw != "" {
		marks, convErr := strconv.Atoi(raw)
		if convErr != nil || marks < 1 {
			return Question{}, fmt.Errorf("%q is not a number of marks", raw)
		}
		q.Marks = marks
	} else {
		q.Marks = 1
	}
	switch normaliseTag(field(record, column, "noshuffle")) {
	case "", "n", "no", "false", "0":
	case "y", "yes", "true", "1", "fixed":
		q.NoShuffle = true
	default:
		return Question{}, fmt.Errorf("%q is not yes or no in the noshuffle column", field(record, column, "noshuffle"))
	}

	answer := field(record, column, "answer")
	rawOptions := field(record, column, "options")

	if q.Type == Short {
		if rawOptions != "" {
			return Question{}, fmt.Errorf("a short answer question cannot have options; remove them or set the type to single or multi")
		}
		if answer == "" {
			return Question{}, fmt.Errorf("a short answer question needs a model answer in the answer column")
		}
		q.ModelAnswer = answer
		q.Normalise()
		return q, validateImported(q)
	}

	for i, text := range strings.Split(rawOptions, optionSeparator) {
		if text = strings.TrimSpace(text); text != "" {
			q.Options = append(q.Options, Option{ID: fmt.Sprintf("o%d", i+1), Text: text})
		}
	}
	if len(q.Options) < 2 {
		return Question{}, fmt.Errorf("a choice question needs at least 2 options in the options column, separated by %q", optionSeparator)
	}
	if answer == "" {
		return Question{}, fmt.Errorf("there is no answer for this question; a question with no answer cannot go on a paper with a key")
	}
	for _, letter := range strings.Split(answer, optionSeparator) {
		letter = strings.TrimSpace(strings.ToUpper(letter))
		if letter == "" {
			continue
		}
		if len(letter) != 1 || letter[0] < 'A' || letter[0] > 'Z' {
			return Question{}, fmt.Errorf("%q is not an option letter; write the answer as a letter such as A, or as A%sC for more than one", letter, optionSeparator)
		}
		at := int(letter[0] - 'A')
		if at >= len(q.Options) {
			return Question{}, fmt.Errorf("the answer is given as %s but this question has only %d option(s)", letter, len(q.Options))
		}
		if q.Options[at].Correct {
			return Question{}, fmt.Errorf("the answer names option %s twice", letter)
		}
		q.Options[at].Correct = true
	}
	// A row with no type column that names two answers is a multi-correct
	// question written the ordinary way, so the shape is inferred. A row whose
	// type column explicitly says "single" and then names two answers is a
	// contradiction inside one row, and it is reported rather than resolved:
	// picking either reading would quietly change somebody's paper.
	if len(q.CorrectIDs()) > 1 && q.Type == Single {
		if rawType != "" {
			return Question{}, fmt.Errorf("the type column says %q but the answer names %d options; set the type to multi or leave one answer", rawType, len(q.CorrectIDs()))
		}
		q.Type = Multi
	}
	q.Normalise()
	return q, validateImported(q)
}

// validateImported checks an imported row, allowing the id column to be blank:
// a file written by hand usually has no ids in it and the bank gives each row
// one as it is added.
func validateImported(q Question) error {
	if q.ID == "" {
		q.ID = "(new)"
	}
	return q.Validate()
}

// WriteQuestionsCSV writes the bank out in the same layout it reads.
func WriteQuestionsCSV(w io.Writer, questions []Question) error {
	out := csv.NewWriter(w)
	if err := out.Write(csvHeader); err != nil {
		return err
	}
	for _, q := range questions {
		texts := make([]string, 0, len(q.Options))
		letters := make([]string, 0, len(q.Options))
		for i, o := range q.Options {
			texts = append(texts, o.Text)
			if o.Correct {
				letters = append(letters, Letter(i))
			}
		}
		answer := strings.Join(letters, optionSeparator)
		if q.Type == Short {
			answer = q.ModelAnswer
		}
		noShuffle := "n"
		if q.NoShuffle {
			noShuffle = "y"
		}
		notes := q.Notes
		if q.Retired {
			notes = strings.TrimSpace("retired. " + notes)
		}
		record := []string{
			q.ID, q.Topic, string(q.Difficulty), string(q.Bloom), strconv.Itoa(q.Marks), string(q.Type), noShuffle,
			q.Stem, strings.Join(texts, optionSeparator), answer, q.Source, notes,
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteKeyCSV writes one paper's answer key, for marking by hand or by a
// scanner. Every letter in it is derived from the printed order of that
// paper's options, and a broken entry is written as a loud cell rather than
// left blank.
func WriteKeyCSV(w io.Writer, p Paper) error {
	out := csv.NewWriter(w)
	header := []string{"paper", "code", "seed", "question", "questionID", "topic", "difficulty", "bloom", "marks", "answer"}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, entry := range p.Key() {
		answer := entry.Answer
		if entry.Broken != "" {
			answer = "!! " + entry.Broken
		}
		record := []string{
			p.ID, p.Code, strconv.FormatInt(p.Seed, 10), strconv.Itoa(entry.Number), entry.QuestionID,
			entry.Topic, string(entry.Difficulty), string(entry.Bloom), strconv.Itoa(entry.Marks), answer,
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// SampleCSV is the layout with two rows in it, offered in the interface so the
// first import is a file the operator edits rather than a format they guess.
func SampleCSV() string {
	var b strings.Builder
	_ = WriteQuestionsCSV(&b, []Question{
		{
			ID: "", Topic: "Thermodynamics", Difficulty: Easy, Bloom: Remember, Marks: 1, Type: Single,
			Stem: "The SI unit of thermodynamic temperature is the",
			Options: []Option{
				{ID: "o1", Text: "kelvin", Correct: true},
				{ID: "o2", Text: "degree Celsius"},
				{ID: "o3", Text: "joule"},
				{ID: "o4", Text: "calorie"},
			},
			Source: "in-house",
		},
		{
			ID: "", Topic: "Thermodynamics", Difficulty: Hard, Bloom: Analyse, Marks: 2, Type: Short,
			Stem:        "A gas is compressed adiabatically. State what happens to its internal energy and why.",
			ModelAnswer: "Internal energy rises: no heat is exchanged, so the work done on the gas goes entirely into internal energy.",
		},
	})
	return b.String()
}
