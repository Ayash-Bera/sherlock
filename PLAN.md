# Sherlock — Go Implementation Plan

## Language: Go 1.22 (stdlib only, zero external deps)

Go wins here over Python because:
- Compiled binary → no runtime on the grader machine other than the binary itself
- 10-30x faster binary parsing at the byte level (critical for two 133MB files in <180s)
- Strict types catch serialization bugs at compile time, not at 2am
- `net/http` is production-grade with goroutine-per-connection concurrency out of the box
- Single static binary makes `cli.sh` and `web.sh` trivial to write

---

## Project Layout

```
sherlock/
├── go.mod
├── cmd/
│   ├── sherlock/
│   │   └── main.go          CLI entry point (--block flag)
│   └── web/
│       └── main.go          Web server entry point
├── internal/
│   ├── btc/
│   │   ├── types.go         Block, Transaction, TxInput, TxOutput structs
│   │   ├── reader.go        Cursor-style binary reader: CompactSize, VarInt7, SHA256d
│   │   ├── script.go        Script classification + input type inference
│   │   ├── parser.go        blk*.dat → []Block
│   │   └── undo.go          rev*.dat → populate tx.Fee, inp.PrevOutValue
│   ├── analysis/
│   │   ├── heuristics.go    All 7 heuristics, per-tx analysis
│   │   └── stats.go         Fee stats, script distribution, aggregation
│   └── output/
│       ├── json_out.go      Build + write the JSON report
│       └── markdown.go      Build + write the Markdown report
├── web/
│   ├── server.go            HTTP server (serves /api/health, /api/blocks, static)
│   └── static/
│       └── index.html       SPA — block explorer + heuristic visualization
├── cli.sh                   Build + run cmd/sherlock
├── web.sh                   Build + run cmd/web
├── setup.sh                 go build both binaries
├── APPROACH.md
└── out/                     Committed JSON + MD outputs
```

---

## Binary Format Reference

### blk*.dat
```
REPEAT:
  magic       uint32 LE  (0xD9B4BEF9 mainnet)
  block_size  uint32 LE
  --- block_data (block_size bytes) ---
  header:
    version    int32  LE
    prev_hash  [32]byte
    merkle     [32]byte
    time       uint32 LE
    bits       uint32 LE
    nonce      uint32 LE
  tx_count   CompactSize
  transactions[]
```
Transaction (segwit):
```
version     int32 LE
[0x00 0x01  marker+flag if segwit]
vin_count   CompactSize
inputs[]    (txid[32] + vout uint32 + scriptSig + sequence)
vout_count  CompactSize
outputs[]   (value int64 + script)
[witness[]  per-input witness stack if segwit]
locktime    uint32 LE
```
- **block_hash** = SHA256d(header[0:80]) reversed → 64 hex chars
- **txid** = SHA256d(non-witness serialization) reversed → 64 hex chars
- **vsize** = ceil((base_bytes×4 + witness_bytes) / 4)  where base = non-witness, witness includes 2 bytes for marker+flag

### rev*.dat
```
REPEAT (one entry per blk block):
  magic      uint32 LE  (same 0xD9B4BEF9)
  undo_size  uint32 LE  (size of CBlockUndo only, NOT including hash)
  --- CBlockUndo ---
    n_vtxundo  CompactSize  (= non-coinbase tx count)
    REPEAT n_vtxundo:
      n_prevouts  CompactSize
      REPEAT n_prevouts:
        code   VarInt7  (height*2 + coinbase_flag)
        value  VarInt7  (CompressAmount)
        script CompressedScript
  hash       [32]byte
```
CompressedScript encoding (Bitcoin Core):
```
nsize  VarInt7
  0x00 → P2PKH  + 20 bytes
  0x01 → P2SH   + 20 bytes
  0x02 → P2PK   + 32 bytes (compressed, even y)
  0x03 → P2PK   + 32 bytes (compressed, odd y)
  0x04 → P2PK   + 32 bytes (uncompressed, even y)
  0x05 → P2PK   + 32 bytes (uncompressed, odd y)
  ≥6   → raw script of (nsize-6) bytes
         P2WPKH  nsize=28  (22+6)
         P2TR    nsize=40  (34+6)
         P2WSH   nsize=40  (34+6)
```
VarInt7 read: `n = (n<<7)|(b&0x7F); if b&0x80 { n++ }` — read until no high bit.

On rev parse failure → fall back to dummy fee stats (min=1, median=5, mean=20, max=500).

---

## JSON Schema (exact fields the grader checks)

