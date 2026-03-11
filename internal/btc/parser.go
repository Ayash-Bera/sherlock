package btc

import (
	"fmt"
	"os"
)

const MainnetMagic uint32 = 0xD9B4BEF9

// ParseBlkFile reads a blk*.dat file and returns all blocks found in it.
// xorPath is the path to xor.dat (key is typically all-zeros → no-op).
func ParseBlkFile(blkPath, xorPath string) ([]*Block, error) {
	data, err := readXORFile(blkPath, xorPath)
	if err != nil {
		return nil, fmt.Errorf("ParseBlkFile: %w", err)
	}

	var blocks []*Block
	r := NewReader(data)

	for r.Remaining() >= 8 {
		magic, err := r.ReadUint32LE()
		if err != nil {
			break
		}
		if magic != MainnetMagic {
			break // trailing zeros or end of file
		}

		blockSize, err := r.ReadUint32LE()
		if err != nil {
			return blocks, fmt.Errorf("ParseBlkFile: reading block size: %w", err)
		}
		if int(blockSize) > r.Remaining() {
			break
		}

		blockStart := r.Offset()
		block, err := parseBlock(r)
		if err != nil {
			// skip malformed block, advance to next
			r.SeekTo(blockStart + int(blockSize))
			continue
		}
		blocks = append(blocks, block)
		// Seek to blockStart+blockSize in case we didn't consume exactly that many bytes
		r.SeekTo(blockStart + int(blockSize))
	}

	return blocks, nil
}

func parseBlock(r *Reader) (*Block, error) {
	headerStart := r.Offset()

	version, err := r.ReadInt32LE()
	if err != nil {
		return nil, err
	}

	prevHashBytes, err := r.ReadBytes(32)
	if err != nil {
		return nil, err
	}
	var prevHash [32]byte
	copy(prevHash[:], prevHashBytes)

	merkleBytes, err := r.ReadBytes(32)
	if err != nil {
		return nil, err
	}
	var merkleRoot [32]byte
	copy(merkleRoot[:], merkleBytes)

	timestamp, err := r.ReadUint32LE()
	if err != nil {
		return nil, err
	}
	bits, err := r.ReadUint32LE()
	if err != nil {
		return nil, err
	}
	nonce, err := r.ReadUint32LE()
	if err != nil {
		return nil, err
	}

	// Compute block hash from the 80-byte header
	headerEnd := r.Offset()
	if headerEnd-headerStart != 80 {
		return nil, fmt.Errorf("parseBlock: header not 80 bytes")
	}
	blockHash := SHA256d(r.data[headerStart:headerEnd])

	txCount, err := r.ReadCompactSize()
	if err != nil {
		return nil, err
	}

	txs := make([]*Transaction, 0, txCount)
	for i := uint64(0); i < txCount; i++ {
		tx, err := parseTransaction(r)
		if err != nil {
			return nil, fmt.Errorf("parseBlock: tx %d: %w", i, err)
		}
		txs = append(txs, tx)
	}

	// Extract block height from coinbase BIP34
	height := int32(-1)
	if len(txs) > 0 {
		txs[0].IsCoinbase = true
		if len(txs[0].Inputs) > 0 {
			height = ExtractBlockHeight(txs[0].Inputs[0].ScriptSig)
		}
	}

	return &Block{
		Hash:         blockHash,
		Height:       height,
		Version:      version,
		PrevHash:     prevHash,
		MerkleRoot:   merkleRoot,
		Timestamp:    timestamp,
		Bits:         bits,
		Nonce:        nonce,
		Transactions: txs,
	}, nil
}

