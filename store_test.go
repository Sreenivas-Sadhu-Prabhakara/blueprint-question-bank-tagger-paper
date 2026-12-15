package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/blueprint-question-bank-tagger-paper/internal/qbank"
)

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bank.json")

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	// Opening a bank that is not there must not create the file: running the
	// tool to look at it leaves nothing behind.
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening an absent bank created the file")
	}

	if err := store.Write(func(b *qbank.Bank) error {
		b.Centre = "Sunrise Coaching Centre"
		_, err := b.Put(qbank.Question{
			Topic: "Optics", Difficulty: qbank.Easy, Bloom: qbank.Remember, Marks: 1, Type: qbank.Single,
			Stem:    "What is refraction?",
			Options: []qbank.Option{{Text: "the bending of light", Correct: true}, {Text: "the reflection of light"}},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// The bank holds the centre's questions and their answers.
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the bank file is mode %o, expected 600", mode)
	}

	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(b *qbank.Bank) {
		if b.Centre != "Sunrise Coaching Centre" || len(b.Questions) != 1 {
			t.Fatalf("the bank did not come back: %+v", b)
		}
		if b.Questions[0].Options[0].ID == "" {
			t.Error("an option lost its identity across a save, which would break its paper's key")
		}
		if b.NextQuest != 2 {
			t.Errorf("the next question id is Q-%d, which would collide", b.NextQuest)
		}
	})
}

// TestStoreRefusesToStartOnAnUnreadableFile: starting fresh over somebody's
// question bank would destroy it on the next save.
func TestStoreRefusesToStartOnAnUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bank.json")
	if err := os.WriteFile(path, []byte("{ this is not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenStore(path)
	if err == nil {
		t.Fatal("a corrupt bank file was opened as if it were empty")
	}
	if !strings.Contains(err.Error(), "will not start rather than risk overwriting it") {
		t.Errorf("the refusal did not explain itself: %v", err)
	}
	raw, readErr := os.ReadFile(path)
	if readErr != nil || string(raw) != "{ this is not json" {
		t.Error("the unreadable file was changed")
	}
}

// TestAFailedWriteIsNotSaved: a multi-step change that fails part-way must not
// leave its half-applied state to be written by the next successful save.
func TestAFailedWriteIsNotSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bank.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(b *qbank.Bank) error {
		b.Centre = "first"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := store.Write(func(b *qbank.Bank) error {
		b.Centre = "half applied"
		b.Questions = append(b.Questions, qbank.Question{ID: "Q-1", Stem: "a question added before the failure"})
		return os.ErrInvalid
	}); err == nil {
		t.Fatal("a failing write reported success")
	}

	store.Read(func(b *qbank.Bank) {
		if b.Centre != "first" || len(b.Questions) != 0 {
			t.Fatalf("the failed write survived in memory: centre %q, %d question(s)", b.Centre, len(b.Questions))
		}
	})

	if err := store.Write(func(b *qbank.Bank) error { return nil }); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(b *qbank.Bank) {
		if b.Centre != "first" || len(b.Questions) != 0 {
			t.Fatalf("the failed write reached the file: centre %q, %d question(s)", b.Centre, len(b.Questions))
		}
	})
}

func TestStoreLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "bank.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := store.Write(func(b *qbank.Bank) error { b.Centre = "x"; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := []string{}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("the directory holds %v, expected only the bank file", names)
	}
}
