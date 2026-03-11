package btc

// TxInput represents a single transaction input.
type TxInput struct {
	PrevTxID     [32]byte
	PrevVout     uint32
	ScriptSig    []byte
	Sequence     uint32
	Witness      [][]byte
	PrevOutType  string // inferred from scriptSig/witness or undo data
	PrevOutValue int64  // satoshis, -1 if unknown
}

// TxOutput represents a single transaction output.
type TxOutput struct {
	Value      int64
	Script     []byte
	ScriptType string
	Addr       string // scriptPubKey hash/program as hex, for address tracking
}

// Transaction represents a parsed Bitcoin transaction.
type Transaction struct {
	TxID       [32]byte
	Version    int32
	Inputs     []*TxInput
	Outputs    []*TxOutput
	LockTime   uint32
	IsCoinbase bool
	IsSegWit   bool
	VSize      int   // virtual size in vbytes (= weight/4 rounded up)
	RawSize    int   // total serialized size in bytes
	Fee        int64 // satoshis, -1 if unknown (no undo data)
	FeeRate    float64
}

// Block represents a parsed Bitcoin block.
type Block struct {
	Hash         [32]byte
	Height       int32
	Version      int32
	PrevHash     [32]byte
	MerkleRoot   [32]byte
	Timestamp    uint32
	Bits         uint32
	Nonce        uint32
	Transactions []*Transaction
}

// TxIDHex returns the txid as a 64-character lowercase hex string (display order).
func (tx *Transaction) TxIDHex() string {
	return reverseHex(tx.TxID[:])
}

// HashHex returns the block hash as a 64-character lowercase hex string (display order).
func (b *Block) HashHex() string {
	return reverseHex(b.Hash[:])
}

func reverseHex(b []byte) string {
	const hexChars = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		j := len(b) - 1 - i
		out[j*2] = hexChars[v>>4]
		out[j*2+1] = hexChars[v&0xf]
	}
	return string(out)
}
