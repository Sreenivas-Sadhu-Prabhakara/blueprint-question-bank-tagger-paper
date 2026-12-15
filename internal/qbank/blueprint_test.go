package qbank

import (
	"strings"
	"testing"
)

func TestCellMatches(t *testing.T) {
	q := mcq("Q-1", "Heat transfer", Medium, Apply, "s", "a", "b")
	cases := []struct {
		name  string
		cell  Cell
		match bool
	}{
		{"everything open", Cell{Count: 1}, true},
		{"the same topic", Cell{Topic: "Heat transfer", Count: 1}, true},
		{"the topic in another case", Cell{Topic: "heat TRANSFER", Count: 1}, true},
		{"another topic", Cell{Topic: "Optics", Count: 1}, false},
		{"the same difficulty", Cell{Difficulty: Medium, Count: 1}, true},
		{"another difficulty", Cell{Difficulty: Hard, Count: 1}, false},
		{"the same level", Cell{Bloom: Apply, Count: 1}, true},
		{"another level", Cell{Bloom: Create, Count: 1}, false},
		{"all three right", Cell{Topic: "Heat transfer", Difficulty: Medium, Bloom: Apply, Count: 1}, true},
		{"two right and one wrong", Cell{Topic: "Heat transfer", Difficulty: Medium, Bloom: Create, Count: 1}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cell.Matches(q); got != tc.match {
				t.Fatalf("Matches = %t, want %t", got, tc.match)
			}
		})
	}

	// An untagged or retired question matches nothing at all, including the
	// wide-open cell.
	untagged := mcq("Q-2", "", Medium, Apply, "s", "a", "b")
	retired := mcq("Q-3", "Heat transfer", Medium, Apply, "s", "a", "b")
	retired.Retired = true
	for _, q := range []Question{untagged, retired} {
		if (Cell{Count: 1}).Matches(q) {
			t.Errorf("%s matched an open cell", q.ID)
		}
	}
}

func TestBlueprintValidate(t *testing.T) {
	cases := []struct {
		name string
		bp   Blueprint
		want string
	}{
		{"no cells", Blueprint{Title: "Paper"}, "at least one line"},
		{"no title", Blueprint{Cells: []Cell{{Count: 1}}}, "paper title"},
		{"a bad difficulty", Blueprint{Title: "Paper", Cells: []Cell{{Difficulty: "fiendish", Count: 1}}}, "not a difficulty"},
		{"a bad level", Blueprint{Title: "Paper", Cells: []Cell{{Bloom: "ponder", Count: 1}}}, "not a Bloom's level"},
		{"a negative duration", Blueprint{Title: "Paper", DurationMinutes: -5, Cells: []Cell{{Count: 1}}}, "cannot run for"},
		{"two lines asking the same thing", Blueprint{Title: "Paper", Cells: []Cell{
			{Topic: "Optics", Difficulty: Easy, Count: 2}, {Topic: "optics", Difficulty: Easy, Count: 3},
		}}, "same thing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.bp.Validate()
			if err == nil {
				t.Fatalf("expected a refusal mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}

	good := Blueprint{Title: "Weekly test", Cells: []Cell{
		{Topic: "Optics", Difficulty: Easy, Count: 5},
		{Topic: "Optics", Difficulty: Hard, Count: 2},
		{Topic: "Acoustics", Count: 3},
	}}
	if err := good.Validate(); err != nil {
		t.Fatalf("a sound blueprint was refused: %v", err)
	}
	if good.Total() != 10 {
		t.Errorf("Total() = %d, want 10", good.Total())
	}
}

func TestBlueprintNormaliseDropsEmptyLines(t *testing.T) {
	bp := Blueprint{
		Name:  "  weekly  ",
		Title: " Weekly test ",
		Cells: []Cell{
			{Topic: "  Heat   transfer ", Count: 3},
			{Topic: "Optics", Count: 0},
			{Topic: "Acoustics", Count: -2},
		},
		Instructions: []string{" Answer all questions. ", "", "   "},
	}
	bp.Normalise()
	if len(bp.Cells) != 1 || bp.Cells[0].Topic != "Heat transfer" {
		t.Fatalf("cells after normalising: %+v", bp.Cells)
	}
	if bp.Name != "weekly" || bp.Title != "Weekly test" {
		t.Errorf("name %q title %q", bp.Name, bp.Title)
	}
	if len(bp.Instructions) != 1 || bp.Instructions[0] != "Answer all questions." {
		t.Errorf("instructions %+v", bp.Instructions)
	}
}

func TestCellDescribe(t *testing.T) {
	cases := map[string]Cell{
		"any topic":                   {Count: 1},
		"Optics":                      {Topic: "Optics", Count: 1},
		"Optics · hard":               {Topic: "Optics", Difficulty: Hard, Count: 1},
		"Optics · hard · analyse":     {Topic: "Optics", Difficulty: Hard, Bloom: Analyse, Count: 1},
		"any topic · easy · remember": {Difficulty: Easy, Bloom: Remember, Count: 1},
	}
	for want, cell := range cases {
		if got := cell.Describe(); got != want {
			t.Errorf("Describe() = %q, want %q", got, want)
		}
	}
}
