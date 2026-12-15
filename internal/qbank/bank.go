package qbank

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Bank is everything the tool stores: the question bank, the saved blueprints
// and every paper that has been generated from it.
//
// The paper history is what the no-repeat window reads, and what answers "which
// paper did batch A actually sit?". Papers are therefore append-only: a paper
// can be withdrawn, which is recorded, but it is never edited and never
// deleted, because a generated paper is a record of what candidates were given.
type Bank struct {
	Centre     string      `json:"centre"`
	Questions  []Question  `json:"questions"`
	Blueprints []Blueprint `json:"blueprints"`
	Papers     []Paper     `json:"papers"`
	NextQuest  int         `json:"nextQuestionNumber"`
	NextPaper  int         `json:"nextPaperNumber"`
}

// New starts an empty bank.
func New() *Bank {
	return &Bank{Questions: []Question{}, Blueprints: []Blueprint{}, Papers: []Paper{}, NextQuest: 1, NextPaper: 1}
}

// Normalise tidies everything that was loaded from the data file, so an old
// file or one somebody edited by hand still works.
func (b *Bank) Normalise() {
	b.Centre = strings.TrimSpace(b.Centre)
	if b.Questions == nil {
		b.Questions = []Question{}
	}
	if b.Blueprints == nil {
		b.Blueprints = []Blueprint{}
	}
	if b.Papers == nil {
		b.Papers = []Paper{}
	}
	for i := range b.Questions {
		b.Questions[i].Normalise()
	}
	for i := range b.Blueprints {
		b.Blueprints[i].Normalise()
	}
	if b.NextQuest < 1 {
		b.NextQuest = 1
	}
	if b.NextPaper < 1 {
		b.NextPaper = 1
	}
	// Never hand out an id that is already in use, however the file got that
	// way.
	for _, q := range b.Questions {
		if n, ok := idNumber(q.ID, "Q"); ok && n >= b.NextQuest {
			b.NextQuest = n + 1
		}
	}
	for _, p := range b.Papers {
		if n, ok := idNumber(p.ID, "P"); ok && n >= b.NextPaper {
			b.NextPaper = n + 1
		}
	}
}

func idNumber(id, prefix string) (int, bool) {
	if !strings.HasPrefix(id, prefix+"-") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, prefix+"-"))
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

// NextQuestionID reserves the next question id.
func (b *Bank) NextQuestionID() string {
	id := fmt.Sprintf("Q-%d", b.NextQuest)
	b.NextQuest++
	return id
}

// NextPaperID reserves the next paper id.
func (b *Bank) NextPaperID() string {
	id := fmt.Sprintf("P-%d", b.NextPaper)
	b.NextPaper++
	return id
}

// Find returns a question by id.
func (b *Bank) Find(id string) (Question, int, bool) {
	for i, q := range b.Questions {
		if q.ID == id {
			return q, i, true
		}
	}
	return Question{}, -1, false
}

// FindPaper returns a paper by id.
func (b *Bank) FindPaper(id string) (Paper, int, bool) {
	for i, p := range b.Papers {
		if p.ID == id {
			return p, i, true
		}
	}
	return Paper{}, -1, false
}

// DuplicateOf returns the id of a question in the bank that says the same
// thing as the one given, ignoring the question's own id.
func (b *Bank) DuplicateOf(q Question) (string, bool) {
	fingerprint := q.Fingerprint()
	for _, existing := range b.Questions {
		if existing.ID != q.ID && existing.Fingerprint() == fingerprint {
			return existing.ID, true
		}
	}
	return "", false
}

// Put adds or replaces a question. A question already on a paper may be
// edited — a typo in a stem is worth fixing — but the papers already generated
// keep their own snapshot of the wording, so no past paper or key changes.
func (b *Bank) Put(q Question) (Question, error) {
	q.Normalise()
	if q.ID == "" {
		q.ID = b.NextQuestionID()
	}
	if err := q.Validate(); err != nil {
		return Question{}, err
	}
	if gaps := q.TagGaps(); len(gaps) > 0 {
		return Question{}, fmt.Errorf("question %s has no %s; a question has to be tagged before it can be used on a blueprint", q.ID, strings.Join(gaps, " and no "))
	}
	if other, dup := b.DuplicateOf(q); dup {
		return Question{}, fmt.Errorf("question %s already says the same thing; edit that one or retire it", other)
	}
	if _, at, ok := b.Find(q.ID); ok {
		b.Questions[at] = q
		return q, nil
	}
	b.Questions = append(b.Questions, q)
	return q, nil
}

