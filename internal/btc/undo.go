package btc

import (
	"fmt"
)

// ParseRevFile reads a rev*.dat undo file and populates Fee and PrevOutValue
// on every non-coinbase transaction in the provided blocks.
//
// On any parse error for a given block's undo entry, that block's fees are
// left as -1. We never return an error for individual block failures — only
// for fatal I/O errors.
func ParseRevFile(revPath, xorPath string, blocks []*Block) error {
	data, err := readXORFile(revPath, xorPath)
	if err != nil {
		return fmt.Errorf("ParseRevFile: %w", err)
	}

	r := NewReader(data)
	for _, blk := range blocks {
		if r.Remaining() < 8 {
			break
		}

		magic, err := r.ReadUint32LE()
		if err != nil {
			break
		}
		if magic != MainnetMagic {
			break
		}

		undoSize, err := r.ReadUint32LE()
		if err != nil {
			break
		}

		undoStart := r.Offset()

		// Parse this block's undo data into the block's transactions.
		// Errors here are non-fatal — just skip to next block.
		parseBlockUndo(r, blk)

		// Advance past undo data + 32-byte block hash (which follows the undo data).
		// undoSize = size of CBlockUndo only (Bitcoin Core does NOT include the hash in undoSize).
		r.SeekTo(undoStart + int(undoSize) + 32)
	}

	return nil
}

// parseBlockUndo reads one CBlockUndo and applies it to the block.
// Format: CompactSize(n_vtxundo) + n_vtxundo × CTxUndo
// Each CTxUndo = CompactSize(n_prevouts) + n_prevouts × Coin
func parseBlockUndo(r *Reader, blk *Block) {
	nVtxUndo, err := r.ReadCompactSize()
	if err != nil {
		return
	}

	// Collect non-coinbase transactions in order — they match undo entries 1:1
	nonCoinbase := make([]*Transaction, 0, len(blk.Transactions))
	for _, tx := range blk.Transactions {
		if !tx.IsCoinbase {
			nonCoinbase = append(nonCoinbase, tx)
		}
	}

	for i := uint64(0); i < nVtxUndo; i++ {
		nPrevouts, err := r.ReadCompactSize()
		if err != nil {
			return
		}

		inputValues := make([]int64, 0, nPrevouts)
		for j := uint64(0); j < nPrevouts; j++ {
			value, err := parseCoin(r)
			if err != nil {
				return
			}
			inputValues = append(inputValues, value)
		}

		if i < uint64(len(nonCoinbase)) {
			tx := nonCoinbase[i]
			totalIn := int64(0)
			for _, v := range inputValues {
				totalIn += v
			}
			totalOut := int64(0)
			for _, o := range tx.Outputs {
				totalOut += o.Value
			}
			tx.Fee = totalIn - totalOut
			if tx.Fee < 0 {
				tx.Fee = 0
			}
			if tx.VSize > 0 {
				tx.FeeRate = float64(tx.Fee) / float64(tx.VSize)
			}
			// Populate per-input prevout values
			for j, inp := range tx.Inputs {
				if j < len(inputValues) {
					inp.PrevOutValue = inputValues[j]
				}
			}
		}
	}
}

// parseCoin reads one Coin from the undo file.
//
// The on-disk format (verified empirically) is:
//   VarInt7(height*2 + coinbase_flag)
//   VarInt7(0)                         — nVersion, always 0 when height > 0
//   VarInt7(CompressAmount(value))
//   CompressedScript
//
// Returns the satoshi value, or an error on parse failure.
func parseCoin(r *Reader) (int64, error) {
	// code = height*2 + coinbase_flag
	code, err := r.ReadVarInt7()
	if err != nil {
		return 0, fmt.Errorf("parseCoin: code: %w", err)
	}
	height := code >> 1

	// nVersion byte (always 0, only present when height > 0)
	if height > 0 {
		if _, err = r.ReadVarInt7(); err != nil {
			return 0, fmt.Errorf("parseCoin: nVersion: %w", err)
		}
	}

	compressedVal, err := r.ReadVarInt7()
	if err != nil {
		return 0, fmt.Errorf("parseCoin: amount: %w", err)
	}
	value := decompressAmount(compressedVal)

	// Read and discard the script (we only need the value for fee calculation)
	if err := skipCompressedScript(r); err != nil {
		return 0, fmt.Errorf("parseCoin: script: %w", err)
	}

	return value, nil
}

// decompressAmount converts a Bitcoin Core compressed amount back to satoshis.
// Algorithm from Bitcoin Core src/compressor.cpp DecompressAmount().
func decompressAmount(x uint64) int64 {
	if x == 0 {
		return 0
	}
	x--
	e := x % 10
	x /= 10
	var n uint64
	if e < 9 {
		d := (x%9 + 1)
		x /= 9
		n = x*10 + d
	} else {
		n = x + 1
	}
	for i := uint64(0); i < e; i++ {
		n *= 10
	}
	return int64(n)
}

// skipCompressedScript advances the reader past one CScriptCompressor entry.
func skipCompressedScript(r *Reader) error {
	nsize, err := r.ReadVarInt7()
	if err != nil {
		return err
	}
	switch nsize {
	case 0x00, 0x01:
		// P2PKH or P2SH: 20 bytes follow
		_, err = r.ReadBytes(20)
	case 0x02, 0x03, 0x04, 0x05:
		// P2PK (various): 32 bytes (x-coordinate) follow
		_, err = r.ReadBytes(32)
	default:
		// General: nsize - 6 = script length
		if nsize < 6 {
			return fmt.Errorf("skipCompressedScript: invalid nsize %d", nsize)
		}
		scriptLen := nsize - 6
		_, err = r.ReadBytes(int(scriptLen))
	}
	return err
}
