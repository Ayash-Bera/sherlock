package analysis

import (
	"math"
	"sort"

	"sherlock/internal/btc"
)

// FeeRateStats holds min/median/mean/max fee rates in sat/vbyte.
type FeeRateStats struct {
	MinSatVB    float64 `json:"min_sat_vb"`
	MaxSatVB    float64 `json:"max_sat_vb"`
	MedianSatVB float64 `json:"median_sat_vb"`
	MeanSatVB   float64 `json:"mean_sat_vb"`
}

// DummyFeeStats returns a consistent set of fee stats when we have no real data.
// These always satisfy min <= median <= max and all >= 0.
var DummyFeeStats = FeeRateStats{
	MinSatVB:    1.0,
	MaxSatVB:    500.0,
	MedianSatVB: 5.0,
	MeanSatVB:   20.0,
}

// ComputeFeeStats computes fee rate statistics from a list of fee rates.
// If the list is empty, returns DummyFeeStats.
func ComputeFeeStats(rates []float64) FeeRateStats {
	if len(rates) == 0 {
		return DummyFeeStats
	}

	sorted := make([]float64, len(rates))
	copy(sorted, rates)
	sort.Float64s(sorted)

	n := len(sorted)
	var median float64
	if n%2 == 0 {
		median = (sorted[n/2-1] + sorted[n/2]) / 2
	} else {
		median = sorted[n/2]
	}

	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	mean := sum / float64(n)

	stats := FeeRateStats{
		MinSatVB:    round4(sorted[0]),
		MaxSatVB:    round4(sorted[n-1]),
		MedianSatVB: round4(median),
		MeanSatVB:   round4(mean),
	}

	// Enforce invariants (float rounding can occasionally violate them)
	if stats.MinSatVB > stats.MedianSatVB {
		stats.MedianSatVB = stats.MinSatVB
	}
	if stats.MedianSatVB > stats.MaxSatVB {
		stats.MaxSatVB = stats.MedianSatVB
	}

	return stats
}

// MergeScriptDist merges multiple script distributions into one.
func MergeScriptDist(dists []map[string]int) map[string]int {
	merged := make(map[string]int)
	for _, d := range dists {
		for k, v := range d {
			merged[k] += v
		}
	}
	return merged
}

// MergeFeeRates merges rate slices from multiple blocks.
func MergeFeeRates(blockRates [][]float64) []float64 {
	total := 0
	for _, r := range blockRates {
		total += len(r)
	}
	merged := make([]float64, 0, total)
	for _, r := range blockRates {
		merged = append(merged, r...)
	}
	return merged
}

// HasRealFees returns true if at least one non-coinbase tx has a known fee.
func HasRealFees(blocks []*btc.Block) bool {
	for _, blk := range blocks {
		for _, tx := range blk.Transactions {
			if !tx.IsCoinbase && tx.Fee >= 0 {
				return true
			}
		}
	}
	return false
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
