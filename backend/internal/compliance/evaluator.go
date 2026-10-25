// Package compliance implements the pure domain rules for participant smartwatch
// wear and sync compliance evaluation and Sunday-to-Saturday calendar grid alignment.
package compliance

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

const (
	// WearHoursThreshold is the minimum daily watch wear hours required to meet compliance.
	WearHoursThreshold = 16.0
	// SyncCountThreshold is the minimum daily cloud sync count required to meet compliance.
	SyncCountThreshold = 1

	dateLayout  = "2006-01-02"
	monthLayout = "2006-01"

	// minYear and maxYear bound dates to those representable as four-digit YYYY.
	minYear = 1
	maxYear = 9999
)

// State represents the evaluated daily compliance state.
type State string

const (
	StateMet           State = "MET"
	StateUnmet         State = "UNMET"
	StateNoActivity    State = "NO_ACTIVITY"
	StateWaitingToSync State = "WAITING_TO_SYNC"
	StateFuture        State = "FUTURE"
)

var (
	// ErrInvalidMonth indicates that the requested month string does not match YYYY-MM (01..12).
	ErrInvalidMonth = errors.New("month must be in YYYY-MM format with month 01-12")
	// ErrInvalidDate indicates that a date string does not match YYYY-MM-DD.
	ErrInvalidDate = errors.New("date must be in YYYY-MM-DD format")

	monthRegex = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	dateRegex  = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)
)

// DailyRecord holds raw daily wear and sync measurements for a single date.
type DailyRecord struct {
	Date      string
	WearHours float64
	SyncCount int
}

// WearEvaluation holds the evaluated wear metric for a single day.
type WearEvaluation struct {
	Hours float64
	Met   bool
}

// SyncEvaluation holds the evaluated sync metric for a single day.
type SyncEvaluation struct {
	Count int
	Met   bool
}

// DayEvaluation holds the complete evaluated state and indicators for a calendar day.
type DayEvaluation struct {
	Date  string
	State State
	Wear  WearEvaluation
	Sync  SyncEvaluation
}

// ValidateDate verifies that a string is a valid calendar date in strict YYYY-MM-DD format.
func ValidateDate(dateStr string) error {
	if !dateRegex.MatchString(dateStr) {
		return fmt.Errorf("%w: %q", ErrInvalidDate, dateStr)
	}
	t, err := time.Parse(dateLayout, dateStr)
	if err != nil || t.Format(dateLayout) != dateStr || t.Year() < minYear {
		return fmt.Errorf("%w: %q", ErrInvalidDate, dateStr)
	}
	return nil
}

// ParseMonth validates a YYYY-MM string and returns its year and time.Month.
func ParseMonth(monthStr string) (int, time.Month, error) {
	if !monthRegex.MatchString(monthStr) {
		return 0, 0, fmt.Errorf("%w: %q", ErrInvalidMonth, monthStr)
	}
	t, err := time.Parse(monthLayout, monthStr)
	if err != nil || t.Format(monthLayout) != monthStr || t.Year() < minYear {
		return 0, 0, fmt.Errorf("%w: %q", ErrInvalidMonth, monthStr)
	}
	// The grid must stay within years representable as YYYY: 0001-01 would start in
	// year 0000 and 9999-12 would end in year 10000.
	if start, end := gridBounds(t.Year(), t.Month()); start.Year() < minYear || end.Year() > maxYear {
		return 0, 0, fmt.Errorf("%w: %q", ErrInvalidMonth, monthStr)
	}
	return t.Year(), t.Month(), nil
}

// EvaluateDay computes a single day's compliance state and individual wear/sync indicators
// following the strict priority order specified in README.md:
//
//  1. date > asOf                                  -> FUTURE
//  2. wearHours == 0 && syncCount == 0             -> NO_ACTIVITY
//  3. date == asOf && wearHours > 0 && syncCount==0 -> WAITING_TO_SYNC
//  4. wearHours >= 16 && syncCount >= 1            -> MET
//  5. otherwise                                    -> UNMET
func EvaluateDay(date, asOf string, wearHours float64, syncCount int) DayEvaluation {
	// Priority 1: Date is after asOf (today) -> FUTURE
	if date > asOf {
		return DayEvaluation{
			Date:  date,
			State: StateFuture,
			Wear:  WearEvaluation{Hours: 0, Met: false},
			Sync:  SyncEvaluation{Count: 0, Met: false},
		}
	}

	wearMet := wearHours >= WearHoursThreshold
	syncMet := syncCount >= SyncCountThreshold

	wearEval := WearEvaluation{
		Hours: wearHours,
		Met:   wearMet,
	}
	syncEval := SyncEvaluation{
		Count: syncCount,
		Met:   syncMet,
	}

	// Priority 2: wearHours == 0 and syncCount == 0 -> NO_ACTIVITY
	if wearHours == 0 && syncCount == 0 {
		return DayEvaluation{
			Date:  date,
			State: StateNoActivity,
			Wear:  wearEval,
			Sync:  syncEval,
		}
	}

	// Priority 3: Date is asOf, wearHours > 0, syncCount == 0 -> WAITING_TO_SYNC
	if date == asOf && wearHours > 0 && syncCount == 0 {
		return DayEvaluation{
			Date:  date,
			State: StateWaitingToSync,
			Wear:  wearEval,
			Sync:  syncEval,
		}
	}

	// Priority 4: wearHours >= 16 and syncCount >= 1 -> MET
	if wearMet && syncMet {
		return DayEvaluation{
			Date:  date,
			State: StateMet,
			Wear:  wearEval,
			Sync:  syncEval,
		}
	}

	// Priority 5: Otherwise -> UNMET
	return DayEvaluation{
		Date:  date,
		State: StateUnmet,
		Wear:  wearEval,
		Sync:  syncEval,
	}
}
