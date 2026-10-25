package compliance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMonthGridDates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		year      int
		month     time.Month
		wantCount int
		wantFirst string
		wantLast  string
	}{
		{
			// Feb 2026: Feb 1 is Sunday, Feb 28 is Saturday -> exact 4 weeks (28 days)
			name:      "28-day grid when 28-day February starts on Sunday (2026-02)",
			year:      2026,
			month:     time.February,
			wantCount: 28,
			wantFirst: "2026-02-01",
			wantLast:  "2026-02-28",
		},
		{
			// Oct 2026: Oct 1 is Thursday (starts Sep 27 Sunday), Oct 31 is Saturday -> 5 weeks (35 days)
			name:      "35-day grid for October 2026 matching wireframe (2026-09-27 to 2026-10-31)",
			year:      2026,
			month:     time.October,
			wantCount: 35,
			wantFirst: "2026-09-27",
			wantLast:  "2026-10-31",
		},
		{
			// Sep 2026: Sep 1 is Tuesday (starts Aug 30 Sunday), Sep 30 is Wednesday (ends Oct 3 Saturday) -> 5 weeks (35 days)
			name:      "35-day grid for September 2026 with both leading and trailing days",
			year:      2026,
			month:     time.September,
			wantCount: 35,
			wantFirst: "2026-08-30",
			wantLast:  "2026-10-03",
		},
		{
			// May 2026: May 1 is Friday (starts Apr 26 Sunday), May 31 is Sunday (ends Jun 6 Saturday) -> 6 weeks (42 days)
			name:      "42-day grid for May 2026 spanning 6 weeks",
			year:      2026,
			month:     time.May,
			wantCount: 42,
			wantFirst: "2026-04-26",
			wantLast:  "2026-06-06",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dates := MonthGridDates(tc.year, tc.month)
			require.Len(t, dates, tc.wantCount)
			assert.Equal(t, tc.wantFirst, dates[0])
			assert.Equal(t, tc.wantLast, dates[len(dates)-1])

			// Verify Sunday start and Saturday end
			firstTime, err := time.Parse(dateLayout, dates[0])
			require.NoError(t, err)
			assert.Equal(t, time.Sunday, firstTime.Weekday())

			lastTime, err := time.Parse(dateLayout, dates[len(dates)-1])
			require.NoError(t, err)
			assert.Equal(t, time.Saturday, lastTime.Weekday())
		})
	}
}

func TestBuildMonthCalendar_DefaultsMissingRecordsToNoActivityOrFuture(t *testing.T) {
	t.Parallel()

	records := map[string]DailyRecord{
		"2026-09-28": {Date: "2026-09-28", WearHours: 18.0, SyncCount: 2},
		"2026-09-30": {Date: "2026-09-30", WearHours: 12.0, SyncCount: 1},
		"2026-10-21": {Date: "2026-10-21", WearHours: 6.5, SyncCount: 0},
	}

	days, err := BuildMonthCalendar("2026-10", "2026-10-21", records)
	require.NoError(t, err)
	require.Len(t, days, 35)

	byDate := make(map[string]DayEvaluation, len(days))
	for _, d := range days {
		byDate[d.Date] = d
	}

	// Missing past record -> NO_ACTIVITY with 0 wear and 0 sync
	assert.Equal(t, DayEvaluation{
		Date:  "2026-09-27",
		State: StateNoActivity,
		Wear:  WearEvaluation{Hours: 0, Met: false},
		Sync:  SyncEvaluation{Count: 0, Met: false},
	}, byDate["2026-09-27"])

	// Present MET record in trailing September days
	assert.Equal(t, DayEvaluation{
		Date:  "2026-09-28",
		State: StateMet,
		Wear:  WearEvaluation{Hours: 18.0, Met: true},
		Sync:  SyncEvaluation{Count: 2, Met: true},
	}, byDate["2026-09-28"])

	// Present UNMET record in trailing September days
	assert.Equal(t, DayEvaluation{
		Date:  "2026-09-30",
		State: StateUnmet,
		Wear:  WearEvaluation{Hours: 12.0, Met: false},
		Sync:  SyncEvaluation{Count: 1, Met: true},
	}, byDate["2026-09-30"])

	// asOf with wear > 0 and sync == 0 -> WAITING_TO_SYNC
	assert.Equal(t, StateWaitingToSync, byDate["2026-10-21"].State)

	// After asOf -> FUTURE
	assert.Equal(t, StateFuture, byDate["2026-10-22"].State)
}
