// Rebuild the R1 research cases from tracked phase-one samples.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	minUnderlyingReturn = 0.5
	flatOptionReturn    = 0.1
	maxPriceAge         = 300
)

type trade struct {
	Time     int     `json:"hEven"`
	Sequence int     `json:"nTran"`
	Price    float64 `json:"pTran"`
	Volume   int64   `json:"qTitTran"`
	Canceled int     `json:"canceled"`
	seconds  int
}

type point struct {
	Time       string  `json:"time"`
	Sequence   int     `json:"sequence"`
	Price      float64 `json:"price"`
	AgeSeconds int     `json:"age_seconds"`
}

type sampleCase struct {
	id, start, end, expected string
}

func parseClock(clock string) (int, error) {
	parsed, err := time.Parse("15:04:05", clock)
	if err != nil {
		return 0, err
	}
	return parsed.Hour()*3600 + parsed.Minute()*60 + parsed.Second(), nil
}

func loadTrades(path string) ([]trade, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var payload struct {
		Trades []trade `json:"tradeHistory"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, "", err
	}
	if payload.Trades == nil {
		return nil, "", fmt.Errorf("missing tradeHistory in %s", path)
	}
	trades := make([]trade, 0, len(payload.Trades))
	for _, row := range payload.Trades {
		if row.Canceled != 0 {
			continue
		}
		clock := fmt.Sprintf("%02d:%02d:%02d", row.Time/10000, row.Time/100%100, row.Time%100)
		row.seconds, err = parseClock(clock)
		if err != nil {
			return nil, "", fmt.Errorf("%s trade %d: %w", path, row.Sequence, err)
		}
		if row.Price <= 0 || row.Volume <= 0 {
			return nil, "", fmt.Errorf("invalid price or volume in %s trade %d", path, row.Sequence)
		}
		trades = append(trades, row)
	}
	sort.Slice(trades, func(i, j int) bool {
		if trades[i].seconds == trades[j].seconds {
			return trades[i].Sequence < trades[j].Sequence
		}
		return trades[i].seconds < trades[j].seconds
	})
	return trades, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func latest(trades []trade, timestamp int) (point, error) {
	index := sort.Search(len(trades), func(i int) bool {
		return trades[i].seconds > timestamp
	}) - 1
	if index < 0 {
		return point{}, fmt.Errorf("no preceding same-day trade at %d seconds", timestamp)
	}
	row := trades[index]
	return point{
		Time:     fmt.Sprintf("%02d:%02d:%02d", row.seconds/3600, row.seconds/60%60, row.seconds%60),
		Sequence: row.Sequence, Price: row.Price, AgeSeconds: timestamp - row.seconds,
	}, nil
}

func classify(tradeCount int, fresh bool, optionReturn float64) string {
	if tradeCount == 0 {
		if fresh {
			return "fresh_no_trade"
		}
		return "stale_no_trade"
	}
	if !fresh {
		return "stale_with_trades"
	}
	if math.Abs(optionReturn) <= flatOptionReturn {
		return "fresh_flat"
	}
	if optionReturn < 0 {
		return "fresh_opposite"
	}
	return "fresh_same_direction"
}

func analyze(sample sampleCase, underlying, option []trade) (map[string]any, error) {
	begin, err := parseClock(sample.start)
	if err != nil {
		return nil, err
	}
	finish, err := parseClock(sample.end)
	if err != nil {
		return nil, err
	}
	endpoints := make(map[string][2]point)
	returns := make(map[string]float64)
	fresh := true
	for name, trades := range map[string][]trade{"underlying": underlying, "option": option} {
		var points [2]point
		for i, timestamp := range []int{begin, finish} {
			points[i], err = latest(trades, timestamp)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", sample.id, name, err)
			}
			fresh = fresh && points[i].AgeSeconds <= maxPriceAge
		}
		endpoints[name] = points
		returns[name] = math.Round(100*(points[1].Price/points[0].Price-1)*1e6) / 1e6
	}
	var tradeCount int
	var volume int64
	for _, row := range option {
		if begin < row.seconds && row.seconds <= finish {
			tradeCount++
			volume += row.Volume
		}
	}
	candidate := returns["underlying"] >= minUnderlyingReturn && returns["option"] <= flatOptionReturn
	observation := classify(tradeCount, fresh, returns["option"])
	if observation != sample.expected {
		return nil, fmt.Errorf("%s changed: got %s, expected %s", sample.id, observation, sample.expected)
	}
	return map[string]any{
		"id": sample.id, "date": "2026-10-27", "start": sample.start, "end": sample.end,
		"endpoints": endpoints, "returns_pct": returns,
		"option_trades_in_window": tradeCount, "option_volume_in_window": volume,
		"observation": observation, "candidate": candidate,
		"valid_under_exploratory_rule": candidate && fresh && tradeCount > 0,
		"coverage":                     "local_sample_only", "order_book": nil, "official_trading_status": nil,
	}, nil
}

func run() error {
	sources := make(map[string]string)
	counts := make(map[string]int)
	instruments := make(map[string][]trade)
	for _, name := range []string{"underlying", "option"} {
		path := filepath.Join("data", "raw", "samples", "sample_"+name+"_ticks.json")
		trades, hash, err := loadTrades(path)
		if err != nil {
			return err
		}
		sources[filepath.ToSlash(path)] = hash
		counts[name] = len(trades)
		instruments[name] = trades
	}
	samples := []sampleCase{
		{"R1-01", "10:48:58", "10:58:50", "fresh_opposite"},
		{"R1-02", "10:50:00", "11:00:00", "fresh_opposite"},
		{"R1-03", "09:40:00", "09:50:00", "stale_no_trade"},
		{"R1-04", "12:00:00", "12:10:00", "fresh_flat"},
	}
	cases := make([]map[string]any, 0, len(samples))
	for _, sample := range samples {
		result, err := analyze(sample, instruments["underlying"], instruments["option"])
		if err != nil {
			return err
		}
		cases = append(cases, result)
	}
	report := map[string]any{
		"rule": map[string]any{
			"version": "r1-exploratory-v1", "min_underlying_return_pct": minUnderlyingReturn,
			"flat_option_return_pct": flatOptionReturn, "max_price_age_seconds": maxPriceAge,
		},
		"underlying":    map[string]string{"symbol": "اهرم", "ins_code": "17914401175772326"},
		"option":        map[string]string{"symbol": "ضهرم1033", "ins_code": "19693832241143005"},
		"source_sha256": sources, "source_trade_counts": counts, "cases": cases,
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(report)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