func parseTransaction(r *Reader) (*Transaction, error) {
	txStart := r.Offset()

	version, err := r.ReadInt32LE()
	if err != nil {
		return nil, err
	}

	// Detect SegWit: marker=0x00, flag=0x01
	isSegWit := false
	b0, err := r.PeekByte()
	if err != nil {
		return nil, err
	}
	if b0 == 0x00 {
		// peek second byte
		if r.offset+1 < len(r.data) && r.data[r.offset+1] == 0x01 {
			isSegWit = true
			r.offset += 2 // consume marker and flag
		}
	}

	inputsStart := r.Offset()

	// Parse inputs
	inputCount, err := r.ReadCompactSize()
	if err != nil {
		return nil, err
	}
	inputs := make([]*TxInput, 0, inputCount)
	isCoinbase := false
	for i := uint64(0); i < inputCount; i++ {
		inp, err := parseInput(r)
		if err != nil {
			return nil, fmt.Errorf("input %d: %w", i, err)
		}
		if i == 0 && inp.PrevVout == 0xFFFFFFFF {
			// check if prev txid is all-zero
			allZero := true
			for _, b := range inp.PrevTxID {
				if b != 0 {
					allZero = false
					break
				}
			}
			if allZero {
				isCoinbase = true
			}
		}
		inputs = append(inputs, inp)
	}

	// Parse outputs
	outputCount, err := r.ReadCompactSize()
	if err != nil {
		return nil, err
	}
	outputs := make([]*TxOutput, 0, outputCount)
	for i := uint64(0); i < outputCount; i++ {
		out, err := parseOutput(r)
		if err != nil {
			return nil, fmt.Errorf("output %d: %w", i, err)
		}
		outputs = append(outputs, out)
	}

	witnessStart := r.Offset()

	// Parse witness data (one stack per input)
	if isSegWit {
		for _, inp := range inputs {
			stackCount, err := r.ReadCompactSize()
			if err != nil {
				return nil, err
			}
			inp.Witness = make([][]byte, 0, stackCount)
			for j := uint64(0); j < stackCount; j++ {
				itemLen, err := r.ReadCompactSize()
				if err != nil {
					return nil, err
				}
				item, err := r.ReadBytes(int(itemLen))
				if err != nil {
					return nil, err
				}
				inp.Witness = append(inp.Witness, item)
			}
			if !isCoinbase {
				inp.PrevOutType = InferInputType(inp.ScriptSig, inp.Witness)
			}
		}
	} else {
		if !isCoinbase {
			for _, inp := range inputs {
				inp.PrevOutType = InferInputType(inp.ScriptSig, nil)
			}
		}
	}

	locktime, err := r.ReadUint32LE()
	if err != nil {
		return nil, err
	}

	txEnd := r.Offset()

	// Compute txid (non-witness serialization)
	var txid [32]byte
	if isSegWit {
		// non-witness: version(4) + inputs+outputs(inputsStart..witnessStart) + locktime(4)
		nonWitness := make([]byte, 0, 4+(witnessStart-inputsStart)+4)
		nonWitness = append(nonWitness, r.data[txStart:txStart+4]...)         // version
		nonWitness = append(nonWitness, r.data[inputsStart:witnessStart]...)  // inputs+outputs
		nonWitness = append(nonWitness, r.data[txEnd-4:txEnd]...)             // locktime
		txid = SHA256d(nonWitness)
	} else {
		txid = SHA256d(r.data[txStart:txEnd])
	}

	// Compute vsize
	rawSize := txEnd - txStart
	vsize := rawSize
	if isSegWit {
		// base = non-witness bytes (version + inputs + outputs + locktime)
		// witness bytes = 2 (marker+flag) + all witness data
		baseSize := 4 + (witnessStart-inputsStart) + 4
		witnessBytes := 2 + (txEnd-4 - witnessStart) // 2 for marker+flag
		weight := baseSize*4 + witnessBytes
		vsize = (weight + 3) / 4
	}

	// Default fee to -1 (filled in by undo parser)
	for _, inp := range inputs {
		inp.PrevOutValue = -1
	}

	return &Transaction{
		TxID:       txid,
		Version:    version,
		Inputs:     inputs,
		Outputs:    outputs,
		LockTime:   locktime,
		IsCoinbase: isCoinbase,
		IsSegWit:   isSegWit,
		VSize:      vsize,
		RawSize:    rawSize,
		Fee:        -1,
		FeeRate:    -1,
	}, nil
}

func parseInput(r *Reader) (*TxInput, error) {
	prevTxIDBytes, err := r.ReadBytes(32)
	if err != nil {
		return nil, err
	}
	var prevTxID [32]byte
	copy(prevTxID[:], prevTxIDBytes)

	prevVout, err := r.ReadUint32LE()
	if err != nil {
		return nil, err
	}

	ssLen, err := r.ReadCompactSize()
	if err != nil {
		return nil, err
	}
	scriptSig, err := r.ReadBytes(int(ssLen))
	if err != nil {
		return nil, err
	}
	// Copy scriptSig so we own the memory
	ss := make([]byte, len(scriptSig))
	copy(ss, scriptSig)

	sequence, err := r.ReadUint32LE()
	if err != nil {
		return nil, err
	}

	return &TxInput{
		PrevTxID:  prevTxID,
		PrevVout:  prevVout,
		ScriptSig: ss,
		Sequence:  sequence,
	}, nil
}

func parseOutput(r *Reader) (*TxOutput, error) {
	value, err := r.ReadInt64LE()
	if err != nil {
		return nil, err
	}

	scriptLen, err := r.ReadCompactSize()
	if err != nil {
		return nil, err
	}
	scriptRaw, err := r.ReadBytes(int(scriptLen))
	if err != nil {
		return nil, err
	}
	script := make([]byte, len(scriptRaw))
	copy(script, scriptRaw)

	stype, addr := ClassifyScript(script)
	return &TxOutput{
		Value:      value,
		Script:     script,
		ScriptType: stype,
		Addr:       addr,
	}, nil
}

// readXORFile reads a file and XOR-decodes it with the key from xorPath.
// If the key is all zeros (the common case), no copying is needed.
func readXORFile(filePath, xorPath string) ([]byte, error) {
	key, err := os.ReadFile(xorPath)
	if err != nil {
		return nil, fmt.Errorf("read xor key: %w", err)
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filePath, err)
	}

	// Check if key is all zeros
	allZero := true
	for _, b := range key {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero || len(key) == 0 {
		return raw, nil
	}

	// XOR decode
	out := make([]byte, len(raw))
	klen := len(key)
	for i, b := range raw {
		out[i] = b ^ key[i%klen]
	}
	return out, nil
}
