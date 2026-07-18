package logbook

import (
	"fmt"
	"testing"
	"time"
)

func TestParseTimeWindowSameDay(t *testing.T) {
	start, end, err := ParseTimeWindow("18 Juli 2026 08:00 - 12:00 WIB")
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	expectedStart := time.Date(2026, 7, 18, 8, 0, 0, 0, loc)
	expectedEnd := time.Date(2026, 7, 18, 12, 0, 0, 0, loc)

	if !start.Equal(expectedStart) {
		t.Fatalf("start mismatch: got %v, want %v", start, expectedStart)
	}
	if !end.Equal(expectedEnd) {
		t.Fatalf("end mismatch: got %v, want %v", end, expectedEnd)
	}
}

func TestParseTimeWindowCrossDay(t *testing.T) {
	start, end, err := ParseTimeWindow("26 Juni 2026 19:00 s.d 27 Juni 2026 00:00 WIB")
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	expectedStart := time.Date(2026, 6, 26, 19, 0, 0, 0, loc)
	expectedEnd := time.Date(2026, 6, 27, 0, 0, 0, 0, loc)

	if !start.Equal(expectedStart) {
		t.Fatalf("start mismatch: got %v, want %v", start, expectedStart)
	}
	if !end.Equal(expectedEnd) {
		t.Fatalf("end mismatch: got %v, want %v", end, expectedEnd)
	}
}

func TestParseTimeWindowAllMonths(t *testing.T) {
	months := []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	for i, m := range months {
		s := fmt.Sprintf("1 %s 2026 08:00 - 10:00 WIB", m)
		_, _, err := ParseTimeWindow(s)
		if err != nil {
			t.Fatalf("month %d (%s): %v", i+1, m, err)
		}
	}
}

func TestRandomTimeInWindowWithBuffer(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	start := time.Date(2026, 7, 18, 8, 0, 0, 0, loc)
	end := time.Date(2026, 12, 31, 12, 0, 0, 0, loc)
	buffer := 15 * time.Minute

	for i := 0; i < 100; i++ {
		result := RandomTimeInWindow(start, end, buffer)
		bufferedEnd := end.Add(-buffer)
		if result.Before(start) || result.After(bufferedEnd) {
			t.Fatalf("random time %v outside window [%v, %v]", result, start, bufferedEnd)
		}
	}
}

func TestRandomTimeInWindowSmallWindowFallsBack(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	start := time.Date(2026, 7, 18, 8, 0, 0, 0, loc)
	end := time.Date(2026, 12, 31, 8, 5, 0, 0, loc)
	buffer := 15 * time.Minute

	result := RandomTimeInWindow(start, end, buffer)
	bufferedEnd := end.Add(-buffer)
	if result.After(bufferedEnd) {
		t.Fatalf("result %v after buffered end %v", result, bufferedEnd)
	}
}

func TestRandomTimeInWindowPastWindowReturnsNow(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	start := time.Date(2020, 1, 1, 8, 0, 0, 0, loc)
	end := time.Date(2020, 1, 1, 10, 0, 0, 0, loc)

	result := RandomTimeInWindow(start, end, 0)
	now := time.Now()
	diff := result.Sub(now)
	if diff > time.Second || diff < -time.Second {
		t.Fatalf("expected result close to now, got %v (now=%v)", result, now)
	}
}
