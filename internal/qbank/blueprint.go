package qbank

import (
	"fmt"
	"strings"
)

// Cell is one line of a blueprint: how many questions the paper must carry at
// a given topic, difficulty and Bloom's level.
//
// An empty Topic, Difficulty or Bloom means "any", and is how a centre writes
// the blueprints it actually uses — "six questions on Kinematics, of which two
// hard" rather than a value in all thirty-six boxes of a grid. An empty field
// never means "untagged": a question missing a tag is not a candidate for any
// cell, because a blueprint is a claim about what the paper covers.
type Cell struct {
	Topic      string     `json:"topic"`
	Difficulty Difficulty `json:"difficulty"`
	Bloom      Bloom      `json:"bloom"`
	Count      int        `json:"count"`
}

// Blueprint is the specification of a paper: the cells that must be filled,
// and the furniture that goes at the top of the printed sheet.
type Blueprint struct {
	Name            string   `json:"name"`
	Cells           []Cell   `json:"cells"`
	Title           string   `json:"title"`
	Subtitle        string   `json:"subtitle,omitempty"`
	DurationMinutes int      `json:"durationMinutes,omitempty"`
	Instructions    []string `json:"instructions,omitempty"`
}

// Describe renders a cell the way it reads on a blueprint sheet.
func (c Cell) Describe() string {
	parts := []string{}
	if c.Topic != "" {
		parts = append(parts, c.Topic)
	} else {
		parts = append(parts, "any topic")
	}
	if c.Difficulty != "" {
		parts = append(parts, strings.ToLower(c.Difficulty.Label()))
	}
	if c.Bloom != "" {
		parts = append(parts, strings.ToLower(c.Bloom.Label()))
	}
	return strings.Join(parts, " · ")
}

// Matches reports whether a question may fill this cell. A question that is
// not usable — retired, or missing a tag — matches nothing.
func (c Cell) Matches(q Question) bool {
	if !q.Usable() {
		return false
	}
	if c.Topic != "" && !strings.EqualFold(c.Topic, q.Topic) {
		return false
	}
	if c.Difficulty != "" && c.Difficulty != q.Difficulty {
		return false
	}
	if c.Bloom != "" && c.Bloom != q.Bloom {
		return false
	}
	return true
}

// Normalise tidies a cell in place.
func (c *Cell) Normalise() {
	c.Topic = NormaliseTopic(c.Topic)
}

// Normalise tidies a blueprint in place and drops cells asking for nothing.
func (b *Blueprint) Normalise() {
	b.Name = strings.TrimSpace(b.Name)
	b.Title = strings.TrimSpace(b.Title)
	b.Subtitle = strings.TrimSpace(b.Subtitle)
	kept := b.Cells[:0]
	for i := range b.Cells {
		b.Cells[i].Normalise()
		if b.Cells[i].Count > 0 {
			kept = append(kept, b.Cells[i])
		}
	}
	b.Cells = kept
	instructions := make([]string, 0, len(b.Instructions))
	for _, line := range b.Instructions {
		if line = strings.TrimSpace(line); line != "" {
			instructions = append(instructions, line)
		}
	}
	b.Instructions = instructions
}

// Total is how many questions the blueprint asks for.
func (b Blueprint) Total() int {
	total := 0
	for _, c := range b.Cells {
		total += c.Count
	}
	return total
}

// Validate refuses a blueprint that cannot be read as a specification.
func (b Blueprint) Validate() error {
	if len(b.Cells) == 0 {
		return fmt.Errorf("a blueprint needs at least one line asking for at least one question")
	}
	if b.Title == "" {
		return fmt.Errorf("a blueprint needs a paper title to print at the top of the sheet")
	}
	for i, c := range b.Cells {
		if c.Count <= 0 {
			return fmt.Errorf("line %d of the blueprint asks for %d questions", i+1, c.Count)
		}
		if c.Difficulty != "" {
			if _, err := ParseDifficulty(string(c.Difficulty)); err != nil {
				return fmt.Errorf("line %d of the blueprint: %w", i+1, err)
			}
		}
		if c.Bloom != "" {
			if _, err := ParseBloom(string(c.Bloom)); err != nil {
				return fmt.Errorf("line %d of the blueprint: %w", i+1, err)
			}
		}
	}
	if b.DurationMinutes < 0 {
		return fmt.Errorf("a paper cannot run for %d minutes", b.DurationMinutes)
	}
	// Two identical lines are almost always a typo, and they are hard to spot
	// in the output: the paper simply carries twice as many of one kind.
	seen := map[Cell]int{}
	for i, c := range b.Cells {
		key := Cell{Topic: strings.ToLower(c.Topic), Difficulty: c.Difficulty, Bloom: c.Bloom}
		if first, ok := seen[key]; ok {
			return fmt.Errorf("lines %d and %d of the blueprint ask for the same thing (%s); combine them into one line with the total count",
				first+1, i+1, c.Describe())
		}
		seen[key] = i
	}
	return nil
}
