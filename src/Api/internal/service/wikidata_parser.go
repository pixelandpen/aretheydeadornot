package service

import (
	"encoding/json"
	"strings"

	"aretheydeadornot-api/internal/models"
)

type wikidataResponse struct {
	Entities map[string]struct {
		Claims map[string][]struct {
			Mainsnak struct {
				Datavalue struct {
					Value struct {
						Time      string `json:"time"`
						Precision *int   `json:"precision"`
					} `json:"value"`
				} `json:"datavalue"`
			} `json:"mainsnak"`
		} `json:"claims"`
	} `json:"entities"`
}

// ParseDeathDates extracts P570 (date of death) values from a Wikidata wbgetentities JSON response.
// Expects precision >= 11 (day precision) and ISO-like time strings such as "+2026-11-14T00:00:00Z".
func ParseDeathDates(rawJSON string) (map[string]models.DateOnly, error) {
	results := make(map[string]models.DateOnly)
	if strings.TrimSpace(rawJSON) == "" {
		return results, nil
	}

	var doc wikidataResponse
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		return nil, err
	}

	for qid, entity := range doc.Entities {
		p570, ok := entity.Claims["P570"]
		if !ok {
			continue
		}

		for _, claim := range p570 {
			val := claim.Mainsnak.Datavalue.Value
			if val.Precision != nil && *val.Precision < 11 {
				continue
			}

			raw := strings.TrimPrefix(val.Time, "+")
			if len(raw) < 10 {
				continue
			}

			parsed, err := models.ParseDateOnly(raw[:10])
			if err == nil {
				results[qid] = parsed
				break
			}
		}
	}

	return results, nil
}
