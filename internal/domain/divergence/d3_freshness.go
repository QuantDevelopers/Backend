package divergence

import "time"

// FreshnessFlag classifies option price freshness and data quality at a point in time (D3).
type FreshnessFlag string

const (
	FreshnessFresh      FreshnessFlag = "fresh"
	FreshnessStalePrice FreshnessFlag = "stale_price"
	FreshnessNoTrade    FreshnessFlag = "no_trade"
	FreshnessHalt       FreshnessFlag = "halt"
	FreshnessDataGap    FreshnessFlag = "data_gap"
)

// FreshnessConfig holds configurable thresholds for D3 freshness evaluation.
type FreshnessConfig struct {
	MaxAgeSeconds int
	MaxSessionAge int
}

// FreshnessResult reports the computed option price age and quality classification at Timestamp.
type FreshnessResult struct {
	Timestamp           time.Time
	Flag                FreshnessFlag
	AgeSeconds          *int64
	AgeSessions         *int
	LastOptionTradeTime *time.Time
	IngestionTime       *time.Time
}

// EvaluateFreshness computes option trade age (in seconds and trading sessions) and separates
// stale prices, no-trade periods, halts, and data gaps.
func EvaluateFreshness(
	points []AlignedPoint,
	calendar []MarketSession,
	hasDataGap func(sessionDate time.Time) bool,
	cfg FreshnessConfig,
) []FreshnessResult {
	if cfg.MaxAgeSeconds <= 0 {
		cfg.MaxAgeSeconds = 300
	}
	if cfg.MaxSessionAge < 0 {
		cfg.MaxSessionAge = 0
	}

	tradingDayIndex := buildTradingDayIndex(calendar)
	results := make([]FreshnessResult, 0, len(points))

	for _, pt := range points {
		res := FreshnessResult{
			Timestamp: pt.Timestamp,
		}

		if pt.IsHoliday || pt.IsHalted {
			res.Flag = FreshnessHalt
			results = append(results, res)
			continue
		}

		if hasDataGap != nil && hasDataGap(pt.SessionDate) {
			res.Flag = FreshnessDataGap
			results = append(results, res)
			continue
		}

		if pt.LastObservableOption == nil {
			res.Flag = FreshnessNoTrade
			results = append(results, res)
			continue
		}

		lastOpt := pt.LastObservableOption
		tradeTime := lastOpt.TradeTime.UTC()
		ingestionTime := lastOpt.IngestionTime.UTC()
		ageSec := int64(pt.Timestamp.UTC().Sub(tradeTime).Seconds())
		if ageSec < 0 {
			ageSec = 0
		}

		ageSessions := countSessionDistance(
			normalizeDate(tradeTime),
			pt.SessionDate,
			tradingDayIndex,
		)

		res.AgeSeconds = &ageSec
		res.AgeSessions = &ageSessions
		res.LastOptionTradeTime = &tradeTime
		res.IngestionTime = &ingestionTime

		if ageSessions > cfg.MaxSessionAge || ageSec > int64(cfg.MaxAgeSeconds) {
			res.Flag = FreshnessStalePrice
		} else {
			res.Flag = FreshnessFresh
		}

		results = append(results, res)
	}

	return results
}

func buildTradingDayIndex(calendar []MarketSession) map[time.Time]int {
	index := make(map[time.Time]int, len(calendar))
	dayNum := 0
	for _, s := range calendar {
		if s.IsHoliday {
			continue
		}
		d := normalizeDate(s.Date)
		if _, exists := index[d]; !exists {
			index[d] = dayNum
			dayNum++
		}
	}
	return index
}

func countSessionDistance(fromDate, toDate time.Time, tradingDayIndex map[time.Time]int) int {
	if fromDate.Equal(toDate) {
		return 0
	}
	fromIdx, okFrom := tradingDayIndex[fromDate]
	toIdx, okTo := tradingDayIndex[toDate]
	if okFrom && okTo {
		if toIdx >= fromIdx {
			return toIdx - fromIdx
		}
		return 0
	}
	// Fallback when calendar does not contain both dates: any different date is at least 1 session apart.
	if toDate.After(fromDate) {
		return 1
	}
	return 0
}