// Retire takes a question out of circulation without destroying it. A paper
// that used it still reprints, and the question is still there to be looked
// at. There is no delete: a bank is the centre's asset and losing an item to a
// mis-click is not a recoverable mistake.
func (b *Bank) Retire(id string, retired bool) error {
	_, at, ok := b.Find(id)
	if !ok {
		return fmt.Errorf("there is no question %s in this bank", id)
	}
	b.Questions[at].Retired = retired
	return nil
}

// Tag changes a question's tags, which is the one bulk edit the tagging
// workflow needs: an import arrives untagged and gets tagged question by
// question. An empty value leaves that tag alone.
func (b *Bank) Tag(id, topic string, difficulty Difficulty, bloom Bloom, marks int) (Question, error) {
	q, at, ok := b.Find(id)
	if !ok {
		return Question{}, fmt.Errorf("there is no question %s in this bank", id)
	}
	if topic = NormaliseTopic(topic); topic != "" {
		q.Topic = topic
	}
	if difficulty != "" {
		q.Difficulty = difficulty
	}
	if bloom != "" {
		q.Bloom = bloom
	}
	if marks > 0 {
		q.Marks = marks
	}
	q.Normalise()
	if err := q.Validate(); err != nil {
		return Question{}, err
	}
	b.Questions[at] = q
	return q, nil
}

// Topics lists every topic in the bank, in display order.
func (b *Bank) Topics() []string {
	seen := map[string]string{}
	for _, q := range b.Questions {
		if q.Topic == "" {
			continue
		}
		seen[strings.ToLower(q.Topic)] = q.Topic
	}
	out := make([]string, 0, len(seen))
	for _, topic := range seen {
		out = append(out, topic)
	}
	SortTopics(out)
	return out
}

// Untagged lists the questions that cannot be put on any paper because a tag
// is missing, with the gaps named. This is surfaced in the interface as a
// count, not left to be discovered: an import of four hundred questions that
// quietly contributed nothing to a blueprint is the failure mode here.
type Untagged struct {
	ID   string   `json:"id"`
	Stem string   `json:"stem"`
	Gaps []string `json:"gaps"`
}

// UntaggedQuestions lists every question with a tag gap.
func (b *Bank) UntaggedQuestions() []Untagged {
	out := []Untagged{}
	for _, q := range b.Questions {
		if q.Retired {
			continue
		}
		if gaps := q.TagGaps(); len(gaps) > 0 {
			out = append(out, Untagged{ID: q.ID, Stem: q.Stem, Gaps: gaps})
		}
	}
	return out
}

// Count is one cell of the bank's own coverage grid: how many questions it
// holds at a topic, difficulty and Bloom's level. This is what tells a centre
// where its bank is thin before a blueprint discovers it.
type Count struct {
	Topic      string     `json:"topic"`
	Difficulty Difficulty `json:"difficulty"`
	Bloom      Bloom      `json:"bloom"`
	Questions  int        `json:"questions"`
}

// Grid counts the usable bank by topic, difficulty and Bloom's level.
func (b *Bank) Grid() []Count {
	index := map[Count]*Count{}
	for _, q := range b.Questions {
		if !q.Usable() {
			continue
		}
		key := Count{Topic: q.Topic, Difficulty: q.Difficulty, Bloom: q.Bloom}
		row, ok := index[key]
		if !ok {
			copyOf := key
			row = &copyOf
			index[key] = row
		}
		row.Questions++
	}
	out := make([]Count, 0, len(index))
	for _, row := range index {
		out = append(out, *row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, c := out[i], out[j]
		ta, tc := strings.ToLower(a.Topic), strings.ToLower(c.Topic)
		if ta != tc {
			return ta < tc
		}
		if a.Difficulty != c.Difficulty {
			return difficultyRank(a.Difficulty) < difficultyRank(c.Difficulty)
		}
		return bloomRank(a.Bloom) < bloomRank(c.Bloom)
	})
	return out
}

