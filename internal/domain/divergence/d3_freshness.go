package divergence

import (
	"math"
	"sort"
	"time"
)

const DefaultFreshnessThresholdSeconds = 300

type FreshnessFlag string

const (
	FreshnessFresh      FreshnessFlag = "fresh"
	FreshnessStalePrice FreshnessFlag = "stale_price"
	FreshnessNoTrade    FreshnessFlag = "no_trade"
	FreshnessHalt       FreshnessFlag = "halt"
	FreshnessHoliday    FreshnessFlag = "holiday"
	FreshnessDataGap    FreshnessFlag = "data_gap"
)

type FreshnessConfig struct {
	MaxAgeSeconds int
}

// FreshnessResult keeps quality flags independent, including during market closures.
// AgeSeconds is nil without a usable observation. AgeSessions is nil when
// the trading calendar is incomplete.
type FreshnessResult struct {
	Timestamp           time.Time
	Flag                FreshnessFlag
	AgeSeconds          *int64
	AgeSessions         *int
	LastOptionTradeTime *time.Time
	IngestionTime       *time.Time
	IsStalePrice        bool
	// NoTrade means no trade has been observed in the current session with confirmed coverage.
	NoTrade    bool
	IsHalted   bool
	IsHoliday  bool
	HasDataGap bool
}

type freshnessCalendarDay struct {
	session MarketSession
	ordinal int
	segment int
}

// EvaluateFreshness evaluates D2 output using the same UTC date convention.
// calendar must cover every date from the last trade through the observation,
// including holidays. hasDataGap reports missing source coverage at each observation timestamp.
// A nil callback means coverage is unknown and is classified as a data gap.
// Previous-session prices are always stale, even with a large age threshold.
func EvaluateFreshness(
	points []AlignedPoint,
	calendar []MarketSession,
	hasDataGap func(timestamp time.Time) bool,
	cfg FreshnessConfig,
) []FreshnessResult {
	if cfg.MaxAgeSeconds <= 0 {
		cfg.MaxAgeSeconds = DefaultFreshnessThresholdSeconds
	}
	index := indexFreshnessCalendar(calendar)
	results := make([]FreshnessResult, 0, len(points))
	for _, point := range points {
		result := evaluatePointFreshness(point, index, hasDataGap, cfg)
		results = append(results, result)
	}
	return results
}

func evaluatePointFreshness(
	point AlignedPoint,
	calendar map[time.Time]freshnessCalendarDay,
	hasDataGap func(time.Time) bool,
	cfg FreshnessConfig,
) FreshnessResult {
	datetime := point.Timestamp.UTC()
	date := normalizeDate(datetime)
	day, knownDate := calendar[date]
	result := FreshnessResult{
		Timestamp: datetime,
		IsHoliday: point.IsHoliday || day.session.IsHoliday,
		IsHalted:  point.IsHalted || day.session.IsHalted,
		HasDataGap: !knownDate || datetime.IsZero() ||
			!normalizeDate(point.SessionDate).Equal(date),
	}
	if hasDataGap == nil || hasDataGap(datetime) {
		result.HasDataGap = true
	}

	trade := point.LastObservableOption
	if trade == nil {
		result.NoTrade = !result.HasDataGap
		result.Flag = primaryFreshnessFlag(result)
		return result
	}
	if trade.TradeTime.IsZero() || trade.TradeTime.After(datetime) ||
		trade.IsCanceled || trade.IsOutlier || trade.Price <= 0 ||
		math.IsNaN(trade.Price) || math.IsInf(trade.Price, 0) {
		result.HasDataGap = true
		result.Flag = primaryFreshnessFlag(result)
		return result
	}

	tradeTime := trade.TradeTime.UTC()
	result.LastOptionTradeTime = &tradeTime
	if !trade.IngestionTime.IsZero() {
		ingestionTime := trade.IngestionTime.UTC()
		result.IngestionTime = &ingestionTime
	}
	age := datetime.Sub(tradeTime)
	seconds := int64(age / time.Second)
	result.AgeSeconds = &seconds
	result.IsStalePrice = age.Seconds() > float64(cfg.MaxAgeSeconds)

	tradeDate := normalizeDate(tradeTime)
	tradeDay, knownTradeDate := calendar[tradeDate]
	if !knownTradeDate || tradeDay.session.IsHoliday || !knownDate || tradeDay.segment != day.segment {
		result.HasDataGap = true
	} else {
		sessions := day.ordinal - tradeDay.ordinal
		result.AgeSessions = &sessions
		result.IsStalePrice = result.IsStalePrice || sessions > 0
	}
	// Never mark a carried price fresh when its trading calendar is incomplete.
	result.IsStalePrice = result.IsStalePrice || tradeDate.Before(date)
	result.NoTrade = !result.HasDataGap && tradeDate.Before(date)
	result.Flag = primaryFreshnessFlag(result)
	return result
}

func primaryFreshnessFlag(result FreshnessResult) FreshnessFlag {
	switch {
	case result.HasDataGap:
		return FreshnessDataGap
	case result.IsHoliday:
		return FreshnessHoliday
	case result.IsHalted:
		return FreshnessHalt
	case result.IsStalePrice:
		return FreshnessStalePrice
	case result.NoTrade:
		return FreshnessNoTrade
	default:
		return FreshnessFresh
	}
}

func indexFreshnessCalendar(calendar []MarketSession) map[time.Time]freshnessCalendarDay {
	byDate := make(map[time.Time]MarketSession, len(calendar))
	conflicts := make(map[time.Time]bool)
	for _, session := range calendar {
		date := normalizeDate(session.Date)
		if date.IsZero() {
			continue
		}
		previous, exists := byDate[date]
		if exists && (previous.IsHoliday != session.IsHoliday || previous.IsHalted != session.IsHalted) {
			conflicts[date] = true
		}
		byDate[date] = session
	}
	dates := make([]time.Time, 0, len(byDate))
	for date := range byDate {
		if !conflicts[date] {
			dates = append(dates, date)
		}
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	index := make(map[time.Time]freshnessCalendarDay, len(dates))
	ordinal, segment := 0, 0
	for i, date := range dates {
		if i > 0 && !dates[i-1].AddDate(0, 0, 1).Equal(date) {
			segment++
		}
		session := byDate[date]
		if !session.IsHoliday {
			ordinal++
		}
		index[date] = freshnessCalendarDay{session: session, ordinal: ordinal, segment: segment}
	}
	return index
}
