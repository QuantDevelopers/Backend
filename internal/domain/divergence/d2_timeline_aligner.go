package divergence

import (
	"sort"
	"time"
)

// MarketSession describes a single calendar date on the market schedule.
type MarketSession struct {
	Date      time.Time
	IsHoliday bool
	IsHalted  bool
}

// TradePoint represents a single observable trade with distinct trade and ingestion times.
type TradePoint struct {
	TradeTime     time.Time
	IngestionTime time.Time
	Price         float64
	Volume        int64
	IsCanceled    bool
	IsOutlier     bool
}

// AlignedPoint represents a single point on the synchronized stock/option timeline (D2).
// Future trades (TradeTime > Timestamp) are never exposed here (no look-ahead bias).
type AlignedPoint struct {
	Timestamp                time.Time
	SessionDate              time.Time
	UnderlyingTrade          *TradePoint
	LastObservableUnderlying *TradePoint
	OptionTrade              *TradePoint
	LastObservableOption     *TradePoint
	OptionObservedInBucket   bool
	IsHoliday                bool
	IsHalted                 bool
}

// AlignTimelines aligns underlying and option trades onto a shared market grid without look-ahead bias.
// Holidays and absence of option trades are explicitly preserved and never treated as constant-price trades.
func AlignTimelines(
	calendar []MarketSession,
	grid []time.Time,
	underlyingTrades []TradePoint,
	optionTrades []TradePoint,
) []AlignedPoint {
	sessionByDate := make(map[time.Time]MarketSession, len(calendar))
	for _, s := range calendar {
		d := normalizeDate(s.Date)
		sessionByDate[d] = MarketSession{
			Date:      d,
			IsHoliday: s.IsHoliday,
			IsHalted:  s.IsHalted,
		}
	}

	sortedGrid := make([]time.Time, len(grid))
	copy(sortedGrid, grid)
	sort.Slice(sortedGrid, func(i, j int) bool {
		return sortedGrid[i].Before(sortedGrid[j])
	})

	uTrades := filterAndSortTrades(underlyingTrades)
	oTrades := filterAndSortTrades(optionTrades)

	aligned := make([]AlignedPoint, 0, len(sortedGrid))
	uIdx := 0
	oIdx := 0
	var lastU *TradePoint
	var lastO *TradePoint

	for _, ts := range sortedGrid {
		tUTC := ts.UTC()
		sessDate := normalizeDate(tUTC)
		sess := sessionByDate[sessDate]

		var uInBucket *TradePoint
		for uIdx < len(uTrades) && !uTrades[uIdx].TradeTime.UTC().After(tUTC) {
			tp := uTrades[uIdx]
			lastU = &tp
			if uTrades[uIdx].TradeTime.UTC().Equal(tUTC) {
				uInBucket = &tp
			}
			uIdx++
		}

		var oInBucket *TradePoint
		for oIdx < len(oTrades) && !oTrades[oIdx].TradeTime.UTC().After(tUTC) {
			tp := oTrades[oIdx]
			lastO = &tp
			if oTrades[oIdx].TradeTime.UTC().Equal(tUTC) {
				oInBucket = &tp
			}
			oIdx++
		}

		aligned = append(aligned, AlignedPoint{
			Timestamp:                tUTC,
			SessionDate:              sessDate,
			UnderlyingTrade:          uInBucket,
			LastObservableUnderlying: lastU,
			OptionTrade:              oInBucket,
			LastObservableOption:     lastO,
			OptionObservedInBucket:   oInBucket != nil,
			IsHoliday:                sess.IsHoliday,
			IsHalted:                 sess.IsHalted,
		})
	}

	return aligned
}

func filterAndSortTrades(trades []TradePoint) []TradePoint {
	valid := make([]TradePoint, 0, len(trades))
	for _, tr := range trades {
		if tr.IsCanceled || tr.IsOutlier || tr.TradeTime.IsZero() {
			continue
		}
		valid = append(valid, tr)
	}
	sort.Slice(valid, func(i, j int) bool {
		return valid[i].TradeTime.Before(valid[j].TradeTime)
	})
	return valid
}
