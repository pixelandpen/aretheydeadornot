package models

import (
	"testing"
	"time"
)

func TestPersonRecord_IsDeadAndComputeAge(t *testing.T) {
	aliveBirth := NewDateOnly(1980, time.January, 1)
	alive := PersonRecord{Qid: "Q1", Name: "Alive Person", BirthDate: &aliveBirth}

	deadBirth := NewDateOnly(1958, time.August, 29)
	deadDeath := NewDateOnly(2009, time.June, 25)
	dead := PersonRecord{Qid: "Q2", Name: "Dead Person", BirthDate: &deadBirth, DeathDate: &deadDeath}

	if alive.IsDead() {
		t.Fatal("expected alive.IsDead() == false")
	}
	if !dead.IsDead() {
		t.Fatal("expected dead.IsDead() == true")
	}
	age := dead.ComputeAge(nil)
	if age == nil || *age != 50 {
		t.Fatalf("expected age 50, got %v", age)
	}
}

func TestPersonRecord_ComputeAgeBirthdayNotYetReached(t *testing.T) {
	birth := NewDateOnly(2000, time.December, 25)
	ref := NewDateOnly(2026, time.November, 13)
	person := PersonRecord{Qid: "Q1", Name: "Test", BirthDate: &birth}

	age := person.ComputeAge(&ref)
	if age == nil || *age != 25 {
		t.Fatalf("expected age 25, got %v", age)
	}
}
