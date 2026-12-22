package main

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // Named workspace time zones must also work in standalone Windows packages.

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func parseWorkDates(args contextcli.Args, changes *userauth.WorkFields) error {
	zoneName := "Local" // The web picker uses the device timezone unless the user selects another.
	if args.HasValue("--timezone") {
		if !args.HasValue("--start-date") && !args.HasValue("--end-date") {
			return errors.New("--timezone은 입력할 날짜와 함께 지정하세요")
		}
		zoneName = args.Value("--timezone")
	}
	location, err := time.LoadLocation(zoneName)
	if zoneName == "" || err != nil {
		return errors.New("--timezone에 Asia/Seoul 같은 시간대 이름을 지정하세요")
	}
	changes.ClearStartDate = args.Bool("--clear-start-date")
	changes.ClearEndDate = args.Bool("--clear-end-date")
	for _, field := range []struct {
		flag   string
		clear  bool
		target **string
	}{
		{"--start-date", changes.ClearStartDate, &changes.StartDate},
		{"--end-date", changes.ClearEndDate, &changes.EndDate},
	} {
		if !args.HasValue(field.flag) {
			continue
		}
		if field.clear {
			return fmt.Errorf("%s 지정과 해제를 함께 요청할 수 없습니다", field.flag)
		}
		midnight, err := workDateOrInstant(args.Value(field.flag), location)
		if err != nil {
			return fmt.Errorf("%s: %w", field.flag, err)
		}
		instant := midnight.UTC().Format("2006-01-02T15:04:05.000Z")
		*field.target = &instant
	}
	if changes.StartDate != nil && changes.EndDate != nil && *changes.StartDate > *changes.EndDate {
		return errors.New("마감일은 시작일과 같거나 뒤여야 합니다")
	}
	return nil
}

func workDayStart(value string, location *time.Location) (time.Time, error) {
	midnight, err := time.ParseInLocation(time.DateOnly, value, location)
	if err != nil || midnight.Year() < 1 {
		return time.Time{}, errors.New("YYYY-MM-DD 형식의 유효한 날짜를 입력하세요")
	}
	// At a midnight transition the web picker selects the first occurrence,
	// moving forward by the gap when local midnight does not exist.
	_, before := midnight.Add(-24 * time.Hour).Zone()
	_, after := midnight.Add(24 * time.Hour).Zone()
	shift := time.Duration(after-before) * time.Second
	if shift > 0 && midnight.Format(time.DateOnly) != value {
		midnight = midnight.Add(shift)
	} else if shift < 0 {
		earlier := midnight.Add(shift)
		if earlier.Format(time.DateTime) == midnight.Format(time.DateTime) {
			midnight = earlier
		}
	}
	if midnight.Format(time.DateOnly) != value || midnight.UTC().Year() < 1 || midnight.UTC().Year() > 9999 {
		return time.Time{}, errors.New("이 시간대에 존재하는 날짜를 입력하세요")
	}
	return midnight, nil
}

// Calendar dates retain web picker semantics. A zone-less ISO instant
// follows the MCP contract (UTC), independently of the device timezone.
func workDateOrInstant(value string, location *time.Location) (time.Time, error) {
	if len(value) <= len(time.DateOnly) {
		return workDayStart(value, location)
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04Z07:00", "2006-01-02T15:04"} {
		t, err := time.Parse(layout, value)
		if err == nil && t.UTC().Year() > 0 && t.UTC().Year() <= 9999 {
			return t, nil
		}
	}
	return time.Time{}, errors.New("YYYY-MM-DD 날짜 또는 ISO 날짜와 시각을 입력하세요")
}
