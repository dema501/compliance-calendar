package compliance

import "time"

// MonthGridDates returns the full Sunday-to-Saturday calendar grid of YYYY-MM-DD
// date strings for the given year and month (including trailing days of the previous
// month and leading days of the next month). The returned slice always has length
// 28, 35, or 42.
func MonthGridDates(year int, month time.Month) []string {
	gridStart, gridEnd := gridBounds(year, month)

	totalDays := int(gridEnd.Sub(gridStart)/(24*time.Hour)) + 1
	dates := make([]string, 0, totalDays)

	for d := gridStart; !d.After(gridEnd); d = d.AddDate(0, 0, 1) {
		dates = append(dates, d.Format(dateLayout))
	}

	return dates
}

// gridBounds returns the Sunday on or before the first of the month and the
// Saturday on or after the last of the month.
func gridBounds(year int, month time.Month) (start, end time.Time) {
	firstOfMonth := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)

	// Back up to Sunday (time.Sunday == 0)
	start = firstOfMonth.AddDate(0, 0, -int(firstOfMonth.Weekday()))
	// Advance to Saturday (time.Saturday == 6)
	end = lastOfMonth.AddDate(0, 0, int(time.Saturday-lastOfMonth.Weekday()))
	return start, end
}

// BuildMonthCalendar validates yearMonth and asOf, constructs the Sunday-to-Saturday
// date grid for yearMonth, and evaluates each day's compliance state using recordsByDate.
// Days absent from recordsByDate default to wearHours = 0 and syncCount = 0.
func BuildMonthCalendar(yearMonth, asOf string, recordsByDate map[string]DailyRecord) ([]DayEvaluation, error) {
	year, month, err := ParseMonth(yearMonth)
	if err != nil {
		return nil, err
	}
	if err := ValidateDate(asOf); err != nil {
		return nil, err
	}

	gridDates := MonthGridDates(year, month)
	days := make([]DayEvaluation, 0, len(gridDates))

	for _, dateStr := range gridDates {
		rec := recordsByDate[dateStr] // Zero value has WearHours: 0, SyncCount: 0
		days = append(days, EvaluateDay(dateStr, asOf, rec.WearHours, rec.SyncCount))
	}

	return days, nil
}
