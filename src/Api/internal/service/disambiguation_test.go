package service

import (
	"testing"
	"time"

	"aretheydeadornot-api/internal/models"
)

func TestSelectBestMatch_Empty(t *testing.T) {
	sut := NewDisambiguationService(nil)
	primary, didYouMean := sut.SelectBestMatch(nil)
	if primary != nil {
		t.Fatalf("expected nil primary, got %+v", primary)
	}
	if len(didYouMean) != 0 {
		t.Fatalf("expected empty didYouMean, got %+v", didYouMean)
	}
}

func TestSelectBestMatch_ExcludesDistantCandidates(t *testing.T) {
	sut := NewDisambiguationService(nil)
	death := models.NewDateOnly(2009, time.June, 25)
	candidates := []models.PersonRecord{
		{Qid: "Q2", Name: "Michael Jackson", Sitelinks: 25, Occupations: []string{"journalist"}},
		{Qid: "Q1", Name: "Michael Jackson", Sitelinks: 324, DeathDate: &death},
	}

	primary, didYouMean := sut.SelectBestMatch(candidates)
	if primary == nil || primary.Qid != "Q1" {
		t.Fatalf("expected Q1 primary, got %+v", primary)
	}
	if len(didYouMean) != 0 {
		t.Fatalf("expected empty didYouMean, got %+v", didYouMean)
	}
}

func TestSelectBestMatch_IncludesCloseSecondAndThird(t *testing.T) {
	sut := NewDisambiguationService(nil)
	candidates := []models.PersonRecord{
		{Qid: "Q1", Name: "John Williams", Sitelinks: 120},
		{Qid: "Q2", Name: "John Williams", Sitelinks: 60},
		{Qid: "Q3", Name: "John Williams", Sitelinks: 30},
		{Qid: "Q4", Name: "John Williams", Sitelinks: 25},
	}

	primary, didYouMean := sut.SelectBestMatch(candidates)
	if primary == nil || primary.Qid != "Q1" {
		t.Fatalf("expected Q1 primary, got %+v", primary)
	}
	if len(didYouMean) != 2 {
		t.Fatalf("expected 2 alternatives, got %d", len(didYouMean))
	}
	if didYouMean[0].Qid != "Q2" || didYouMean[1].Qid != "Q3" {
		t.Fatalf("expected [Q2, Q3], got [%s, %s]", didYouMean[0].Qid, didYouMean[1].Qid)
	}
}
