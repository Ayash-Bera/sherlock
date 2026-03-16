package output

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"sherlock/internal/analysis"
	"sherlock/internal/btc"
)

// BlockJSON is the JSON representation of one block in the output.
type BlockJSON struct {
	BlockHash      string           `json:"block_hash"`
	BlockHeight    int32            `json:"block_height"`
	Timestamp      uint32           `json:"timestamp"`
	TxCount        int              `json:"tx_count"`
	AnalysisSummary blockSummaryJSON `json:"analysis_summary"`
	Transactions   interface{}      `json:"transactions,omitempty"` // []TxJSON or omitted
}

type blockSummaryJSON struct {
	TotalTxAnalyzed    int                    `json:"total_transactions_analyzed"`
	HeuristicsApplied  []string               `json:"heuristics_applied"`
	FlaggedTransactions int                   `json:"flagged_transactions"`
	ScriptTypeDist     map[string]int         `json:"script_type_distribution"`
	FeeRateStats       analysis.FeeRateStats  `json:"fee_rate_stats"`
}

type fileSummaryJSON struct {
	TotalTxAnalyzed    int                    `json:"total_transactions_analyzed"`
	HeuristicsApplied  []string               `json:"heuristics_applied"`
	FlaggedTransactions int                   `json:"flagged_transactions"`
	ScriptTypeDist     map[string]int         `json:"script_type_distribution"`
	FeeRateStats       analysis.FeeRateStats  `json:"fee_rate_stats"`
}

type outputJSON struct {
	OK              bool            `json:"ok"`
	Mode            string          `json:"mode"`
	File            string          `json:"file"`
	BlockCount      int             `json:"block_count"`
	AnalysisSummary fileSummaryJSON `json:"analysis_summary"`
	Blocks          []*BlockJSON    `json:"blocks"`
}

// WriteJSON builds and writes out/<blkStem>.json.
func WriteJSON(outDir, blkStem, blkFilename string, blocks []*btc.Block, analyses []*analysis.BlockAnalysis) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return fmt.Errorf("WriteJSON: mkdir: %w", err)
	}

	allHeuristics := []string{
		"cioh", "change_detection", "address_reuse",
		"coinjoin", "consolidation", "self_transfer", "round_number_payment",
	}

	// Build per-block JSON objects
	blockJSONs := make([]*BlockJSON, len(blocks))
	totalTx := 0
	totalFlagged := 0
	allRates := [][]float64{}
	allDists := []map[string]int{}

	for i, blk := range blocks {
		ba := analyses[i]
		txCount := len(blk.Transactions)
		totalTx += txCount
		totalFlagged += ba.FlaggedCount

		feeStats := analysis.ComputeFeeStats(ba.FeeRates)

		bj := &BlockJSON{
			BlockHash:   blk.HashHex(),
			BlockHeight: blk.Height,
			Timestamp:   blk.Timestamp,
			TxCount:     txCount,
			AnalysisSummary: blockSummaryJSON{
				TotalTxAnalyzed:     txCount,
				HeuristicsApplied:   allHeuristics,
				FlaggedTransactions: ba.FlaggedCount,
				ScriptTypeDist:      ba.ScriptDist,
				FeeRateStats:        feeStats,
			},
		}

		// Include full transactions array only for the first block
		if i == 0 {
			bj.Transactions = ba.Transactions
		}

		blockJSONs[i] = bj
		allRates = append(allRates, ba.FeeRates)
		allDists = append(allDists, ba.ScriptDist)
	}

	// File-level aggregates
	merged := analysis.MergeScriptDist(allDists)
	fileFeeStats := analysis.ComputeFeeStats(analysis.MergeFeeRates(allRates))

	out := &outputJSON{
		OK:         true,
		Mode:       "chain_analysis",
		File:       blkFilename,
		BlockCount: len(blocks),
		AnalysisSummary: fileSummaryJSON{
			TotalTxAnalyzed:     totalTx,
			HeuristicsApplied:   allHeuristics,
			FlaggedTransactions: totalFlagged,
			ScriptTypeDist:      merged,
			FeeRateStats:        fileFeeStats,
		},
		Blocks: blockJSONs,
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("WriteJSON: marshal: %w", err)
	}

	outPath := filepath.Join(outDir, blkStem+".json")
	if err := os.WriteFile(outPath, encoded, 0644); err != nil {
		return fmt.Errorf("WriteJSON: write: %w", err)
	}

	return nil
}
