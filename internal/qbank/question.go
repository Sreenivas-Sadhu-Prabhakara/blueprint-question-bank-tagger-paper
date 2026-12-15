package qbank

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Option is one choice under a multiple choice question.
//
// The ID is the point of this type. An answer key that records "the answer is
// C" is wrong the moment the options are shuffled, and wrong silently: the
// paper looks right, the key looks right, and a whole batch is marked against
// the wrong letter. So nothing in this tool ever stores a letter or a position
// as the answer. The correct answer is the identity of an option, and the
// letter it prints under is worked out from where that option ended up after
// the shuffle.
type Option struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

// Question is one item in the bank, with its tags.
type Question struct {
	ID      string   `json:"id"`
	Stem    string   `json:"stem"`
	Type    QType    `json:"type"`
	Options []Option `json:"options,omitempty"`

	// ModelAnswer is what the key prints for a short-answer question. It is
	// also an answer, so it travels with the key and never with the paper.
	ModelAnswer string `json:"modelAnswer,omitempty"`

	Topic      string     `json:"topic"`
	Difficulty Difficulty `json:"difficulty"`
	Bloom      Bloom      `json:"bloom"`
	Marks      int        `json:"marks"`

	// NoShuffle keeps the options in the order the author wrote them. This
	// exists for one real reason: an option reading "All of the above" or
	// "None of these" is nonsense in any position but the last, and shuffling
	// it is the second classic way to ruin a paper.
	NoShuffle bool `json:"noShuffle,omitempty"`

	Source  string `json:"source,omitempty"`
	Notes   string `json:"notes,omitempty"`
	AddedOn string `json:"addedOn,omitempty"`
	Retired bool   `json:"retired,omitempty"`
}

// maxOptions caps a question's choices. Nothing in the logic needs a cap; the
// printed letters do, because past Z there is no next letter.
const maxOptions = 26

// Letter is the printed label of the position'th option: A, B, C...
func Letter(position int) string {
	if position < 0 || position >= maxOptions {
		return "?"
	}
	return string(rune('A' + position))
}

// TagGaps lists the tags a question is missing. A question with any gap is
// never put on a paper — not even on a cell that asks for "any topic" — because
// a blueprint is a statement about coverage and an untagged question covers
// nothing. The gaps are reported so the operator can fill them, rather than
// the question being dropped quietly.
func (q Question) TagGaps() []string {
	var gaps []string
	if NormaliseTopic(q.Topic) == "" {
		gaps = append(gaps, "topic")
	}
	if q.Difficulty == "" {
		gaps = append(gaps, "difficulty")
	}
	if q.Bloom == "" {
		gaps = append(gaps, "Bloom's level")
	}
	return gaps
}

// Usable reports whether the generator may draw this question. Retired
// questions and incompletely tagged ones stay in the bank and stay visible;
// they are simply not candidates.
func (q Question) Usable() bool { return !q.Retired && len(q.TagGaps()) == 0 }

// CorrectIDs is the identity of every correct option, in the author's order.
func (q Question) CorrectIDs() []string {
	ids := make([]string, 0, len(q.Options))
	for _, o := range q.Options {
		if o.Correct {
			ids = append(ids, o.ID)
		}
	}
	return ids
}

// Normalise tidies the stored shape of a question: whitespace, option IDs,
// marks. It does not reject anything — Validate does that — so a question read
// from an old data file keeps working.
func (q *Question) Normalise() {
	q.ID = strings.TrimSpace(q.ID)
	q.Stem = strings.TrimSpace(q.Stem)
	q.Topic = NormaliseTopic(q.Topic)
	q.Source = strings.TrimSpace(q.Source)
	q.Notes = strings.TrimSpace(q.Notes)
	q.ModelAnswer = strings.TrimSpace(q.ModelAnswer)
	if q.Type == "" {
		q.Type = Single
	}
	if q.Marks <= 0 {
		q.Marks = 1
	}
	if q.Type == Short {
		q.Options = nil
		return
	}
	used := map[string]bool{}
	for i := range q.Options {
		q.Options[i].Text = strings.TrimSpace(q.Options[i].Text)
		id := strings.TrimSpace(q.Options[i].ID)
		// An option with no ID, or one that collides with an earlier option,
		// gets a fresh positional one. Collisions must not survive: two
		// options sharing an ID would make the answer ambiguous after a
		// shuffle, which is the whole failure this type exists to prevent.
		if id == "" || used[id] {
			id = fmt.Sprintf("o%d", i+1)
			for used[id] {
				id += "x"
			}
		}
		used[id] = true
		q.Options[i].ID = id
	}
}

