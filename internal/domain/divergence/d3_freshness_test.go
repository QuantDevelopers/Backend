package divergence

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEvaluateFreshnessThresholdAndQuality(t *testing.T) {
	now := time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC)
	date := normalizeDate(now)
	calendar := []MarketSession{{Date: date}}
	complete := func(time.Time) bool { return false }
	for _, test := range []struct {
		name      string
		age       time.Duration
		gap       func(time.Time) bool
		wantFlag  FreshnessFlag
		wantStale bool
		wantGap   bool
	}{
		{"at threshold", 300 * time.Second, complete, FreshnessFresh, false, false},
		{"one nanosecond past threshold", 300*time.Second + time.Nanosecond, complete, FreshnessStalePrice, true, false},
		{"past threshold", 301 * time.Second, complete, FreshnessStalePrice, true, false},
		{"known data gap", time.Second, func(time.Time) bool { return true }, FreshnessDataGap, false, true},
		{"unknown coverage", time.Second, nil, FreshnessDataGap, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			trade := &TradePoint{TradeTime: now.Add(-test.age), IngestionTime: now.Add(time.Second), Price: 100}
			points := []AlignedPoint{{Timestamp: now, SessionDate: date, LastObservableOption: trade}}
			result := EvaluateFreshness(points, calendar, test.gap, FreshnessConfig{MaxAgeSeconds: 300})[0]
			require.Equal(t, test.wantFlag, result.Flag)
			require.Equal(t, test.wantStale, result.IsStalePrice)
			require.Equal(t, test.wantGap, result.HasDataGap)
			require.Equal(t, int64(test.age/time.Second), *result.AgeSeconds)
			require.Equal(t, 0, *result.AgeSessions)
			require.Equal(t, trade.IngestionTime, *result.IngestionTime)
			require.False(t, result.NoTrade)
		})
	}
}

func TestEvaluateFreshnessSessionAgeAcrossHolidays(t *testing.T) {
	day := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	holiday := day.AddDate(0, 0, 1)
	next := day.AddDate(0, 0, 2)
	calendar := []MarketSession{{Date: next}, {Date: holiday, IsHoliday: true}, {Date: day}, {Date: day}}
	tradeTime := day.Add(12 * time.Hour)
	grid := []time.Time{next.Add(9 * time.Hour), holiday.Add(9 * time.Hour)}
	points := AlignTimelines(calendar, grid, nil, []TradePoint{{TradeTime: tradeTime, Price: 100}})
	result := EvaluateFreshness(points, calendar, func(time.Time) bool { return false }, FreshnessConfig{MaxAgeSeconds: 7 * 86400})
	require.Len(t, result, 2)
	require.Equal(t, FreshnessHoliday, result[0].Flag)
	require.True(t, result[0].IsHoliday)
	require.False(t, result[0].IsHalted)
	require.Equal(t, 0, *result[0].AgeSessions)
	require.NotNil(t, result[0].AgeSeconds)
	require.Equal(t, FreshnessStalePrice, result[1].Flag)
	require.True(t, result[1].IsStalePrice)
	require.True(t, result[1].NoTrade)
	require.Equal(t, 1, *result[1].AgeSessions)
	require.Equal(t, int64(grid[0].Sub(tradeTime)/time.Second), *result[1].AgeSeconds)
	require.Nil(t, result[1].IngestionTime)
}

func TestEvaluateFreshnessMissingTradeAndHalt(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	date := normalizeDate(now)
	for _, test := range []struct {
		name    string
		halted  bool
		gap     bool
		want    FreshnessFlag
		noTrade bool
	}{
		{"no trade with complete coverage", false, false, FreshnessNoTrade, true},
		{"missing coverage", false, true, FreshnessDataGap, false},
		{"official halt", true, false, FreshnessHalt, true},
		{"halt and gap", true, true, FreshnessDataGap, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			calendar := []MarketSession{{Date: date, IsHalted: test.halted}}
			points := AlignTimelines(calendar, []time.Time{now}, nil, nil)
			result := EvaluateFreshness(points, calendar, func(time.Time) bool { return test.gap }, FreshnessConfig{})[0]
			require.Equal(t, test.want, result.Flag)
			require.Equal(t, test.halted, result.IsHalted)
			require.Equal(t, test.noTrade, result.NoTrade)
			require.Nil(t, result.AgeSeconds)
			require.Nil(t, result.AgeSessions)
		})
	}
}

