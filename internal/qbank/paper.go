package qbank

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// ItemOption is one option as it is printed on one paper.
//
// It carries no correctness flag of any kind. This is not tidiness: the struct
// the student's paper is built from must be incapable of holding the answer,
// so that no template bug, no debug dump and no stray JSON field can leak the
// key. The answer lives on the Item, as the identity of the right options, and
// the printed letter is derived from this slice's order.
type ItemOption struct {
	OptionID string `json:"optionID"`
	Letter   string `json:"letter"`
	Text     string `json:"text"`
}

// Item is one question as it appears on one paper: the text as it was at the
// time, the options in the order they were printed, and the identity of the
// correct ones.
//
// The stem and the option texts are a snapshot. A reprint two years later has
// to show what the batch actually sat, even if the question has since been
// edited or deleted from the bank.
type Item struct {
	Number     int        `json:"number"`
	QuestionID string     `json:"questionID"`
	Stem       string     `json:"stem"`
	Type       QType      `json:"type"`
	Marks      int        `json:"marks"`
	Topic      string     `json:"topic"`
	Difficulty Difficulty `json:"difficulty"`
	Bloom      Bloom      `json:"bloom"`
	CellIndex  int        `json:"cellIndex"`

	Options []ItemOption `json:"options,omitempty"`

	// CorrectOptionIDs and ModelAnswer are the answer. They are on the paper
	// record, which lives in the operator's data file, and they are stripped
	// out of anything handed to a student by Paper.ForStudents.
	CorrectOptionIDs []string `json:"correctOptionIDs,omitempty"`
	ModelAnswer      string   `json:"modelAnswer,omitempty"`
}

// AnswerLetters works out what the key prints for this item, by finding each
// correct option's identity in the printed order and taking its letter.
//
// This is the function the whole design exists for. Nothing anywhere stores
// "the answer is C"; the letter is computed, after the shuffle, from the
// option the author actually flagged.
//
// An error means the paper record is broken — a correct option that is not
// among the printed ones — and the key must say so loudly rather than print a
// short answer list that looks fine.
func (it Item) AnswerLetters() ([]string, error) {
	if it.Type == Short {
		return nil, nil
	}
	at := make(map[string]int, len(it.Options))
	for i, o := range it.Options {
		at[o.OptionID] = i
	}
	positions := make([]int, 0, len(it.CorrectOptionIDs))
	for _, id := range it.CorrectOptionIDs {
		pos, ok := at[id]
		if !ok {
			return nil, fmt.Errorf("question %d (%s): the correct option %q is not among the options printed on this paper, so its key cannot be trusted",
				it.Number, it.QuestionID, id)
		}
		positions = append(positions, pos)
	}
	if len(positions) == 0 {
		return nil, fmt.Errorf("question %d (%s): this paper records no correct option for it", it.Number, it.QuestionID)
	}
	sort.Ints(positions)
	letters := make([]string, 0, len(positions))
	for _, pos := range positions {
		letters = append(letters, Letter(pos))
	}
	return letters, nil
}

// Answer is the printed key entry for one item: letters for a choice question,
// the model answer for a short one.
func (it Item) Answer() (string, error) {
	if it.Type == Short {
		if strings.TrimSpace(it.ModelAnswer) == "" {
			return "", fmt.Errorf("question %d (%s): this paper records no model answer for it", it.Number, it.QuestionID)
		}
		return it.ModelAnswer, nil
	}
	letters, err := it.AnswerLetters()
	if err != nil {
		return "", err
	}
	return strings.Join(letters, ", "), nil
}

// Shortfall is one blueprint line that could not be filled, and why.
//
// Reporting this precisely is the difference between a tool a head of
// department can rely on and one that quietly hands back an unbalanced paper.
type Shortfall struct {
	CellIndex int  `json:"cellIndex"`
	Cell      Cell `json:"cell"`
	Required  int  `json:"required"`
	Filled    int  `json:"filled"`
	Short     int  `json:"short"`

	// The diagnosis, counted over the whole bank.
	Matching     int `json:"matching"`     // questions that fit this line at all
	Excluded     int `json:"excluded"`     // of those, held back as recently used
	TakenByOther int `json:"takenByOther"` // of those, used by another line of this paper
	Available    int `json:"available"`    // matching, minus excluded

	Reason string `json:"reason"`
}

