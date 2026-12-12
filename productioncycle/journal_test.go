package productioncycle

import "testing"

func TestJournalRecoversCommittedPhaseAndFencesAmbiguousEffect(t *testing.T) {
	dir := t.TempDir()
	identity := "run-1"
	j, err := OpenJournal(dir, identity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(dir, identity); err == nil {
		t.Fatal("concurrent writer admitted")
	}
	in := Report{Status: "awaiting_development"}
	out := Report{Status: "repair_required"}
	if cached, err := j.begin(0, in); err != nil || cached != nil {
		t.Fatal("initial phase did not start", err)
	}
	if err := j.complete(0, in, out); err != nil {
		t.Fatal(err)
	}
	if _, err := j.begin(1, out); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(dir, "another-run"); err == nil {
		t.Fatal("different run reused journal")
	}
	j, err = OpenJournal(dir, identity)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if cached, err := j.begin(0, in); err != nil || cached == nil || cached.Status != out.Status {
		t.Fatal("committed phase not recovered", err)
	}
	if _, err := j.begin(1, out); err == nil {
		t.Fatal("ambiguous external effect replayed")
	}
}
