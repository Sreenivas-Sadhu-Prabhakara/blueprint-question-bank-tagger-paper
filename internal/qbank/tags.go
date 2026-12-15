// Package qbank is the whole of the question bank and the paper generator:
// the tag vocabulary, the duplicate check, the blueprint, the assignment of
// questions to blueprint cells, the seeded shuffle, and the answer key.
//
// Nothing in this package touches the network, the clock (except where a
// caller passes a date in) or the filesystem. It is all pure functions over
// values, so every rule in it is tested directly rather than through the
// interface.
package qbank

import (
	"fmt"
	"sort"
	"strings"
)

// Difficulty is the three-level scale almost every centre already uses on its
// own question papers. It is deliberately not a number: "difficulty 7" invites
// an average, and the average of a hard question and an easy one is not a
// medium question.
type Difficulty string

const (
	Easy   Difficulty = "easy"
	Medium Difficulty = "medium"
	Hard   Difficulty = "hard"
)

// Difficulties lists the scale in order, easiest first.
func Difficulties() []Difficulty { return []Difficulty{Easy, Medium, Hard} }

// Bloom is the cognitive level of a question, on the six levels of the revised
// Bloom's taxonomy (Anderson & Krathwohl, 2001). The spelling of the fourth
// level is the British "analyse"; the parser accepts "analyze" too, because
// half the question banks in this part of the world are typed the American way.
type Bloom string

const (
	Remember   Bloom = "remember"
	Understand Bloom = "understand"
	Apply      Bloom = "apply"
	Analyse    Bloom = "analyse"
	Evaluate   Bloom = "evaluate"
	Create     Bloom = "create"
)

// Blooms lists the six levels, lowest first.
func Blooms() []Bloom {
	return []Bloom{Remember, Understand, Apply, Analyse, Evaluate, Create}
}

// QType is the shape of a question, which decides what the answer key prints
// and whether the options may be shuffled at all.
type QType string

const (
	// Single: one correct option out of several. The key prints one letter.
	Single QType = "single"
	// Multi: more than one correct option. The key prints every letter.
	Multi QType = "multi"
	// Short: no options. The key prints the model answer the author wrote.
	Short QType = "short"
)

// QTypes lists the supported question shapes.
func QTypes() []QType { return []QType{Single, Multi, Short} }

// Label gives a difficulty its printed name.
func (d Difficulty) Label() string {
	switch d {
	case Easy:
		return "Easy"
	case Medium:
		return "Medium"
	case Hard:
		return "Hard"
	case "":
		return "(not tagged)"
	}
	return string(d)
}

// Label gives a Bloom's level its printed name.
func (b Bloom) Label() string {
	switch b {
	case Remember:
		return "Remember"
	case Understand:
		return "Understand"
	case Apply:
		return "Apply"
	case Analyse:
		return "Analyse"
	case Evaluate:
		return "Evaluate"
	case Create:
		return "Create"
	case "":
		return "(not tagged)"
	}
	return string(b)
}

// Label gives a question shape its printed name.
func (t QType) Label() string {
	switch t {
	case Single:
		return "One correct answer"
	case Multi:
		return "More than one correct answer"
	case Short:
		return "Short answer"
	case "":
		return "(not tagged)"
	}
	return string(t)
}

// ParseDifficulty reads a difficulty from a form field or a spreadsheet cell.
// An empty string parses to the empty difficulty without complaint: "not
// tagged" is a real state that an import has to be able to carry, and the
// generator refuses to use such a question rather than guessing a level for it.
func ParseDifficulty(raw string) (Difficulty, error) {
	switch normaliseTag(raw) {
	case "":
		return "", nil
	case "easy", "e", "low", "basic", "1":
		return Easy, nil
	case "medium", "med", "m", "moderate", "average", "2":
		return Medium, nil
	case "hard", "h", "difficult", "high", "tough", "3":
		return Hard, nil
	}
	return "", fmt.Errorf("%q is not a difficulty: use easy, medium or hard", strings.TrimSpace(raw))
}

// ParseBloom reads a Bloom's level, accepting both spellings of "analyse" and
// the older verb forms that still appear on printed blueprints.
func ParseBloom(raw string) (Bloom, error) {
	switch normaliseTag(raw) {
	case "":
		return "", nil
	case "remember", "remembering", "knowledge", "recall", "k", "1":
		return Remember, nil
	case "understand", "understanding", "comprehension", "comprehend", "u", "2":
		return Understand, nil
	case "apply", "applying", "application", "a", "3":
		return Apply, nil
	case "analyse", "analyze", "analysing", "analyzing", "analysis", "4":
		return Analyse, nil
	case "evaluate", "evaluating", "evaluation", "synthesis", "5":
		return Evaluate, nil
	case "create", "creating", "creation", "6":
		return Create, nil
	}
	return "", fmt.Errorf("%q is not a Bloom's level: use remember, understand, apply, analyse, evaluate or create", strings.TrimSpace(raw))
}

// ParseQType reads a question shape. An empty string means a single-answer
// multiple choice question, which is what the overwhelming majority of a
// coaching centre's bank is, so an import of a plain MCQ sheet needs no column
// for it.
func ParseQType(raw string) (QType, error) {
	switch normaliseTag(raw) {
	case "", "single", "mcq", "singlecorrect", "one", "scq":
		return Single, nil
	case "multi", "multiple", "msq", "multicorrect", "many":
		return Multi, nil
	case "short", "shortanswer", "subjective", "descriptive", "written":
		return Short, nil
	}
	return "", fmt.Errorf("%q is not a question type: use single, multi or short", strings.TrimSpace(raw))
}

// normaliseTag lower-cases, trims and collapses the punctuation a tag is
// typed with, so "Multi Correct", "multi-correct" and "MULTI_CORRECT" all
// arrive at the same place.
func normaliseTag(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ', r == '-', r == '_', r == '.', r == '/':
			// a separator inside a tag carries no meaning
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormaliseTopic tidies a topic name without changing what it says. Topics are
// the operator's own words — "Thermodynamics", "Kinematics", "Bookkeeping" —
// and the tool never invents, renames or merges them. It only collapses the
// whitespace, so "Heat  transfer" and "Heat transfer" are one topic rather
// than two.
func NormaliseTopic(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

// SortTopics orders topic names for display, case-insensitively, so a bank
// typed by three different people still reads as one list.
func SortTopics(topics []string) {
	sort.SliceStable(topics, func(i, j int) bool {
		li, lj := strings.ToLower(topics[i]), strings.ToLower(topics[j])
		if li != lj {
			return li < lj
		}
		return topics[i] < topics[j]
	})
}

// difficultyRank and bloomRank order the scales for display. An untagged value
// sorts last, where it is visible rather than buried in the middle.
func difficultyRank(d Difficulty) int {
	for i, known := range Difficulties() {
		if known == d {
			return i
		}
	}
	return len(Difficulties())
}

func bloomRank(b Bloom) int {
	for i, known := range Blooms() {
		if known == b {
			return i
		}
	}
	return len(Blooms())
}