func TestEvaluateFreshnessIncompleteCalendar(t *testing.T) {
	day := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	next := day.AddDate(0, 0, 2)
	for _, test := range []struct {
		name     string
		calendar []MarketSession
	}{
		{"missing trade date", []MarketSession{{Date: next}}},
		{"missing observation date", []MarketSession{{Date: day}}},
		{"missing intermediate date", []MarketSession{{Date: day}, {Date: next}}},
		{"conflicting duplicate", []MarketSession{{Date: day}, {Date: day, IsHoliday: true}, {Date: day.AddDate(0, 0, 1)}, {Date: next}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			point := AlignedPoint{Timestamp: next.Add(9 * time.Hour), SessionDate: next, LastObservableOption: &TradePoint{TradeTime: day.Add(12 * time.Hour), Price: 100}}
			result := EvaluateFreshness([]AlignedPoint{point}, test.calendar, func(time.Time) bool { return false }, FreshnessConfig{})[0]
			require.Equal(t, FreshnessDataGap, result.Flag)
			require.Nil(t, result.AgeSessions)
			require.NotNil(t, result.AgeSeconds)
			require.True(t, result.IsStalePrice)
			require.False(t, result.NoTrade)
		})
	}
}

func TestEvaluateFreshnessRejectsInvalidTrade(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	date := normalizeDate(now)
	for _, trade := range []TradePoint{
		{TradeTime: now.Add(time.Second), Price: 100},
		{Price: 100},
		{TradeTime: now, Price: 0},
		{TradeTime: now, Price: 100, IsCanceled: true},
		{TradeTime: now, Price: 100, IsOutlier: true},
	} {
		point := AlignedPoint{Timestamp: now, SessionDate: date, LastObservableOption: &trade}
		result := EvaluateFreshness([]AlignedPoint{point}, []MarketSession{{Date: date}}, func(time.Time) bool { return false }, FreshnessConfig{})[0]
		require.Equal(t, FreshnessDataGap, result.Flag)
		require.Nil(t, result.AgeSeconds)
		require.Nil(t, result.AgeSessions)
	}
}

func TestEvaluateFreshnessCustomAndDefaultThreshold(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	date := normalizeDate(now)
	points := []AlignedPoint{{Timestamp: now, SessionDate: date, LastObservableOption: &TradePoint{TradeTime: now.Add(-2 * time.Minute), Price: 100}}}
	for _, test := range []struct {
		threshold int
		flag      FreshnessFlag
	}{
		{60, FreshnessStalePrice}, {0, FreshnessFresh}, {-1, FreshnessFresh},
	} {
		result := EvaluateFreshness(points, []MarketSession{{Date: date}}, func(time.Time) bool { return false }, FreshnessConfig{MaxAgeSeconds: test.threshold})
		require.Equal(t, test.flag, result[0].Flag)
	}
	require.Empty(t, EvaluateFreshness(nil, nil, nil, FreshnessConfig{}))
}

func TestEvaluateFreshnessPreservesAgesDuringHaltAndIntradayGap(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	date := normalizeDate(now)
	calendar := []MarketSession{{Date: date, IsHalted: true}}
	trade := TradePoint{TradeTime: now.Add(-time.Minute), Price: 100}
	grid := []time.Time{now, now.Add(time.Minute)}
	points := AlignTimelines(calendar, grid, nil, []TradePoint{trade})
	var checked []time.Time
	results := EvaluateFreshness(points, calendar, func(timestamp time.Time) bool {
		checked = append(checked, timestamp)
		return timestamp.Equal(grid[1])
	}, FreshnessConfig{})
	require.Equal(t, grid, checked)
	require.Equal(t, FreshnessHalt, results[0].Flag)
	require.Equal(t, FreshnessDataGap, results[1].Flag)
	for i, result := range results {
		require.True(t, result.IsHalted)
		require.Equal(t, int64((i+1)*60), *result.AgeSeconds)
		require.Equal(t, 0, *result.AgeSessions)
		require.False(t, result.NoTrade)
	}
}
