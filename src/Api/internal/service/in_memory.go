package service

import "aretheydeadornot-api/internal/models"

// GetMonthDayKeys computes the set of MMDD keys (e.g. 1113 for Nov 13) for
// [today - radiusDays, today + radiusDays], handling month and year boundaries.
func GetMonthDayKeys(today models.DateOnly, radiusDays int) []int16 {
	clamped := radiusDays
	if clamped < 0 {
		clamped = 0
	} else if clamped > 14 {
		clamped = 14
	}

	keys := make([]int16, 0, clamped*2+1)
	seen := make(map[int16]struct{}, clamped*2+1)

	for offset := -clamped; offset <= clamped; offset++ {
		d := today.AddDays(offset)
		key := int16(int(d.Month)*100 + d.Day)
		if _, exists := seen[key]; !exists {
			seen[key] = struct{}{}
			keys = append(keys, key)
		}
	}

	return keys
}