// Validate refuses a question the tool cannot put on a paper truthfully.
func (q Question) Validate() error {
	if q.ID == "" {
		return fmt.Errorf("a question needs an id")
	}
	if q.Stem == "" {
		return fmt.Errorf("question %s has no text", q.ID)
	}
	if q.Marks <= 0 {
		return fmt.Errorf("question %s is worth %d marks; marks must be at least 1", q.ID, q.Marks)
	}
	switch q.Type {
	case Short:
		if len(q.Options) > 0 {
			return fmt.Errorf("question %s is a short answer question, so it cannot carry options", q.ID)
		}
		if q.ModelAnswer == "" {
			return fmt.Errorf("question %s is a short answer question with no model answer, so no key can be printed for it", q.ID)
		}
		return nil
	case Single, Multi:
	default:
		return fmt.Errorf("question %s has type %q; use single, multi or short", q.ID, q.Type)
	}
	if len(q.Options) < 2 {
		return fmt.Errorf("question %s has %d options; a choice needs at least 2", q.ID, len(q.Options))
	}
	if len(q.Options) > maxOptions {
		return fmt.Errorf("question %s has %d options; this tool prints at most %d (A to Z)", q.ID, len(q.Options), maxOptions)
	}
	seen := map[string]bool{}
	for i, o := range q.Options {
		if o.Text == "" {
			return fmt.Errorf("question %s: option %s is empty", q.ID, Letter(i))
		}
		if o.ID == "" {
			return fmt.Errorf("question %s: option %s has no id", q.ID, Letter(i))
		}
		if seen[o.ID] {
			return fmt.Errorf("question %s: two options share the id %q, so its answer key could not be trusted after a shuffle", q.ID, o.ID)
		}
		seen[o.ID] = true
	}
	correct := len(q.CorrectIDs())
	switch q.Type {
	case Single:
		if correct != 1 {
			return fmt.Errorf("question %s is marked as having one correct answer but %d of its options are flagged correct", q.ID, correct)
		}
	case Multi:
		if correct < 2 {
			return fmt.Errorf("question %s is marked as having more than one correct answer but only %d is flagged correct; set it to single or flag the others", q.ID, correct)
		}
		if correct == len(q.Options) {
			return fmt.Errorf("question %s has every option flagged correct, which cannot be marked", q.ID)
		}
	}
	return nil
}

// Fingerprint identifies a question by what it says, not by its id, so the
// same question imported twice from two teachers' files is recognised as one.
//
// It covers the stem and the set of option texts, with the options sorted so
// that a copy whose choices were typed in a different order still matches. It
// deliberately ignores the tags, the marks and the source: two files disagreeing
// about a question's difficulty are still two copies of one question, and that
// disagreement is something the operator should see rather than a reason to
// keep both.
func (q Question) Fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", collapse(q.Stem))
	fmt.Fprintf(h, "%s\n", q.Type)
	texts := make([]string, 0, len(q.Options))
	for _, o := range q.Options {
		texts = append(texts, collapse(o.Text))
	}
	sort.Strings(texts)
	for _, t := range texts {
		fmt.Fprintf(h, "%s\n", t)
	}
	if q.Type == Short {
		fmt.Fprintf(h, "%s\n", collapse(q.ModelAnswer))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// collapse reduces text to what it says: lower case, single spaces, no
// surrounding whitespace. Punctuation is kept, because "x > 2" and "x < 2" are
// not the same question.
func collapse(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// SortQuestions orders a listing: topic, then difficulty, then Bloom's level,
// then id, so the same bank always reads in the same order.
func SortQuestions(qs []Question) {
	sort.SliceStable(qs, func(i, j int) bool {
		a, b := qs[i], qs[j]
		ta, tb := strings.ToLower(a.Topic), strings.ToLower(b.Topic)
		if ta != tb {
			return ta < tb
		}
		if a.Difficulty != b.Difficulty {
			return difficultyRank(a.Difficulty) < difficultyRank(b.Difficulty)
		}
		if a.Bloom != b.Bloom {
			return bloomRank(a.Bloom) < bloomRank(b.Bloom)
		}
		return a.ID < b.ID
	})
}
