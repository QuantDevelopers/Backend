package divergence

import (
	"testing"
	"time"

	"github.com/QuantDevelopers/Backend/internal/domain/entity"
	"github.com/QuantDevelopers/Backend/internal/domain/enum"
	"github.com/QuantDevelopers/Backend/internal/infrastructure/database"
)

func TestMatchContractsForDate_D1(t *testing.T) {
	tradeDate := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	yesterday := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	nextMonth := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)

	underlyings := map[uint]entity.UnderlyingAsset{
		1: {Model: database.Model{ID: 1}, SymbolFA: "اهرم"},
	}

	tsetmc1 := "1001"
	tsetmc2 := "1002"
	tsetmc3 := "1003"
	tsetmc4 := "1004"

	contracts := []entity.OptionContract{
		{
			Model:             database.Model{ID: 10},
			UnderlyingAssetID: 1,
			SymbolFA:          "ضهرم1001",
			ContractType:      string(enum.ContractTypeCall),
			StrikePrice:       70000,
			ContractSize:      1000,
			ExpirationDate:    nextMonth,
			IsActive:          true,
			Status:            "ACTIVE",
			TSETMCID:          &tsetmc1,
		},
		{
			Model:             database.Model{ID: 11},
			UnderlyingAssetID: 1,
			SymbolFA:          "ضهرم1002",
			ContractType:      string(enum.ContractTypeCall),
			StrikePrice:       65000,
			ContractSize:      1000,
			ExpirationDate:    yesterday,
			IsActive:          false,
			Status:            "EXPIRED",
			TSETMCID:          &tsetmc2,
		},
		{
			Model:             database.Model{ID: 12},
			UnderlyingAssetID: 1,
			SymbolFA:          "ضهرم1003",
			ContractType:      string(enum.ContractTypePut),
			StrikePrice:       72000,
			ContractSize:      2000,
			ExpirationDate:    nextMonth,
			IsActive:          true,
			Status:            "ADJUSTED",
			TSETMCID:          &tsetmc3,
		},
		{
			Model:             database.Model{ID: 13},
			UnderlyingAssetID: 999,
			SymbolFA:          "ضهرم1004",
			ContractType:      string(enum.ContractTypeCall),
			StrikePrice:       70000,
			ContractSize:      1000,
			ExpirationDate:    nextMonth,
			TSETMCID:          &tsetmc4,
		},
	}

	matched := MatchContractsForDate(tradeDate, contracts, underlyings)
	if len(matched) != 4 {
		t.Fatalf("expected all 4 contracts preserved in history, got %d", len(matched))
	}

	if matched[0].MatchStatus != ContractMatchValid {
		t.Errorf("expected contract 10 VALID, got %s (%s)", matched[0].MatchStatus, matched[0].MatchReason)
	}
	if !matched[1].IsExpiredOnDate || matched[1].MatchStatus != ContractMatchValid {
		t.Errorf("expected expired contract 11 preserved & VALID, got expired=%v status=%s", matched[1].IsExpiredOnDate, matched[1].MatchStatus)
	}
	if !matched[2].IsAdjusted || matched[2].MatchStatus != ContractMatchValid {
		t.Errorf("expected adjusted contract 12 preserved & VALID, got adjusted=%v status=%s", matched[2].IsAdjusted, matched[2].MatchStatus)
	}
	if matched[3].MatchStatus != ContractMatchAmbiguous {
		t.Errorf("expected unknown underlying contract 13 AMBIGUOUS, got %s", matched[3].MatchStatus)
	}
}

func TestAlignTimelinesAndFreshness_D2_D3(t *testing.T) {
	day1 := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	holiday := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)

	calendar := []MarketSession{
		{Date: day1, IsHoliday: false},
		{Date: holiday, IsHoliday: true},
		{Date: day2, IsHoliday: false},
	}

	tDay1Opt := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
	tHoliday := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	tDay2Open := time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC)
	tDay2Fresh := time.Date(2026, 10, 29, 9, 5, 0, 0, time.UTC)
	tDay2BoundaryFresh := time.Date(2026, 10, 29, 9, 10, 0, 0, time.UTC)
	tDay2BoundaryStale := time.Date(2026, 10, 29, 9, 10, 1, 0, time.UTC)

	grid := []time.Time{
		tDay1Opt,
		tHoliday,
		tDay2Open,
		tDay2Fresh,
		tDay2BoundaryFresh,
		tDay2BoundaryStale,
	}

	underlyingTrades := []TradePoint{
		{TradeTime: tDay1Opt, IngestionTime: tDay1Opt.Add(2 * time.Second), Price: 70000, Volume: 1000},
		{TradeTime: tDay2Open, IngestionTime: tDay2Open.Add(2 * time.Second), Price: 72000, Volume: 5000},
		{TradeTime: tDay2BoundaryStale, IngestionTime: tDay2BoundaryStale.Add(2 * time.Second), Price: 72500, Volume: 3000},
	}

	optionTrades := []TradePoint{
		{TradeTime: tDay1Opt, IngestionTime: tDay1Opt.Add(3 * time.Second), Price: 5000, Volume: 10},
		// Option trades at 09:05:00 on day2 (should NOT leak into 09:00:00).
		{TradeTime: tDay2Fresh, IngestionTime: tDay2Fresh.Add(3 * time.Second), Price: 5400, Volume: 20},
	}

	aligned := AlignTimelines(calendar, grid, underlyingTrades, optionTrades)
	if len(aligned) != len(grid) {
		t.Fatalf("expected %d aligned points, got %d", len(grid), len(aligned))
	}

	// No look-ahead bias at tDay2Open (09:00:00): last observable option must still be yesterday's trade!
	if aligned[2].OptionObservedInBucket {
		t.Errorf("expected no option trade in bucket at 09:00:00")
	}
	if aligned[2].LastObservableOption == nil || !aligned[2].LastObservableOption.TradeTime.Equal(tDay1Opt) {
		t.Errorf("expected last observable option at 09:00:00 to be yesterday's trade, got %+v", aligned[2].LastObservableOption)
	}

	freshness := EvaluateFreshness(aligned, calendar, nil, FreshnessConfig{
		MaxAgeSeconds: 300,
		MaxSessionAge: 0,
	})

	// Index 1: holiday -> halt
	if freshness[1].Flag != FreshnessHalt {
		t.Errorf("expected holiday flag halt, got %s", freshness[1].Flag)
	}
	// Index 2: yesterday's option trade with today's stock move -> stale_price
	if freshness[2].Flag != FreshnessStalePrice {
		t.Errorf("expected yesterday's option on today's stock move to be stale_price, got %s", freshness[2].Flag)
	}
	if freshness[2].AgeSessions == nil || *freshness[2].AgeSessions != 1 {
		t.Errorf("expected AgeSessions=1 across holiday, got %v", freshness[2].AgeSessions)
	}
	// Index 3: exact trade at 09:05:00 -> fresh (age=0s)
	if freshness[3].Flag != FreshnessFresh {
		t.Errorf("expected fresh at 09:05:00, got %s", freshness[3].Flag)
	}
	// Index 4: 300s after 09:05:00 -> still fresh (boundary)
	if freshness[4].Flag != FreshnessFresh {
		t.Errorf("expected fresh at exact 300s boundary, got %s", freshness[4].Flag)
	}
	// Index 5: 301s after 09:05:00 -> stale_price
	if freshness[5].Flag != FreshnessStalePrice {
		t.Errorf("expected stale_price at 301s, got %s", freshness[5].Flag)
	}
}
