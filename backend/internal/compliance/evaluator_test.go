package compliance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvaluateDay(t *testing.T) {
	t.Parallel()

	const asOf = "2026-10-21"

	tests := []struct {
		name      string
		date      string
		asOf      string
		wearHours float64
		syncCount int
		want      DayEvaluation
	}{
		{
			name:      "future day with zero data is FUTURE",
			date:      "2026-10-22",
			asOf:      asOf,
			wearHours: 0,
			syncCount: 0,
			want: DayEvaluation{
				Date:  "2026-10-22",
				State: StateFuture,
				Wear:  WearEvaluation{Hours: 0, Met: false},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "priority 1 beats all: future day even with high wear and sync is still FUTURE",
			date:      "2026-10-25",
			asOf:      asOf,
			wearHours: 20.0,
			syncCount: 3,
			want: DayEvaluation{
				Date:  "2026-10-25",
				State: StateFuture,
				Wear:  WearEvaluation{Hours: 0, Met: false},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "past day with zero wear and zero sync is NO_ACTIVITY",
			date:      "2026-09-27",
			asOf:      asOf,
			wearHours: 0,
			syncCount: 0,
			want: DayEvaluation{
				Date:  "2026-09-27",
				State: StateNoActivity,
				Wear:  WearEvaluation{Hours: 0, Met: false},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "priority 2 beats priority 3 on asOf when both wear and sync are zero",
			date:      asOf,
			asOf:      asOf,
			wearHours: 0,
			syncCount: 0,
			want: DayEvaluation{
				Date:  asOf,
				State: StateNoActivity,
				Wear:  WearEvaluation{Hours: 0, Met: false},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "asOf with positive wear (6.5h < 16h) and zero sync is WAITING_TO_SYNC (A1001 on 2026-10-21)",
			date:      asOf,
			asOf:      asOf,
			wearHours: 6.5,
			syncCount: 0,
			want: DayEvaluation{
				Date:  asOf,
				State: StateWaitingToSync,
				Wear:  WearEvaluation{Hours: 6.5, Met: false},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "asOf with wear >= 16h and zero sync is still WAITING_TO_SYNC (priority 3 before 4/5)",
			date:      asOf,
			asOf:      asOf,
			wearHours: 18.0,
			syncCount: 0,
			want: DayEvaluation{
				Date:  asOf,
				State: StateWaitingToSync,
				Wear:  WearEvaluation{Hours: 18.0, Met: true},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "past day with positive wear and zero sync is UNMET, not WAITING_TO_SYNC",
			date:      "2026-10-20",
			asOf:      asOf,
			wearHours: 18.0,
			syncCount: 0,
			want: DayEvaluation{
				Date:  "2026-10-20",
				State: StateUnmet,
				Wear:  WearEvaluation{Hours: 18.0, Met: true},
				Sync:  SyncEvaluation{Count: 0, Met: false},
			},
		},
		{
			name:      "exact boundary: wearHours == 16.0 and syncCount == 1 is MET (A1010 on 2026-10-16)",
			date:      "2026-10-16",
			asOf:      asOf,
			wearHours: 16.0,
			syncCount: 1,
			want: DayEvaluation{
				Date:  "2026-10-16",
				State: StateMet,
				Wear:  WearEvaluation{Hours: 16.0, Met: true},
				Sync:  SyncEvaluation{Count: 1, Met: true},
			},
		},
		{
			name:      "just below wear boundary: wearHours == 15.9 and syncCount == 1 is UNMET (A1010 on 2026-10-17)",
			date:      "2026-10-17",
			asOf:      asOf,
			wearHours: 15.9,
			syncCount: 1,
			want: DayEvaluation{
				Date:  "2026-10-17",
				State: StateUnmet,
				Wear:  WearEvaluation{Hours: 15.9, Met: false},
				Sync:  SyncEvaluation{Count: 1, Met: true},
			},
		},
		{
			name:      "zero wear with positive sync is UNMET, not NO_ACTIVITY (A1009 edge case)",
			date:      "2026-10-12",
			asOf:      asOf,
			wearHours: 0.0,
			syncCount: 1,
			want: DayEvaluation{
				Date:  "2026-10-12",
				State: StateUnmet,
				Wear:  WearEvaluation{Hours: 0.0, Met: false},
				Sync:  SyncEvaluation{Count: 1, Met: true},
			},
		},
		{
			name:      "zero wear with positive sync on asOf is UNMET, not WAITING_TO_SYNC (A1009 on 2026-10-21)",
			date:      asOf,
			asOf:      asOf,
			wearHours: 0.0,
			syncCount: 1,
			want: DayEvaluation{
				Date:  asOf,
				State: StateUnmet,
				Wear:  WearEvaluation{Hours: 0.0, Met: false},
				Sync:  SyncEvaluation{Count: 1, Met: true},
			},
		},
		{
			name:      "max wear 24.0h and multiple syncs is MET (A1011)",
			date:      "2026-10-15",
			asOf:      asOf,
			wearHours: 24.0,
			syncCount: 5,
			want: DayEvaluation{
				Date:  "2026-10-15",
				State: StateMet,
				Wear:  WearEvaluation{Hours: 24.0, Met: true},
				Sync:  SyncEvaluation{Count: 5, Met: true},
			},
		},
		{
			name:      "asOf day that already met both thresholds is MET",
			date:      asOf,
			asOf:      asOf,
			wearHours: 16.5,
			syncCount: 2,
			want: DayEvaluation{
				Date:  asOf,
				State: StateMet,
				Wear:  WearEvaluation{Hours: 16.5, Met: true},
				Sync:  SyncEvaluation{Count: 2, Met: true},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := EvaluateDay(tc.date, tc.asOf, tc.wearHours, tc.syncCount)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseMonth(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		input     string
		wantYear  int
		wantMonth int
	}{
		{input: "2026-01", wantYear: 2026, wantMonth: 1},
		{input: "2026-10", wantYear: 2026, wantMonth: 10},
		{input: "2026-12", wantYear: 2026, wantMonth: 12},
		{input: "0001-02", wantYear: 1, wantMonth: 2},
		{input: "9999-11", wantYear: 9999, wantMonth: 11},
	}

	for _, tc := range validCases {
		t.Run("valid_"+tc.input, func(t *testing.T) {
			t.Parallel()
			y, m, err := ParseMonth(tc.input)
			require.NoError(t, err)
			assert.Equal(t, tc.wantYear, y)
			assert.Equal(t, tc.wantMonth, int(m))
		})
	}

	invalidCases := []string{
		"",
		"2026",
		"2026-00",
		"2026-13",
		"2026-1",
		"26-10",
		"2026-10-01",
		"october-2026",
		"2026/10",
		" 2026-10",
		"2026-10 ",
		"0000-01", // year 0 is not a valid YYYY
		"0001-01", // grid would start in year 0000
		"9999-12", // grid would end in year 10000
	}

	for _, input := range invalidCases {
		t.Run("invalid_"+input, func(t *testing.T) {
			t.Parallel()
			_, _, err := ParseMonth(input)
			assert.ErrorIs(t, err, ErrInvalidMonth)
		})
	}
}

func TestValidateDate(t *testing.T) {
	t.Parallel()

	require.NoError(t, ValidateDate("2026-10-21"))

	for _, bad := range []string{"", "2026-10", "2026-02-30", "2026-13-01", "2026-10-1", "0000-01-01", " 2026-10-21"} {
		assert.ErrorIs(t, ValidateDate(bad), ErrInvalidDate, "input=%q", bad)
	}
}