// Stats is the one-line summary at the top of the interface.
type Stats struct {
	Total    int `json:"total"`
	Usable   int `json:"usable"`
	Retired  int `json:"retired"`
	Untagged int `json:"untagged"`
	Topics   int `json:"topics"`
	Papers   int `json:"papers"`
}

// Stats counts the bank.
func (b *Bank) Stats() Stats {
	out := Stats{Total: len(b.Questions), Topics: len(b.Topics()), Papers: len(b.Papers)}
	for _, q := range b.Questions {
		switch {
		case q.Retired:
			out.Retired++
		case len(q.TagGaps()) > 0:
			out.Untagged++
		default:
			out.Usable++
		}
	}
	return out
}

// Recent reports how recently each question has been used, over the last n
// papers of this bank's history.
func (b *Bank) Recent(n int) map[string]RecentUse { return recentIn(b.Papers, n) }

// recentIn is Recent over a given stretch of history. Reproduce needs this:
// a stored paper has to be replayed against the history as it stood when it
// was generated, which does not include the paper itself. Counting a paper in
// its own no-repeat window excludes the very questions it chose, and it would
// then never reproduce.
func recentIn(papers []Paper, n int) map[string]RecentUse {
	out := map[string]RecentUse{}
	if n <= 0 {
		return out
	}
	from := len(papers) - n
	if from < 0 {
		from = 0
	}
	for i := len(papers) - 1; i >= from; i-- {
		paper := papers[i]
		for _, id := range paper.QuestionIDs() {
			use := out[id]
			use.Papers++
			if use.LastID == "" {
				use.LastID = paper.ID
				use.Code = paper.Code
				use.LastSat = paper.SatOn
				if use.LastSat == "" {
					use.LastSat = paper.CreatedAt
				}
			}
			out[id] = use
		}
	}
	return out
}

// LastUsed reports, for every question ever put on a paper, the most recent
// paper it appeared on. Shown in the bank listing so a tagger can see at a
// glance what has been in circulation.
func (b *Bank) LastUsed() map[string]RecentUse {
	return b.Recent(len(b.Papers))
}

// AddPaper appends a generated paper to the history. A paper that did not meet
// its blueprint is refused unless the caller has explicitly accepted the
// shortfall, which is the structural block that stops an unbalanced paper
// going out by accident.
func (b *Bank) AddPaper(p Paper) error {
	if _, _, exists := b.FindPaper(p.ID); exists {
		return fmt.Errorf("paper %s is already in the history; a paper is never overwritten", p.ID)
	}
	if !p.Complete() && !p.AcceptedShort {
		return fmt.Errorf("this paper is short of its blueprint on %d line(s) and has not been accepted as incomplete, so it has not been saved", len(p.Shortfalls))
	}
	b.Papers = append(b.Papers, p)
	return nil
}

// PutBlueprint saves a blueprint under its name.
func (b *Bank) PutBlueprint(bp Blueprint) error {
	bp.Normalise()
	if bp.Name == "" {
		return fmt.Errorf("a saved blueprint needs a name")
	}
	if err := bp.Validate(); err != nil {
		return err
	}
	for i, existing := range b.Blueprints {
		if strings.EqualFold(existing.Name, bp.Name) {
			b.Blueprints[i] = bp
			return nil
		}
	}
	b.Blueprints = append(b.Blueprints, bp)
	return nil
}

// RemoveBlueprint deletes a saved blueprint. A blueprint is a specification,
// not a record: deleting one destroys nothing, because every paper carries its
// own copy of the blueprint it was built to.
func (b *Bank) RemoveBlueprint(name string) bool {
	for i, existing := range b.Blueprints {
		if strings.EqualFold(existing.Name, name) {
			b.Blueprints = append(b.Blueprints[:i], b.Blueprints[i+1:]...)
			return true
		}
	}
	return false
}

