package qbank

import "testing"

func TestParseDifficulty(t *testing.T) {
	good := map[string]Difficulty{
		"": "", "easy": Easy, "EASY": Easy, " Easy ": Easy, "e": Easy, "basic": Easy,
		"medium": Medium, "Med": Medium, "moderate": Medium, "2": Medium,
		"hard": Hard, "Difficult": Hard, "HIGH": Hard, "3": Hard,
	}
	for raw, want := range good {
		got, err := ParseDifficulty(raw)
		if err != nil {
			t.Errorf("ParseDifficulty(%q): %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseDifficulty(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{"impossible", "7", "mid-hard", "very easy"} {
		if _, err := ParseDifficulty(raw); err == nil {
			t.Errorf("ParseDifficulty(%q) was accepted", raw)
		}
	}
}

func TestParseBloomTakesBothSpellings(t *testing.T) {
	good := map[string]Bloom{
		"": "", "remember": Remember, "Knowledge": Remember, "recall": Remember,
		"understand": Understand, "comprehension": Understand,
		"apply": Apply, "Application": Apply,
		"analyse": Analyse, "analyze": Analyse, "Analysis": Analyse, "analyzing": Analyse,
		"evaluate": Evaluate, "synthesis": Evaluate,
		"create": Create, "Creating": Create,
	}
	for raw, want := range good {
		got, err := ParseBloom(raw)
		if err != nil {
			t.Errorf("ParseBloom(%q): %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseBloom(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{"thinking", "level 9", "metacognition"} {
		if _, err := ParseBloom(raw); err == nil {
			t.Errorf("ParseBloom(%q) was accepted", raw)
		}
	}
}

func TestParseQTypeDefaultsToSingle(t *testing.T) {
	good := map[string]QType{
		"": Single, "single": Single, "MCQ": Single, "single-correct": Single,
		"multi": Multi, "MSQ": Multi, "multi_correct": Multi,
		"short": Short, "Short Answer": Short, "descriptive": Short,
	}
	for raw, want := range good {
		got, err := ParseQType(raw)
		if err != nil {
			t.Errorf("ParseQType(%q): %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseQType(%q) = %q, want %q", raw, got, want)
		}
	}
	if _, err := ParseQType("essay"); err == nil {
		t.Error("ParseQType(\"essay\") was accepted")
	}
}

func TestNormaliseTopicCollapsesWhitespaceAndNothingElse(t *testing.T) {
	cases := map[string]string{
		"  Heat   transfer ": "Heat transfer",
		"Optics":             "Optics",
		"optics":             "optics",
		"   ":                "",
		"GST & TDS":          "GST & TDS",
	}
	for raw, want := range cases {
		if got := NormaliseTopic(raw); got != want {
			t.Errorf("NormaliseTopic(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestLabelsCoverTheUntaggedState(t *testing.T) {
	if Difficulty("").Label() != "(not tagged)" || Bloom("").Label() != "(not tagged)" || QType("").Label() != "(not tagged)" {
		t.Error("an untagged value must label itself as untagged, not as an empty string")
	}
	for _, d := range Difficulties() {
		if d.Label() == "" {
			t.Errorf("difficulty %q has no label", d)
		}
	}
	for _, b := range Blooms() {
		if b.Label() == "" {
			t.Errorf("Bloom's level %q has no label", b)
		}
	}
	for _, q := range QTypes() {
		if q.Label() == "" {
			t.Errorf("type %q has no label", q)
		}
	}
}
