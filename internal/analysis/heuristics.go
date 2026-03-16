package analysis

import (
	"sherlock/internal/btc"
)

// HeuristicResult holds the outcome of one heuristic on one transaction.
type HeuristicResult struct {
	Detected           bool   `json:"detected"`
	LikelyChangeIndex  *int   `json:"likely_change_index,omitempty"`
	Method             string `json:"method,omitempty"`
	Confidence         string `json:"confidence,omitempty"`
}

// TxInputData is the raw data for one input included in the JSON output.
type TxInputData struct {
	Type     string `json:"type"`      // script type of the prevout
	ValueSat int64  `json:"value_sat"` // satoshis; -1 if unknown
}

// TxOutputData is the raw data for one output included in the JSON output.
type TxOutputData struct {
	Index    int    `json:"index"`
	ValueSat int64  `json:"value_sat"`
	Type     string `json:"type"`
}

// TxAnalysis is the full analysis result for one transaction.
type TxAnalysis struct {
	TxID           string                      `json:"txid"`
	Heuristics     map[string]*HeuristicResult `json:"heuristics"`
	Classification string                      `json:"classification"`
	InputCount     int                         `json:"input_count"`
	OutputCount    int                         `json:"output_count"`
	VSize          int                         `json:"vsize"`
	FeeRate        *float64                    `json:"fee_rate"`  // nil when unknown
	FeeSat         int64                       `json:"fee_sat"`   // satoshis; -1 if unknown
	IsCoinbase     bool                        `json:"is_coinbase"`
	IsSegWit       bool                        `json:"is_segwit"`
	Inputs         []*TxInputData              `json:"inputs"`
	Outputs        []*TxOutputData             `json:"outputs"`
}

// BlockAnalysis holds per-block analysis results.
type BlockAnalysis struct {
	FlaggedCount       int
	FeeRates           []float64
	ScriptDist         map[string]int
	Transactions       []*TxAnalysis
	HeuristicsApplied  []string
}

var allHeuristics = []string{
	"cioh",
	"change_detection",
	"address_reuse",
	"coinjoin",
	"consolidation",
	"self_transfer",
	"round_number_payment",
}

// AnalyzeBlocks runs all heuristics on every transaction in every block.
// globalAddrs tracks address reuse across all blocks analyzed so far.
func AnalyzeBlocks(blocks []*btc.Block) []*BlockAnalysis {
	globalAddrs := make(map[string]int)
	results := make([]*BlockAnalysis, len(blocks))
	for i, blk := range blocks {
		results[i] = analyzeBlock(blk, globalAddrs)
	}
	return results
}

func analyzeBlock(blk *btc.Block, globalAddrs map[string]int) *BlockAnalysis {
	result := &BlockAnalysis{
		ScriptDist:        make(map[string]int),
		HeuristicsApplied: allHeuristics,
	}

	txAnalyses := make([]*TxAnalysis, 0, len(blk.Transactions))

	for _, tx := range blk.Transactions {
		// Accumulate script type distribution
		for _, out := range tx.Outputs {
			result.ScriptDist[out.ScriptType]++
		}

		txa := analyzeTx(tx, globalAddrs)
		txAnalyses = append(txAnalyses, txa)

		if isFlagged(txa) {
			result.FlaggedCount++
		}

		// Collect fee rates for non-coinbase txs
		if !tx.IsCoinbase && tx.FeeRate >= 0 {
			result.FeeRates = append(result.FeeRates, tx.FeeRate)
		}

		// Update global address index (for reuse detection)
		for _, out := range tx.Outputs {
			if out.Addr != "" {
				globalAddrs[out.Addr]++
			}
		}
	}

	result.Transactions = txAnalyses
	return result
}

func analyzeTx(tx *btc.Transaction, globalAddrs map[string]int) *TxAnalysis {
	h := make(map[string]*HeuristicResult, len(allHeuristics))
	for _, id := range allHeuristics {
		h[id] = &HeuristicResult{Detected: false}
	}

	if tx.IsCoinbase {
		outs := make([]*TxOutputData, len(tx.Outputs))
		for i, o := range tx.Outputs {
			outs[i] = &TxOutputData{Index: i, ValueSat: o.Value, Type: o.ScriptType}
		}
		return &TxAnalysis{
			TxID:           tx.TxIDHex(),
			Heuristics:     h,
			Classification: "unknown",
			InputCount:     len(tx.Inputs),
			OutputCount:    len(tx.Outputs),
			VSize:          tx.VSize,
			FeeSat:         -1,
			IsCoinbase:     true,
			IsSegWit:       tx.IsSegWit,
			Inputs:         nil,
			Outputs:        outs,
		}
	}

	nonOP := nonOpReturnOutputs(tx)
	nIn := len(tx.Inputs)

	// --- CIOH ---
	if nIn > 1 {
		h["cioh"].Detected = true
	}

	// --- Change detection ---
	if nIn >= 1 && len(nonOP) == 2 {
		cd := detectChange(tx, nonOP)
		h["change_detection"] = cd
	}

	// --- Address reuse ---
	for _, out := range tx.Outputs {
		if out.Addr != "" && globalAddrs[out.Addr] > 0 {
			h["address_reuse"].Detected = true
			break
		}
	}

	// --- CoinJoin ---
	if nIn >= 5 && detectCoinJoin(tx) {
		h["coinjoin"].Detected = true
	}

	// --- Consolidation ---
	if nIn >= 5 && len(nonOP) <= 2 {
		h["consolidation"].Detected = true
	}

	// --- Self-transfer ---
	if nIn == 1 && len(tx.Outputs) == 1 {
		inType := tx.Inputs[0].PrevOutType
		outType := tx.Outputs[0].ScriptType
		if inType == outType && inType != "unknown" {
			h["self_transfer"].Detected = true
		} else if inType == "unknown" || outType == "unknown" {
			// Even without type certainty, 1-in-1-out is often a self-transfer
			h["self_transfer"].Detected = true
		}
	}

	// --- Round number payment ---
	for _, out := range nonOP {
		if isRound(out.Value) {
			h["round_number_payment"].Detected = true
			break
		}
	}

	var feeRate *float64
	if tx.FeeRate >= 0 {
		fr := tx.FeeRate
		feeRate = &fr
	}

	ins := make([]*TxInputData, len(tx.Inputs))
	for i, inp := range tx.Inputs {
		ins[i] = &TxInputData{Type: inp.PrevOutType, ValueSat: inp.PrevOutValue}
	}
	outs := make([]*TxOutputData, len(tx.Outputs))
	for i, o := range tx.Outputs {
		outs[i] = &TxOutputData{Index: i, ValueSat: o.Value, Type: o.ScriptType}
	}

	return &TxAnalysis{
		TxID:           tx.TxIDHex(),
		Heuristics:     h,
		Classification: classify(tx, h),
		InputCount:     len(tx.Inputs),
		OutputCount:    len(tx.Outputs),
		VSize:          tx.VSize,
		FeeRate:        feeRate,
		FeeSat:         tx.Fee,
		IsCoinbase:     false,
		IsSegWit:       tx.IsSegWit,
		Inputs:         ins,
		Outputs:        outs,
	}
}

