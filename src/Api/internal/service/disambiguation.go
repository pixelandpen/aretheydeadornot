package service

import (
	"sort"

	"aretheydeadornot-api/internal/models"
)

type DisambiguationOptions struct {
	RelativeSitelinkThreshold float64
	CloseSitelinkGap          int
	MaxAlternatives           int
}

func DefaultDisambiguationOptions() DisambiguationOptions {
	return DisambiguationOptions{
		RelativeSitelinkThreshold: 0.20,
		CloseSitelinkGap:          10,
		MaxAlternatives:           2,
	}
}

type DisambiguationService struct {
	options DisambiguationOptions
}

func NewDisambiguationService(options *DisambiguationOptions) *DisambiguationService {
	opts := DefaultDisambiguationOptions()
	if options != nil {
		opts = *options
	}
	return &DisambiguationService{options: opts}
}

func (s *DisambiguationService) SelectBestMatch(candidates []models.PersonRecord) (*models.PersonRecord, []models.DidYouMeanCandidate) {
	if len(candidates) == 0 {
		return nil, []models.DidYouMeanCandidate{}
	}

	ordered := make([]models.PersonRecord, len(candidates))
	copy(ordered, candidates)

	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Sitelinks != ordered[j].Sitelinks {
			return ordered[i].Sitelinks > ordered[j].Sitelinks
		}
		return ordered[i].Qid < ordered[j].Qid
	})

	primary := ordered[0]
	alternatives := make([]models.DidYouMeanCandidate, 0, s.options.MaxAlternatives)

	for i := 1; i < len(ordered) && len(alternatives) < s.options.MaxAlternatives; i++ {
		candidate := ordered[i]
		if s.isCloseCandidate(primary.Sitelinks, candidate.Sitelinks) {
			var birthStr *string
			if candidate.BirthDate != nil {
				str := candidate.BirthDate.String()
				birthStr = &str
			}
			var deathStr *string
			if candidate.DeathDate != nil {
				str := candidate.DeathDate.String()
				deathStr = &str
			}
			occs := candidate.Occupations
			if occs == nil {
				occs = []string{}
			}
			alternatives = append(alternatives, models.DidYouMeanCandidate{
				Qid:         candidate.Qid,
				Name:        candidate.Name,
				IsDead:      candidate.IsDead(),
				BirthDate:   birthStr,
				DeathDate:   deathStr,
				Sitelinks:   candidate.Sitelinks,
				Occupations: occs,
			})
		}
	}

	return &primary, alternatives
}

func (s *DisambiguationService) isCloseCandidate(topSitelinks, candidateSitelinks int) bool {
	if topSitelinks <= 0 {
		return true
	}
	if topSitelinks-candidateSitelinks <= s.options.CloseSitelinkGap {
		return true
	}
	ratio := float64(candidateSitelinks) / float64(topSitelinks)
	return ratio >= s.options.RelativeSitelinkThreshold
}
