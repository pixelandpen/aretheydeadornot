package service

import (
	"reflect"
	"testing"
	"time"

	"aretheydeadornot-api/internal/models"
)

func TestGetMonthDayKeys_MidMonth(t *testing.T) {
	today := models.NewDateOnly(2026, time.November, 13)
	keys := GetMonthDayKeys(today, 3)
	want := []int16{1110, 1111, 1112, 1113, 1114, 1115, 1116}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("got %v, want %v", keys, want)
	}
}

func TestGetMonthDayKeys_YearBoundary(t *testing.T) {
	today := models.NewDateOnly(2026, time.December, 31)
	keys := GetMonthDayKeys(today, 2)
	want := []int16{1229, 1230, 1231, 101, 102}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("got %v, want %v", keys, want)
	}
}

func TestGetMonthDayKeys_LeapYearFebruary(t *testing.T) {
	today := models.NewDateOnly(2024, time.February, 28)
	keys := GetMonthDayKeys(today, 1)
	want := []int16{227, 228, 229}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("got %v, want %v", keys, want)
	}
}
