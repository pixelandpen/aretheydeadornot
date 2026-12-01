package models

import (
	"fmt"
	"time"
)

const DateLayout = "2006-01-02"

// DateOnly represents a calendar date without time-of-day or timezone.
type DateOnly struct {
	Year  int
	Month time.Month
	Day   int
}

func NewDateOnly(year int, month time.Month, day int) DateOnly {
	return DateOnly{Year: year, Month: month, Day: day}
}

func DateOnlyFromTime(t time.Time) DateOnly {
	return DateOnly{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

func TodayUTC() DateOnly {
	return DateOnlyFromTime(time.Now().UTC())
}

func ParseDateOnly(s string) (DateOnly, error) {
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		return DateOnly{}, err
	}
	return DateOnlyFromTime(t), nil
}

func (d DateOnly) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

func (d DateOnly) TimeUTC() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

func (d DateOnly) AddDays(days int) DateOnly {
	return DateOnlyFromTime(d.TimeUTC().AddDate(0, 0, days))
}

func (d DateOnly) AddYears(years int) DateOnly {
	// Match .NET DateOnly.AddYears behavior for Feb 29 -> Feb 28 in non-leap years.
	targetYear := d.Year + years
	day := d.Day
	if d.Month == time.February && day == 29 && !isLeapYear(targetYear) {
		day = 28
	}
	return DateOnly{Year: targetYear, Month: d.Month, Day: day}
}

func (d DateOnly) Before(other DateOnly) bool {
	if d.Year != other.Year {
		return d.Year < other.Year
	}
	if d.Month != other.Month {
		return d.Month < other.Month
	}
	return d.Day < other.Day
}

func isLeapYear(year int) bool {
	return (year%4 == 0 && year%100 != 0) || year%400 == 0
}

type PersonRecord struct {
	Qid         string
	Name        string
	BirthDate   *DateOnly
	DeathDate   *DateOnly
	Sitelinks   int
	Occupations []string
}

func (p PersonRecord) IsDead() bool {
	return p.DeathDate != nil
}

func (p PersonRecord) ComputeAge(referenceDate *DateOnly) *int {
	if p.BirthDate == nil {
		return nil
	}

	var end DateOnly
	switch {
	case p.DeathDate != nil:
		end = *p.DeathDate
	case referenceDate != nil:
		end = *referenceDate
	default:
		end = TodayUTC()
	}

	age := end.Year - p.BirthDate.Year
	if end.Before(p.BirthDate.AddYears(age)) {
		age--
	}

	if age < 0 {
		return nil
	}
	return &age
}

func (p PersonRecord) WikidataURL() string {
	return "https://www.wikidata.org/wiki/" + p.Qid
}

type PersonDto struct {
	Qid         string   `json:"qid"`
	Name        string   `json:"name"`
	IsDead      bool     `json:"isDead"`
	BirthDate   *string  `json:"birthDate"`
	DeathDate   *string  `json:"deathDate"`
	Age         *int     `json:"age"`
	Sitelinks   int      `json:"sitelinks"`
	Occupations []string `json:"occupations"`
	WikidataURL string   `json:"wikidataUrl"`
}

func PersonDtoFromRecord(record PersonRecord, referenceDate *DateOnly) PersonDto {
	var birthStr *string
	if record.BirthDate != nil {
		s := record.BirthDate.String()
		birthStr = &s
	}

	var deathStr *string
	if record.DeathDate != nil {
		s := record.DeathDate.String()
		deathStr = &s
	}

	occupations := record.Occupations
	if occupations == nil {
		occupations = []string{}
	}

	return PersonDto{
		Qid:         record.Qid,
		Name:        record.Name,
		IsDead:      record.IsDead(),
		BirthDate:   birthStr,
		DeathDate:   deathStr,
		Age:         record.ComputeAge(referenceDate),
		Sitelinks:   record.Sitelinks,
		Occupations: occupations,
		WikidataURL: record.WikidataURL(),
	}
}

type DidYouMeanCandidate struct {
	Qid         string   `json:"qid"`
	Name        string   `json:"name"`
	IsDead      bool     `json:"isDead"`
	BirthDate   *string  `json:"birthDate"`
	DeathDate   *string  `json:"deathDate"`
	Sitelinks   int      `json:"sitelinks"`
	Occupations []string `json:"occupations"`
}

type SearchResponse struct {
	Query       string                `json:"query"`
	Found       bool                  `json:"found"`
	Person      *PersonDto            `json:"person"`
	DidYouMean  []DidYouMeanCandidate `json:"didYouMean"`
	QueryTimeMs int64                 `json:"queryTimeMs"`
}

type RecentDeathsResponse struct {
	Count       int         `json:"count"`
	QueryTimeMs int64       `json:"queryTimeMs"`
	Items       []PersonDto `json:"items"`
}

type InMemoryResponse struct {
	Date        string      `json:"date"`
	RadiusDays  int         `json:"radiusDays"`
	Count       int         `json:"count"`
	QueryTimeMs int64       `json:"queryTimeMs"`
	Items       []PersonDto `json:"items"`
}

type AlivePersonCursorItem struct {
	Qid            string
	NormalizedName string
	Sitelinks      int
}
