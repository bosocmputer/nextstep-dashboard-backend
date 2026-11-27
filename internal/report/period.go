package report

import (
	"errors"
	"time"
)

type Preset string

const (
	Yesterday   Preset = "YESTERDAY"
	TodayToNow  Preset = "TODAY_TO_NOW"
	MonthToDate Preset = "MONTH_TO_DATE"
	AsOfRun     Preset = "AS_OF_RUN"
	Custom      Preset = "CUSTOM"
	BusinessDay Preset = "BUSINESS_DAY"
)

type Period struct {
	Preset      Preset `json:"preset"`
	DateFrom    string `json:"dateFrom"`
	DateTo      string `json:"dateTo"`
	WindowStart string `json:"windowStart,omitempty"`
	WindowEnd   string `json:"windowEnd,omitempty"`
}

func ResolvePeriod(preset Preset, location *time.Location, runAt time.Time, customFrom, customTo *string) (Period, error) {
	if location == nil {
		return Period{}, errors.New("report timezone is required")
	}
	localRun := runAt.In(location)
	localDay := time.Date(localRun.Year(), localRun.Month(), localRun.Day(), 0, 0, 0, 0, location)
	var from, to time.Time
	switch preset {
	case Yesterday:
		from = localDay.AddDate(0, 0, -1)
		to = from
	case TodayToNow, AsOfRun:
		from, to = localDay, localDay
	case MonthToDate:
		from = time.Date(localRun.Year(), localRun.Month(), 1, 0, 0, 0, 0, location)
		to = localDay
	case Custom:
		if customFrom == nil || customTo == nil {
			return Period{}, errors.New("custom report period requires dateFrom and dateTo")
		}
		var err error
		from, err = time.ParseInLocation(time.DateOnly, *customFrom, location)
		if err != nil {
			return Period{}, errors.New("custom report dateFrom is invalid")
		}
		to, err = time.ParseInLocation(time.DateOnly, *customTo, location)
		if err != nil {
			return Period{}, errors.New("custom report dateTo is invalid")
		}
		if to.Before(from) {
			return Period{}, errors.New("custom report dateTo must not precede dateFrom")
		}
		if int(to.Sub(from).Hours()/24)+1 > 366 {
			return Period{}, errors.New("custom report range exceeds 366 days")
		}
	default:
		return Period{}, errors.New("report period preset is invalid")
	}
	return Period{Preset: preset, DateFrom: from.Format(time.DateOnly), DateTo: to.Format(time.DateOnly)}, nil
}

// ResolveBusinessDay selects the 24-hour business window most recently closed
// at the configured local cutoff. The end instant belongs to the next window.
func ResolveBusinessDay(cutoff string, location *time.Location, sendAt time.Time) (Period, error) {
	clock, err := time.Parse("15:04", cutoff)
	if err != nil || len(cutoff) != 5 || location == nil {
		return Period{}, errors.New("invalid business day cutoff or timezone")
	}
	local := sendAt.In(location)
	end := time.Date(local.Year(), local.Month(), local.Day(), clock.Hour(), clock.Minute(), 0, 0, location)
	if end.After(local) {
		end = end.AddDate(0, 0, -1)
	}
	return businessDayWindow(end.AddDate(0, 0, -1), end), nil
}

func businessDayWindow(start, end time.Time) Period {
	return Period{Preset: BusinessDay, DateFrom: start.Format(time.DateOnly), DateTo: end.Format(time.DateOnly),
		WindowStart: start.Format(time.RFC3339), WindowEnd: end.Format(time.RFC3339)}
}

func businessDayBounds(period Period) (time.Time, time.Time, error) {
	from, fromErr := time.Parse(time.RFC3339, period.WindowStart)
	to, toErr := time.Parse(time.RFC3339, period.WindowEnd)
	if fromErr != nil || toErr != nil || !from.AddDate(0, 0, 1).Equal(to) ||
		from.Format(time.DateOnly) != period.DateFrom || to.Format(time.DateOnly) != period.DateTo {
		return time.Time{}, time.Time{}, errors.New("invalid business day window")
	}
	return from, to, nil
}