func detectChange(tx *btc.Transaction, nonOP []*btc.TxOutput) *HeuristicResult {
	// Gather dominant input type
	inTypeCounts := make(map[string]int)
	for _, inp := range tx.Inputs {
		if inp.PrevOutType != "unknown" && inp.PrevOutType != "" {
			inTypeCounts[inp.PrevOutType]++
		}
	}
	dominantIn := ""
	maxCount := 0
	for t, c := range inTypeCounts {
		if c > maxCount {
			maxCount = c
			dominantIn = t
		}
	}

	o0type := nonOP[0].ScriptType
	o1type := nonOP[1].ScriptType

	// Method 1: type mismatch — one matches input type
	if dominantIn != "" && o0type != o1type {
		idx := -1
		if o0type == dominantIn {
			idx = 0
		} else if o1type == dominantIn {
			idx = 1
		}
		if idx >= 0 {
			return &HeuristicResult{
				Detected:          true,
				LikelyChangeIndex: &idx,
				Method:            "script_type_match",
				Confidence:        "high",
			}
		}
	}

	// Method 2: round-number — round output is payment, non-round is change
	r0 := isRound(nonOP[0].Value)
	r1 := isRound(nonOP[1].Value)
	if r0 != r1 {
		changeIdx := 1
		if r1 {
			changeIdx = 0 // output 1 is the round payment → output 0 is change
		}
		confidence := "medium"
		if dominantIn != "" {
			confidence = "medium"
		}
		return &HeuristicResult{
			Detected:          true,
			LikelyChangeIndex: &changeIdx,
			Method:            "round_number",
			Confidence:        confidence,
		}
	}

	// Method 3: value ordering — higher output is more likely change
	// (weak signal, low confidence)
	if nonOP[0].Value != nonOP[1].Value {
		changeIdx := 0
		if nonOP[1].Value > nonOP[0].Value {
			changeIdx = 1
		}
		return &HeuristicResult{
			Detected:          true,
			LikelyChangeIndex: &changeIdx,
			Method:            "value_ordering",
			Confidence:        "low",
		}
	}

	return &HeuristicResult{Detected: false}
}

func detectCoinJoin(tx *btc.Transaction) bool {
	// Count equal-value non-dust outputs (>10000 sat)
	valueCounts := make(map[int64]int)
	for _, out := range tx.Outputs {
		if out.ScriptType != "op_return" && out.Value > 10000 {
			valueCounts[out.Value]++
		}
	}
	for _, count := range valueCounts {
		if count >= 3 {
			return true
		}
	}
	return false
}

func classify(tx *btc.Transaction, h map[string]*HeuristicResult) string {
	if h["coinjoin"].Detected {
		return "coinjoin"
	}
	if h["consolidation"].Detected {
		return "consolidation"
	}
	if h["self_transfer"].Detected {
		return "self_transfer"
	}
	nOut := len(tx.Outputs)
	nIn := len(tx.Inputs)
	if nOut >= 5 {
		return "batch_payment"
	}
	if nIn >= 1 && nOut >= 1 {
		return "simple_payment"
	}
	return "unknown"
}

func isFlagged(txa *TxAnalysis) bool {
	for _, r := range txa.Heuristics {
		if r.Detected {
			return true
		}
	}
	return false
}

func nonOpReturnOutputs(tx *btc.Transaction) []*btc.TxOutput {
	out := make([]*btc.TxOutput, 0, len(tx.Outputs))
	for _, o := range tx.Outputs {
		if o.ScriptType != "op_return" {
			out = append(out, o)
		}
	}
	return out
}

// isRound returns true if value is a "round" BTC amount:
// divisible by 100,000 sat (0.001 BTC) and at least 100,000 sat.
func isRound(satoshis int64) bool {
	if satoshis <= 0 {
		return false
	}
	return satoshis >= 100_000 && satoshis%100_000 == 0
}
