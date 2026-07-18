package logbook

import (
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	indonesianMonths = map[string]int{
		"januari": 1, "februari": 2, "maret": 3, "april": 4,
		"mei": 5, "juni": 6, "juli": 7, "agustus": 8,
		"september": 9, "oktober": 10, "november": 11, "desember": 12,
	}

	sameDayRe = regexp.MustCompile(`(\d{1,2})\s+(\p{L}+)\s+(\d{4})\s+(\d{2}):(\d{2})\s*(?:-|–|s\.d.*)\s*(\d{2}):(\d{2})`)

	crossDayRe = regexp.MustCompile(`(\d{1,2})\s+(\p{L}+)\s+(\d{4})\s+(\d{2}):(\d{2})\s*s\.d\s*(\d{1,2})\s+(\p{L}+)\s+(\d{4})\s+(\d{2}):(\d{2})`)
)

func ParseTimeWindow(s string) (start, end time.Time, err error) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.Local
	}

	if m := crossDayRe.FindStringSubmatch(s); len(m) == 11 {
		sDay, _ := strconv.Atoi(m[1])
		sMon := indonesianMonths[strings.ToLower(m[2])]
		sYear, _ := strconv.Atoi(m[3])
		sHour, _ := strconv.Atoi(m[4])
		sMin, _ := strconv.Atoi(m[5])
		eDay, _ := strconv.Atoi(m[6])
		eMon := indonesianMonths[strings.ToLower(m[7])]
		eYear, _ := strconv.Atoi(m[8])
		eHour, _ := strconv.Atoi(m[9])
		eMin, _ := strconv.Atoi(m[10])

		if sMon == 0 || eMon == 0 {
			return time.Time{}, time.Time{}, fmt.Errorf("unknown month in: %s", s)
		}
		start = time.Date(sYear, time.Month(sMon), sDay, sHour, sMin, 0, 0, loc)
		end = time.Date(eYear, time.Month(eMon), eDay, eHour, eMin, 0, 0, loc)
		return start, end, nil
	}

	if m := sameDayRe.FindStringSubmatch(s); len(m) == 8 {
		day, _ := strconv.Atoi(m[1])
		mon := indonesianMonths[strings.ToLower(m[2])]
		year, _ := strconv.Atoi(m[3])
		sHour, _ := strconv.Atoi(m[4])
		sMin, _ := strconv.Atoi(m[5])
		eHour, _ := strconv.Atoi(m[6])
		eMin, _ := strconv.Atoi(m[7])

		if mon == 0 {
			return time.Time{}, time.Time{}, fmt.Errorf("unknown month in: %s", s)
		}
		start = time.Date(year, time.Month(mon), day, sHour, sMin, 0, 0, loc)
		end = time.Date(year, time.Month(mon), day, eHour, eMin, 0, 0, loc)
		return start, end, nil
	}

	return time.Time{}, time.Time{}, fmt.Errorf("cannot parse time window: %s", s)
}

func RandomTimeInWindow(start, end time.Time, buffer time.Duration) time.Time {
	bufferedStart := start.Add(buffer)
	bufferedEnd := end.Add(-buffer)

	if !bufferedStart.Before(bufferedEnd) {
		bufferedStart = start
		bufferedEnd = end
	}

	now := time.Now()

	if !now.Before(bufferedEnd) {
		return now
	}

	if now.After(bufferedStart) {
		bufferedStart = now
	}

	window := bufferedEnd.Sub(bufferedStart)
	if window <= 0 {
		return bufferedStart
	}
	return bufferedStart.Add(time.Duration(rand.Int63n(int64(window))))
}