// Paper is a generated paper: what it asked for, what seed produced it, and
// every question as it was printed.
type Paper struct {
	ID        string `json:"id"`
	Code      string `json:"code,omitempty"`
	CreatedAt string `json:"createdAt"`
	SatOn     string `json:"satOn,omitempty"`
	Batch     string `json:"batch,omitempty"`

	// Seed and Blueprint are what makes the paper reproducible: the same seed
	// over the same bank rebuilds this paper, question for question and option
	// for option.
	Seed      int64     `json:"seed"`
	Blueprint Blueprint `json:"blueprint"`

	// BankFingerprint is the state of the question bank at generation time.
	// A regeneration that produces a different paper is explained by this
	// having changed — a question edited, retired or added since.
	BankFingerprint string `json:"bankFingerprint"`

	ShuffleOptions   bool `json:"shuffleOptions"`
	ShuffleQuestions bool `json:"shuffleQuestions"`
	ExcludeRecent    int  `json:"excludeRecent"`

	Items []Item `json:"items"`

	// Shortfalls is empty on a paper that meets its blueprint. When it is not,
	// AcceptedShort records that a human was shown the gaps and chose to go
	// ahead, and the printed sheet carries the stamp.
	Shortfalls    []Shortfall `json:"shortfalls,omitempty"`
	AcceptedShort bool        `json:"acceptedShort,omitempty"`

	// Warnings are the things the operator has to be told about this paper in
	// words: that the bank is too small for the blueprint, or that the
	// no-repeat window is what made it unsatisfiable and what the trade-off is.
	Warnings []string `json:"warnings,omitempty"`
}

// Complete reports whether the paper met its blueprint in full.
func (p Paper) Complete() bool { return len(p.Shortfalls) == 0 }

// TotalMarks adds up what the paper is out of.
func (p Paper) TotalMarks() int {
	total := 0
	for _, it := range p.Items {
		total += it.Marks
	}
	return total
}

// QuestionIDs lists the bank questions this paper used, in printed order.
func (p Paper) QuestionIDs() []string {
	ids := make([]string, 0, len(p.Items))
	for _, it := range p.Items {
		ids = append(ids, it.QuestionID)
	}
	return ids
}

// StudentItem is one question with nothing that could give the answer away.
type StudentItem struct {
	Number  int          `json:"number"`
	Stem    string       `json:"stem"`
	Type    QType        `json:"type"`
	Marks   int          `json:"marks"`
	Options []ItemOption `json:"options,omitempty"`
}

// StudentPaper is the paper as a candidate sees it.
//
// It is a separate type rather than a filtered Paper so that the question of
// "could the key leak into this?" is answered by reading the struct: there is
// no field it could travel in. The topic, difficulty and Bloom's tags are left
// off as well — a candidate who can see which questions are tagged hard has
// been told something about the marking.
type StudentPaper struct {
	ID              string        `json:"id"`
	Code            string        `json:"code,omitempty"`
	Title           string        `json:"title"`
	Subtitle        string        `json:"subtitle,omitempty"`
	DurationMinutes int           `json:"durationMinutes,omitempty"`
	Instructions    []string      `json:"instructions,omitempty"`
	TotalMarks      int           `json:"totalMarks"`
	Items           []StudentItem `json:"items"`

	// Incomplete and Shortfall are the DRAFT stamp. A paper that did not meet
	// its blueprint says so on its face, in the candidate's copy too, because
	// a paper nobody was told was short is the failure this guards against.
	Incomplete bool     `json:"incomplete,omitempty"`
	ShortLines []string `json:"shortLines,omitempty"`
}

// ForStudents builds the candidate's copy.
func (p Paper) ForStudents() StudentPaper {
	out := StudentPaper{
		ID:              p.ID,
		Code:            p.Code,
		Title:           p.Blueprint.Title,
		Subtitle:        p.Blueprint.Subtitle,
		DurationMinutes: p.Blueprint.DurationMinutes,
		Instructions:    append([]string{}, p.Blueprint.Instructions...),
		TotalMarks:      p.TotalMarks(),
		Items:           make([]StudentItem, 0, len(p.Items)),
	}
	for _, it := range p.Items {
		student := StudentItem{Number: it.Number, Stem: it.Stem, Type: it.Type, Marks: it.Marks}
		student.Options = append(student.Options, it.Options...)
		out.Items = append(out.Items, student)
	}
	if !p.Complete() {
		out.Incomplete = true
		for _, s := range p.Shortfalls {
			out.ShortLines = append(out.ShortLines, fmt.Sprintf("%s — %d short of %d", s.Cell.Describe(), s.Short, s.Required))
		}
	}
	return out
}

