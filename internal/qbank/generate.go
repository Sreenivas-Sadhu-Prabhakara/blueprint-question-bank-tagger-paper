package qbank

import (
	"fmt"
	"sort"
	"strings"
)

// MaxPaperQuestions caps a blueprint. Nothing in the arithmetic needs a limit;
// the recursion in the assignment does, and a paper of more than five hundred
// questions is not a paper.
const MaxPaperQuestions = 500

// RecentUse records that a question has been on a recent paper, which is what
// the no-repeat window holds back.
type RecentUse struct {
	Papers  int    `json:"papers"`
	LastID  string `json:"lastID"`
	Code    string `json:"code,omitempty"`
	LastSat string `json:"lastSat,omitempty"`
}

// Request is everything a generation needs. The seed is explicit and required
// by design: a paper nobody can reproduce is a paper nobody can audit, so
// there is no "just pick one for me" path through this function. The caller —
// the interface, or a test — decides the seed and it is stored on the paper.
type Request struct {
	Blueprint        Blueprint
	Seed             int64
	ExcludeRecent    int
	ShuffleOptions   bool
	ShuffleQuestions bool

	PaperID   string
	Code      string
	CreatedAt string
	Batch     string
	SatOn     string
}

// Generate builds a paper from the bank to the blueprint.
//
// It returns a paper even when the blueprint cannot be met: an under-filled
// paper carries the exact shortfall on every line that is short, and the
// printed sheet stamps itself incomplete. What it never does is hand back a
// quietly unbalanced paper, or quietly reuse a question the no-repeat window
// excluded.
func Generate(questions []Question, recent map[string]RecentUse, req Request) (Paper, error) {
	req.Blueprint.Normalise()
	if err := req.Blueprint.Validate(); err != nil {
		return Paper{}, err
	}
	if total := req.Blueprint.Total(); total > MaxPaperQuestions {
		return Paper{}, fmt.Errorf("this blueprint asks for %d questions; this tool generates at most %d on one paper", total, MaxPaperQuestions)
	}
	if req.PaperID == "" {
		return Paper{}, fmt.Errorf("a paper needs an id")
	}

	// The candidate order is fixed by the seed and by nothing else: sorted by
	// id first so the order questions happen to sit in the data file cannot
	// change the paper, then shuffled by the seeded generator.
	pool := make([]Question, 0, len(questions))
	for _, q := range questions {
		if q.Usable() {
			pool = append(pool, q)
		}
	}
	sort.SliceStable(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
	shuffle(newRNG(seedFor(req.Seed, "selection")), pool)

	cells := req.Blueprint.Cells

	// For each cell, the candidates that fit it, in the shuffled order, split
	// into the ones the no-repeat window allows and the ones it holds back.
	allowed := make([][]int, len(cells))
	excluded := make([][]int, len(cells))
	for ci, cell := range cells {
		for qi, q := range pool {
			if !cell.Matches(q) {
				continue
			}
			if req.ExcludeRecent > 0 && recent[q.ID].Papers > 0 {
				excluded[ci] = append(excluded[ci], qi)
				continue
			}
			allowed[ci] = append(allowed[ci], qi)
		}
	}

	slotCell, slotCands := expandSlots(cells, allowed)
	slotQuestion := assign(slotCands, len(pool))

	paper := Paper{
		ID:               req.PaperID,
		Code:             strings.TrimSpace(req.Code),
		CreatedAt:        req.CreatedAt,
		SatOn:            strings.TrimSpace(req.SatOn),
		Batch:            strings.TrimSpace(req.Batch),
		Seed:             req.Seed,
		Blueprint:        req.Blueprint,
		BankFingerprint:  fingerprintQuestions(questions),
		ShuffleOptions:   req.ShuffleOptions,
		ShuffleQuestions: req.ShuffleQuestions,
		ExcludeRecent:    req.ExcludeRecent,
	}

	// Chosen questions, grouped by blueprint line and in slot order, which is
	// how a paper reads: the lines of the blueprint in the order they were
	// written.
	picked := make([]pick, 0, len(slotCands))
	filled := make([]int, len(cells))
	takenBy := make([]int, len(pool))
	for i := range takenBy {
		takenBy[i] = -1
	}
	for slot, qi := range slotQuestion {
		if qi < 0 {
			continue
		}
		picked = append(picked, pick{question: pool[qi], cellIndex: slotCell[slot]})
		filled[slotCell[slot]]++
		takenBy[qi] = slotCell[slot]
	}

	// Shortfalls, line by line, with the diagnosis the operator needs to act:
	// is the bank short of such questions, or did the no-repeat window take
	// them, or did another line of this same blueprint get there first?
	for ci, cell := range cells {
		if filled[ci] >= cell.Count {
			continue
		}
		short := Shortfall{
			CellIndex: ci,
			Cell:      cell,
			Required:  cell.Count,
			Filled:    filled[ci],
			Short:     cell.Count - filled[ci],
			Matching:  len(allowed[ci]) + len(excluded[ci]),
			Excluded:  len(excluded[ci]),
			Available: len(allowed[ci]),
		}
		for _, qi := range allowed[ci] {
			if takenBy[qi] >= 0 && takenBy[qi] != ci {
				short.TakenByOther++
			}
		}
		short.Reason = explainShortfall(short)
		paper.Shortfalls = append(paper.Shortfalls, short)
	}

	paper.Warnings = warnings(paper, cells, allowed, excluded, len(pool), req)
	paper.Items = buildItems(picked, req)
	return paper, nil
}

// pick is one question chosen for one line of the blueprint.
type pick struct {
	question  Question
	cellIndex int
}

// expandSlots turns the blueprint's counts into one slot per question wanted,
// each carrying the candidate list of its line.
func expandSlots(cells []Cell, allowed [][]int) (slotCell []int, slotCands [][]int) {
	for ci, cell := range cells {
		for n := 0; n < cell.Count; n++ {
			slotCell = append(slotCell, ci)
			slotCands = append(slotCands, allowed[ci])
		}
	}
	return slotCell, slotCands
}

// assign gives each slot a question, at most one slot per question, filling as
// many slots as can possibly be filled.
//
// This is a maximum bipartite matching by augmenting paths (Kuhn's algorithm),
// and it is here for one reason: so that a reported shortfall is a real one.
// A greedy fill can leave a line empty because an earlier line took the only
// question that fitted it, and then report a gap in the bank that does not
// exist. Augmenting paths take the question back and move the earlier line on
// to another candidate. What is left unfilled afterwards genuinely cannot be
// filled.
//
// Slots are processed in blueprint order and candidates in the seeded order,
// so the result is reproducible.
func assign(slotCands [][]int, questions int) []int {
	slotQuestion := make([]int, len(slotCands))
	for i := range slotQuestion {
		slotQuestion[i] = -1
	}
	questionSlot := make([]int, questions)
	for i := range questionSlot {
		questionSlot[i] = -1
	}
	seen := make([]bool, questions)
	for slot := range slotCands {
		for i := range seen {
			seen[i] = false
		}
		augment(slot, slotCands, slotQuestion, questionSlot, seen)
	}
	return slotQuestion
}

func augment(slot int, cands [][]int, slotQuestion, questionSlot []int, seen []bool) bool {
	for _, q := range cands[slot] {
		if seen[q] {
			continue
		}
		seen[q] = true
		holder := questionSlot[q]
		if holder < 0 || augment(holder, cands, slotQuestion, questionSlot, seen) {
			questionSlot[q] = slot
			slotQuestion[slot] = q
			return true
		}
	}
	return false
}

// explainShortfall says, in the words a head of department would use, why a
// line of the blueprint is short.
func explainShortfall(s Shortfall) string {
	switch {
	case s.Matching == 0:
		return fmt.Sprintf("the bank holds no question tagged %s", s.Cell.Describe())
	case s.Available == 0:
		return fmt.Sprintf("all %d question(s) tagged %s were used in the last %d paper(s) and are held back by the no-repeat window",
			s.Matching, s.Cell.Describe(), s.Excluded)
	case s.Available < s.Required && s.Excluded > 0:
		return fmt.Sprintf("the bank holds %d usable question(s) tagged %s, %d more being held back as recently used",
			s.Available, s.Cell.Describe(), s.Excluded)
	case s.Available < s.Required:
		return fmt.Sprintf("the bank holds only %d question(s) tagged %s", s.Available, s.Cell.Describe())
	default:
		return fmt.Sprintf("%d of the %d question(s) that fit %s were needed by other lines of this blueprint, which no reshuffle can resolve",
			s.TakenByOther, s.Available, s.Cell.Describe())
	}
}

// warnings states the whole-paper facts in words: the bank being too small for
// the blueprint at all, and the trade-off the no-repeat window is imposing.
func warnings(paper Paper, cells []Cell, allowed, excluded [][]int, poolSize int, req Request) []string {
	var out []string
	if paper.Complete() {
		return out
	}
	wanted := req.Blueprint.Total()
	if wanted > poolSize {
		out = append(out, fmt.Sprintf("The blueprint asks for %d questions and the bank holds %d fully tagged, unretired questions in total. No seed and no reshuffle can fill it; the bank needs %d more.",
			wanted, poolSize, wanted-poolSize))
	}

	// Would dropping the no-repeat window fix it, and by how much? Run the
	// same assignment over the candidates including the ones held back. This
	// names the trade-off rather than quietly taking it.
	if req.ExcludeRecent > 0 {
		withRepeats := make([][]int, len(cells))
		for ci := range cells {
			merged := append(append([]int{}, allowed[ci]...), excluded[ci]...)
			sort.Ints(merged)
			withRepeats[ci] = merged
		}
		_, cands := expandSlots(cells, withRepeats)
		gained := 0
		for _, qi := range assign(cands, poolSize) {
			if qi >= 0 {
				gained++
			}
		}
		have := 0
		for _, it := range paper.Shortfalls {
			have += it.Short
		}
		filled := req.Blueprint.Total() - have
		if gained > filled {
			out = append(out, fmt.Sprintf("The no-repeat window is what makes this blueprint unsatisfiable. Allowing questions used in the last %d paper(s) would fill %d of the %d missing question(s). The trade-off is yours: widen the bank for those lines, relax the blueprint, or accept that %d question(s) will be seen again by candidates who sat the recent papers.",
				req.ExcludeRecent, gained-filled, have, gained-filled))
		}
	}
	return out
}

// buildItems lays the chosen questions out as the paper prints them, shuffling
// the options and deriving nothing but the printed order. The correct answer
// travels as the identity of the options the author flagged, never as a letter.
func buildItems(picked []pick, req Request) []Item {
	order := make([]int, len(picked))
	for i := range order {
		order[i] = i
	}
	if req.ShuffleQuestions {
		shuffle(newRNG(seedFor(req.Seed, "question-order")), order)
	}

	items := make([]Item, 0, len(picked))
	for n, idx := range order {
		q := picked[idx].question
		item := Item{
			Number:     n + 1,
			QuestionID: q.ID,
			Stem:       q.Stem,
			Type:       q.Type,
			Marks:      q.Marks,
			Topic:      q.Topic,
			Difficulty: q.Difficulty,
			Bloom:      q.Bloom,
			CellIndex:  picked[idx].cellIndex,
		}
		if q.Type == Short {
			item.ModelAnswer = q.ModelAnswer
			items = append(items, item)
			continue
		}
		options := append([]Option{}, q.Options...)
		if req.ShuffleOptions && !q.NoShuffle {
			// Seeded per question rather than per position, so one question's
			// option order depends only on the seed and that question. Adding
			// a question to the paper does not reshuffle the others.
			shuffle(newRNG(seedFor(req.Seed, "options:"+q.ID)), options)
		}
		for position, o := range options {
			item.Options = append(item.Options, ItemOption{
				OptionID: o.ID,
				Letter:   Letter(position),
				Text:     o.Text,
			})
		}
		item.CorrectOptionIDs = q.CorrectIDs()
		items = append(items, item)
	}
	return items
}

// seedFor derives an independent stream from the paper's seed and a phase
// name, with FNV-1a. One seed on the paper, several uncorrelated streams
// under it, and no stream's output moves because another one drew more.
func seedFor(seed int64, phase string) int64 {
	const offset uint64 = 14695981039346656037
	const prime uint64 = 1099511628211
	h := offset
	for i := 0; i < len(phase); i++ {
		h ^= uint64(phase[i])
		h *= prime
	}
	return seed ^ int64(h)
}
