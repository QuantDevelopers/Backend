package divergence

import (
	"strings"
	"time"

	"github.com/QuantDevelopers/Backend/internal/domain/entity"
	"github.com/QuantDevelopers/Backend/internal/domain/enum"
)

// ContractMatchStatus represents the D1 validation state of an option-to-underlying link.
type ContractMatchStatus string

const (
	ContractMatchValid     ContractMatchStatus = "VALID"
	ContractMatchInvalid   ContractMatchStatus = "INVALID"
	ContractMatchAmbiguous ContractMatchStatus = "AMBIGUOUS"
)

// MatchedContract holds the contract metadata resolved for a specific trade date (D1).
// Adjusted and expired contracts are preserved in history and never dropped.
type MatchedContract struct {
	OptionContractID  uint
	UnderlyingAssetID uint
	UnderlyingSymbol  string
	SymbolFA          string
	ContractType      enum.ContractType
	StrikePrice       float64
	ContractSize      int
	ExpirationDate    time.Time
	BeginDate         *time.Time
	IsActive          bool
	Status            string
	IsExpiredOnDate   bool
	IsAdjusted        bool
	MatchStatus       ContractMatchStatus
	MatchReason       string
}

// MatchContractsForDate resolves option contracts against their underlying assets on tradeDate.
// It preserves expired and modified/adjusted contracts and flags invalid or ambiguous mappings.
func MatchContractsForDate(
	tradeDate time.Time,
	contracts []entity.OptionContract,
	underlyings map[uint]entity.UnderlyingAsset,
) []MatchedContract {
	dateOnly := normalizeDate(tradeDate)

	// Count occurrences of normalized SymbolFA and TSETMCID to detect ambiguous mappings.
	symbolCounts := make(map[string]int, len(contracts))
	tsetmcCounts := make(map[string]int, len(contracts))
	for _, c := range contracts {
		if sym := strings.TrimSpace(c.SymbolFA); sym != "" {
			symbolCounts[sym]++
		}
		if c.TSETMCID != nil {
			if id := strings.TrimSpace(*c.TSETMCID); id != "" {
				tsetmcCounts[id]++
			}
		}
	}

	results := make([]MatchedContract, 0, len(contracts))
	for _, c := range contracts {
		expDate := normalizeDate(c.ExpirationDate)
		isExpired := !expDate.IsZero() && expDate.Before(dateOnly)
		isAdjusted := strings.EqualFold(strings.TrimSpace(c.Status), "ADJUSTED") ||
			strings.EqualFold(strings.TrimSpace(c.Status), "MODIFIED") ||
			c.ContractSize != 1000

		parsedType, typeErr := enum.ParseContractType(c.ContractType)
		underlying, hasUnderlying := underlyings[c.UnderlyingAssetID]

		matched := MatchedContract{
			OptionContractID:  c.ID,
			UnderlyingAssetID: c.UnderlyingAssetID,
			UnderlyingSymbol:  underlying.SymbolFA,
			SymbolFA:          c.SymbolFA,
			ContractType:      parsedType,
			StrikePrice:       c.StrikePrice,
			ContractSize:      c.ContractSize,
			ExpirationDate:    expDate,
			BeginDate:         c.BeginDate,
			IsActive:          c.IsActive,
			Status:            c.Status,
			IsExpiredOnDate:   isExpired,
			IsAdjusted:        isAdjusted,
			MatchStatus:       ContractMatchValid,
		}

		sym := strings.TrimSpace(c.SymbolFA)
		var tsetmcID string
		if c.TSETMCID != nil {
			tsetmcID = strings.TrimSpace(*c.TSETMCID)
		}

		switch {
		case c.UnderlyingAssetID == 0 || !hasUnderlying:
			matched.MatchStatus = ContractMatchAmbiguous
			matched.MatchReason = "missing or unknown underlying asset"
		case sym != "" && symbolCounts[sym] > 1:
			matched.MatchStatus = ContractMatchAmbiguous
			matched.MatchReason = "duplicate contract symbol on date"
		case tsetmcID != "" && tsetmcCounts[tsetmcID] > 1:
			matched.MatchStatus = ContractMatchAmbiguous
			matched.MatchReason = "duplicate TSETMC ID on date"
		case typeErr != nil:
			matched.MatchStatus = ContractMatchInvalid
			matched.MatchReason = "invalid contract type"
		case c.StrikePrice <= 0:
			matched.MatchStatus = ContractMatchInvalid
			matched.MatchReason = "non-positive strike price"
		case c.ContractSize <= 0:
			matched.MatchStatus = ContractMatchInvalid
			matched.MatchReason = "non-positive contract size"
		case expDate.IsZero():
			matched.MatchStatus = ContractMatchInvalid
			matched.MatchReason = "missing expiration date"
		case c.BeginDate != nil && normalizeDate(*c.BeginDate).After(dateOnly):
			matched.MatchStatus = ContractMatchInvalid
			matched.MatchReason = "trade date precedes contract begin date"
		}

		results = append(results, matched)
	}

	return results
}

func normalizeDate(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}