// KeyEntry is one line of the answer key.
type KeyEntry struct {
	Number     int        `json:"number"`
	QuestionID string     `json:"questionID"`
	Type       QType      `json:"type"`
	Marks      int        `json:"marks"`
	Topic      string     `json:"topic"`
	Difficulty Difficulty `json:"difficulty"`
	Bloom      Bloom      `json:"bloom"`
	Answer     string     `json:"answer"`
	Broken     string     `json:"broken,omitempty"`
}

// Key builds the answer key, deriving every letter from the option identities
// and the printed order. A broken entry is reported in place rather than
// dropped, so a key is never short of a line without saying why.
func (p Paper) Key() []KeyEntry {
	out := make([]KeyEntry, 0, len(p.Items))
	for _, it := range p.Items {
		entry := KeyEntry{
			Number: it.Number, QuestionID: it.QuestionID, Type: it.Type, Marks: it.Marks,
			Topic: it.Topic, Difficulty: it.Difficulty, Bloom: it.Bloom,
		}
		answer, err := it.Answer()
		if err != nil {
			entry.Broken = err.Error()
		} else {
			entry.Answer = answer
		}
		out = append(out, entry)
	}
	return out
}

// KeyBroken reports every item whose key could not be derived. The interface
// and the printed key both lead with this: a key with a hole in it must not
// look like a key.
func (p Paper) KeyBroken() []string {
	var problems []string
	for _, entry := range p.Key() {
		if entry.Broken != "" {
			problems = append(problems, entry.Broken)
		}
	}
	return problems
}

// CoverageRow is one line of the "what did this paper actually cover" table,
// which is how a head of department checks the blueprint was honoured.
type CoverageRow struct {
	Topic      string     `json:"topic"`
	Difficulty Difficulty `json:"difficulty"`
	Bloom      Bloom      `json:"bloom"`
	Questions  int        `json:"questions"`
	Marks      int        `json:"marks"`
}

// Coverage counts the paper by topic, difficulty and Bloom's level.
func (p Paper) Coverage() []CoverageRow {
	index := map[CoverageRow]*CoverageRow{}
	for _, it := range p.Items {
		key := CoverageRow{Topic: it.Topic, Difficulty: it.Difficulty, Bloom: it.Bloom}
		row, ok := index[key]
		if !ok {
			copyOf := key
			row = &copyOf
			index[key] = row
		}
		row.Questions++
		row.Marks += it.Marks
	}
	out := make([]CoverageRow, 0, len(index))
	for _, row := range index {
		out = append(out, *row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ta, tb := strings.ToLower(a.Topic), strings.ToLower(b.Topic)
		if ta != tb {
			return ta < tb
		}
		if a.Difficulty != b.Difficulty {
			return difficultyRank(a.Difficulty) < difficultyRank(b.Difficulty)
		}
		return bloomRank(a.Bloom) < bloomRank(b.Bloom)
	})
	return out
}

// fingerprintQuestions hashes the usable content of the bank, so a paper can
// record what it was generated against. Any change that could alter a
// regeneration — a question added, retired, re-tagged, re-worded, or its
// correct option moved — changes this value.
func fingerprintQuestions(questions []Question) string {
	lines := make([]string, 0, len(questions))
	for _, q := range questions {
		if !q.Usable() {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s|%s|%s|%s|%d|%s|%t|%s",
			q.ID, q.Topic, q.Difficulty, q.Bloom, q.Marks, q.Type, q.NoShuffle, collapse(q.Stem))
		for _, o := range q.Options {
			fmt.Fprintf(&b, "|%s:%t:%s", o.ID, o.Correct, collapse(o.Text))
		}
		if q.Type == Short {
			fmt.Fprintf(&b, "|%s", collapse(q.ModelAnswer))
		}
		lines = append(lines, b.String())
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, line := range lines {
		fmt.Fprintf(h, "%s\n", line)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
