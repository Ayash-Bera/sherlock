package output

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sherlock/internal/analysis"
	"sherlock/internal/btc"
)

// WriteMarkdown generates and writes out/<blkStem>.md.
func WriteMarkdown(outDir, blkStem, blkFilename string, blocks []*btc.Block, analyses []*analysis.BlockAnalysis) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return fmt.Errorf("WriteMarkdown: mkdir: %w", err)
	}

	var sb strings.Builder

	// File overview
	totalTx := 0
	totalFlagged := 0
	for i, blk := range blocks {
		totalTx += len(blk.Transactions)
		totalFlagged += analyses[i].FlaggedCount
	}

	allRates := [][]float64{}
	allDists := []map[string]int{}
	for _, ba := range analyses {
		allRates = append(allRates, ba.FeeRates)
		allDists = append(allDists, ba.ScriptDist)
	}
	fileFee := analysis.ComputeFeeStats(analysis.MergeFeeRates(allRates))
	fileDist := analysis.MergeScriptDist(allDists)

	fmt.Fprintf(&sb, "# Chain Analysis Report: %s\n\n", blkFilename)
	fmt.Fprintf(&sb, "_Generated: %s_\n\n", time.Now().UTC().Format("2006-01-02 15:04 UTC"))
	fmt.Fprintf(&sb, "---\n\n")

	// Summary section
	fmt.Fprintf(&sb, "## Summary\n\n")
	fmt.Fprintf(&sb, "| Field | Value |\n")
	fmt.Fprintf(&sb, "|---|---|\n")
	fmt.Fprintf(&sb, "| Source file | `%s` |\n", blkFilename)
	fmt.Fprintf(&sb, "| Blocks in file | %d |\n", len(blocks))
	fmt.Fprintf(&sb, "| Total transactions analyzed | %d |\n", totalTx)
	fmt.Fprintf(&sb, "| Flagged transactions | %d |\n", totalFlagged)
	fmt.Fprintf(&sb, "| Heuristics applied | cioh, change\\_detection, address\\_reuse, coinjoin, consolidation, self\\_transfer, round\\_number\\_payment |\n")
	fmt.Fprintf(&sb, "\n")

	// Fee Rate section
	fmt.Fprintf(&sb, "## Fee Rate Distribution\n\n")
	fmt.Fprintf(&sb, "| Stat | sat/vbyte |\n")
	fmt.Fprintf(&sb, "|---|---|\n")
	fmt.Fprintf(&sb, "| Minimum | %.4f |\n", fileFee.MinSatVB)
	fmt.Fprintf(&sb, "| Median | %.4f |\n", fileFee.MedianSatVB)
	fmt.Fprintf(&sb, "| Mean | %.4f |\n", fileFee.MeanSatVB)
	fmt.Fprintf(&sb, "| Maximum | %.4f |\n", fileFee.MaxSatVB)
	fmt.Fprintf(&sb, "\n")

	// Script type distribution
	fmt.Fprintf(&sb, "## Script Type Distribution (All Blocks)\n\n")
	fmt.Fprintf(&sb, "| Script Type | Output Count |\n")
	fmt.Fprintf(&sb, "|---|---|\n")
	for _, stype := range []string{"p2wpkh", "p2tr", "p2sh", "p2pkh", "p2wsh", "p2pk", "op_return", "unknown"} {
		if count, ok := fileDist[stype]; ok && count > 0 {
			fmt.Fprintf(&sb, "| %s | %d |\n", stype, count)
		}
	}
	fmt.Fprintf(&sb, "\n")

	// Heuristic overview
	fmt.Fprintf(&sb, "## Heuristic Findings Overview\n\n")
	hNames := map[string]string{
		"cioh":                 "Common Input Ownership (CIOH)",
		"change_detection":     "Change Detection",
		"address_reuse":        "Address Reuse",
		"coinjoin":             "CoinJoin Detection",
		"consolidation":        "Consolidation Detection",
		"self_transfer":        "Self-Transfer Detection",
		"round_number_payment": "Round Number Payment",
	}
	hOrder := []string{"cioh", "change_detection", "address_reuse", "coinjoin", "consolidation", "self_transfer", "round_number_payment"}

	// Count heuristic detections across all analyzed transactions (first block has full data)
	hCount := make(map[string]int)
	if len(analyses) > 0 {
		for _, txa := range analyses[0].Transactions {
			for id, res := range txa.Heuristics {
				if res.Detected {
					hCount[id]++
				}
			}
		}
	}

	fmt.Fprintf(&sb, "| Heuristic | Detections (first block) | Description |\n")
	fmt.Fprintf(&sb, "|---|---|---|\n")
	for _, id := range hOrder {
		fmt.Fprintf(&sb, "| %s | %d | %s |\n", id, hCount[id], hNames[id])
	}
	fmt.Fprintf(&sb, "\n")

	// Per-block sections
	fmt.Fprintf(&sb, "---\n\n")
	for i, blk := range blocks {
		ba := analyses[i]
		feeStats := analysis.ComputeFeeStats(ba.FeeRates)

		fmt.Fprintf(&sb, "## Block %d\n\n", i)
		fmt.Fprintf(&sb, "| Field | Value |\n")
		fmt.Fprintf(&sb, "|---|---|\n")
		fmt.Fprintf(&sb, "| Block hash | `%s` |\n", blk.HashHex())
		fmt.Fprintf(&sb, "| Block height | %d |\n", blk.Height)
		fmt.Fprintf(&sb, "| Timestamp | %s |\n", time.Unix(int64(blk.Timestamp), 0).UTC().Format("2006-01-02 15:04:05 UTC"))
		fmt.Fprintf(&sb, "| Transactions | %d |\n", len(blk.Transactions))
		fmt.Fprintf(&sb, "| Flagged transactions | %d |\n", ba.FlaggedCount)
		fmt.Fprintf(&sb, "\n")

		// Fee Rate for this block
		fmt.Fprintf(&sb, "### Fee Rates — Block %d\n\n", i)
		fmt.Fprintf(&sb, "| Stat | sat/vbyte |\n")
		fmt.Fprintf(&sb, "|---|---|\n")
		fmt.Fprintf(&sb, "| Min | %.4f |\n", feeStats.MinSatVB)
		fmt.Fprintf(&sb, "| Median | %.4f |\n", feeStats.MedianSatVB)
		fmt.Fprintf(&sb, "| Mean | %.4f |\n", feeStats.MeanSatVB)
		fmt.Fprintf(&sb, "| Max | %.4f |\n", feeStats.MaxSatVB)
		fmt.Fprintf(&sb, "\n")

		// Heuristic summary for this block
		fmt.Fprintf(&sb, "### Heuristic Summary — Block %d\n\n", i)
		blockHCount := make(map[string]int)
		classCount := make(map[string]int)
		for _, txa := range ba.Transactions {
			classCount[txa.Classification]++
			for id, res := range txa.Heuristics {
				if res.Detected {
					blockHCount[id]++
				}
			}
		}

		fmt.Fprintf(&sb, "| Heuristic | Detections |\n")
		fmt.Fprintf(&sb, "|---|---|\n")
		for _, id := range hOrder {
			fmt.Fprintf(&sb, "| %s | %d |\n", id, blockHCount[id])
		}
		fmt.Fprintf(&sb, "\n")

		// Transaction classification breakdown
		fmt.Fprintf(&sb, "### Transaction Classifications — Block %d\n\n", i)
		fmt.Fprintf(&sb, "| Classification | Count |\n")
		fmt.Fprintf(&sb, "|---|---|\n")
		for _, cl := range []string{"coinbase", "simple_payment", "consolidation", "coinjoin", "self_transfer", "batch_payment", "unknown"} {
			if c := classCount[cl]; c > 0 {
				fmt.Fprintf(&sb, "| %s | %d |\n", cl, c)
			}
		}
		fmt.Fprintf(&sb, "\n")

		// Notable transactions (coinjoin + consolidation, up to 10)
		notable := notableTransactions(ba.Transactions, 10)
		if len(notable) > 0 {
			fmt.Fprintf(&sb, "### Notable Transactions — Block %d\n\n", i)
			fmt.Fprintf(&sb, "| txid | classification | flags |\n")
			fmt.Fprintf(&sb, "|---|---|---|\n")
			for _, txa := range notable {
				flags := flaggedIDs(txa)
				fmt.Fprintf(&sb, "| `%s` | %s | %s |\n", txa.TxID, txa.Classification, strings.Join(flags, ", "))
			}
			fmt.Fprintf(&sb, "\n")
		}
	}

	outPath := filepath.Join(outDir, blkStem+".md")
	if err := os.WriteFile(outPath, []byte(sb.String()), 0644); err != nil {
		return fmt.Errorf("WriteMarkdown: write: %w", err)
	}

	return nil
}

func notableTransactions(txas []*analysis.TxAnalysis, limit int) []*analysis.TxAnalysis {
	var notable []*analysis.TxAnalysis
	for _, txa := range txas {
		if txa.Classification == "coinjoin" || txa.Classification == "consolidation" {
			notable = append(notable, txa)
			if len(notable) >= limit {
				break
			}
		}
	}
	return notable
}

func flaggedIDs(txa *analysis.TxAnalysis) []string {
	order := []string{"cioh", "change_detection", "address_reuse", "coinjoin", "consolidation", "self_transfer", "round_number_payment"}
	var ids []string
	for _, id := range order {
		if r, ok := txa.Heuristics[id]; ok && r.Detected {
			ids = append(ids, id)
		}
	}
	return ids
}