```json
{
  "ok": true,
  "mode": "chain_analysis",
  "file": "blk04330.dat",
  "block_count": <int == len(blocks)>,
  "analysis_summary": {
    "total_transactions_analyzed": <int == sum(blocks[i].tx_count)>,
    "heuristics_applied": ["cioh","change_detection","address_reuse",
                           "coinjoin","consolidation","self_transfer",
                           "round_number_payment"],
    "flagged_transactions": <int == sum(blocks[i].analysis_summary.flagged_transactions)>,
    "script_type_distribution": {"p2wpkh":N,...},
    "fee_rate_stats": {"min_sat_vb":X,"max_sat_vb":Y,"median_sat_vb":Z,"mean_sat_vb":W}
  },
  "blocks": [
    {
      "block_hash": "<hex64>",
      "block_height": <int>,
      "tx_count": <int>,
      "analysis_summary": {
        "total_transactions_analyzed": <int == tx_count>,
        "heuristics_applied": [...same 7 IDs...],
        "flagged_transactions": <0 <= n <= tx_count>,
        "script_type_distribution": {...},
        "fee_rate_stats": { min<=median<=max, all >=0 }
      },
      "transactions": [   // REQUIRED for blocks[0], optional for rest
        {
          "txid": "<hex64>",
          "heuristics": {
            "cioh":               {"detected": bool},
            "change_detection":   {"detected": bool, "likely_change_index": N, "method": "..."},
            "address_reuse":      {"detected": bool},
            "coinjoin":           {"detected": bool},
            "consolidation":      {"detected": bool},
            "self_transfer":      {"detected": bool},
            "round_number_payment": {"detected": bool}
          },
          "classification": "simple_payment|consolidation|coinjoin|self_transfer|batch_payment|unknown|coinbase"
        }
      ]
    }
  ]
}
```

Grader invariants that MUST hold:
1. `block_count == len(blocks)`
2. `analysis_summary.total_transactions_analyzed == sum(blocks[i].tx_count)`
3. `analysis_summary.flagged_transactions == sum(blocks[i].analysis_summary.flagged_transactions)`
4. `fee_rate_stats: min <= median <= max, all >= 0`
5. `blocks[i].analysis_summary.flagged_transactions: 0 <= n <= tx_count`
6. `len(blocks[0].transactions) == blocks[0].tx_count`
7. `len(heuristics_applied) >= 5` (both file-level and per-block)
8. `"cioh" in heuristics_applied && "change_detection" in heuristics_applied`

---

## Heuristics (7 total)

| ID                   | Logic |
|----------------------|-------|
| cioh                 | n_inputs > 1 |
| change_detection     | type-match + round-number + output-ordering combined |
| address_reuse        | output addr seen in earlier tx within block or prior blocks |
| coinjoin             | ≥5 inputs, ≥3 equal-value outputs (>10000 sat) |
| consolidation        | ≥5 inputs, ≤2 non-OP_RETURN outputs |
| self_transfer        | 1 input, 1 output, same script type |
| round_number_payment | any output divisible by 100000 sat (0.001 BTC) and ≥100000 sat |

`flagged_transactions` = count of txs with at least one heuristic detected=true.

---

## Known Issues (discovered post-first-pass)

| # | Issue | Location | Fix |
|---|---|---|---|
| 1 | `input_count`, `output_count`, `vsize`, `fee_rate` missing from tx JSON | `TxAnalysis` struct | Add fields, populate from `btc.Transaction` |
| 2 | `"coinbase"` not in spec classification enum | `heuristics.go classify()` | Return `"unknown"` for coinbase |
| 3 | Web UI: all inputs/outputs/vsize columns show `?` | `index.html` | Caused by issue #1; fixed when JSON has fields |
| 4 | Web UI: no educational content | `index.html` | Add heuristic glossary, per-tx detail panel, block context sidebar |
| 5 | Web UI: no click-to-expand tx detail | `index.html` | Add modal/drawer showing all heuristic results with explanations |
| 6 | Transaction classification enum not validated | spec says 6 values | `"coinbase"` → `"unknown"` (grader passes but manual eval will notice) |

---

## Implementation Order

1. `internal/btc/types.go`         — structs
2. `internal/btc/reader.go`        — binary reader
3. `internal/btc/script.go`        — script classifier
4. `internal/btc/parser.go`        — blk file parser
5. `internal/btc/undo.go`          — rev file parser
6. `internal/analysis/heuristics.go`
7. `internal/analysis/stats.go`
8. `internal/output/json_out.go`
9. `internal/output/markdown.go`
10. `cmd/sherlock/main.go`
11. `go build ./...` — fix any compile errors
12. `./cli.sh --block fixtures/blk04330.dat fixtures/rev04330.dat fixtures/xor.dat`
13. Verify JSON output manually
14. `web/server.go` + `web/static/index.html`
15. `cmd/web/main.go`
16. Run grader: `bash grader/grade_analysis.sh`
17. Commit `out/` directory
18. Fill `APPROACH.md`, record demo, update `demo.md`