// Reproduce regenerates a stored paper from its own seed and blueprint against
// the bank as it is now, and reports whether the result is the same paper.
//
// This is the audit answer. A paper that reproduces is a paper whose seed,
// blueprint and bank still agree. A paper that does not names what differs,
// and the stored snapshot — not the regeneration — remains what the candidates
// actually sat.
type Reproduction struct {
	PaperID         string   `json:"paperID"`
	Reproduces      bool     `json:"reproduces"`
	BankChanged     bool     `json:"bankChanged"`
	StoredFinger    string   `json:"storedBankFingerprint"`
	CurrentFinger   string   `json:"currentBankFingerprint"`
	Differences     []string `json:"differences"`
	StoredQuestions []string `json:"storedQuestions"`
	RebuiltQuestion []string `json:"rebuiltQuestions"`
}

// Reproduce replays a stored paper's generation.
func (b *Bank) Reproduce(id string) (Reproduction, error) {
	stored, at, ok := b.FindPaper(id)
	if !ok {
		return Reproduction{}, fmt.Errorf("there is no paper %s in this history", id)
	}
	// Replay against the history as it stood before this paper was generated.
	rebuilt, err := Generate(b.Questions, recentIn(b.Papers[:at], stored.ExcludeRecent), Request{
		Blueprint:        stored.Blueprint,
		Seed:             stored.Seed,
		ExcludeRecent:    stored.ExcludeRecent,
		ShuffleOptions:   stored.ShuffleOptions,
		ShuffleQuestions: stored.ShuffleQuestions,
		PaperID:          stored.ID,
		Code:             stored.Code,
		CreatedAt:        stored.CreatedAt,
	})
	if err != nil {
		return Reproduction{}, fmt.Errorf("paper %s cannot be regenerated: %w", id, err)
	}
	out := Reproduction{
		PaperID:         id,
		StoredFinger:    stored.BankFingerprint,
		CurrentFinger:   rebuilt.BankFingerprint,
		BankChanged:     stored.BankFingerprint != rebuilt.BankFingerprint,
		StoredQuestions: stored.QuestionIDs(),
		RebuiltQuestion: rebuilt.QuestionIDs(),
		Differences:     []string{},
	}
	out.Differences = append(out.Differences, comparePapers(stored, rebuilt)...)
	out.Reproduces = len(out.Differences) == 0
	return out, nil
}

// comparePapers lists, in words, every way two papers differ.
func comparePapers(stored, rebuilt Paper) []string {
	var diffs []string
	if len(stored.Items) != len(rebuilt.Items) {
		diffs = append(diffs, fmt.Sprintf("the stored paper has %d questions and the regenerated one has %d", len(stored.Items), len(rebuilt.Items)))
	}
	n := len(stored.Items)
	if len(rebuilt.Items) < n {
		n = len(rebuilt.Items)
	}
	for i := 0; i < n; i++ {
		a, c := stored.Items[i], rebuilt.Items[i]
		if a.QuestionID != c.QuestionID {
			diffs = append(diffs, fmt.Sprintf("question %d was %s and is now %s", i+1, a.QuestionID, c.QuestionID))
			continue
		}
		if a.Stem != c.Stem {
			diffs = append(diffs, fmt.Sprintf("question %d (%s) has been reworded since this paper was generated", i+1, a.QuestionID))
		}
		if len(a.Options) != len(c.Options) {
			diffs = append(diffs, fmt.Sprintf("question %d (%s) had %d options and now has %d", i+1, a.QuestionID, len(a.Options), len(c.Options)))
			continue
		}
		for j := range a.Options {
			if a.Options[j].OptionID != c.Options[j].OptionID {
				diffs = append(diffs, fmt.Sprintf("question %d (%s): option %s was %q and is now %q", i+1, a.QuestionID, a.Options[j].Letter, a.Options[j].Text, c.Options[j].Text))
				break
			}
		}
		storedKey, errA := a.Answer()
		rebuiltKey, errB := c.Answer()
		if errA != nil || errB != nil || storedKey != rebuiltKey {
			diffs = append(diffs, fmt.Sprintf("question %d (%s): the key has changed", i+1, a.QuestionID))
		}
	}
	return diffs
}
