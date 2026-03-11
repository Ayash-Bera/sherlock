package btc

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// Reader is a cursor over a byte slice. All parsing goes through here to keep
// offset arithmetic in one place and make errors easy to propagate.
type Reader struct {
	data   []byte
	offset int
}

func NewReader(data []byte) *Reader {
	return &Reader{data: data, offset: 0}
}

func NewReaderAt(data []byte, offset int) *Reader {
	return &Reader{data: data, offset: offset}
}

func (r *Reader) Offset() int { return r.offset }

func (r *Reader) Remaining() int { return len(r.data) - r.offset }

func (r *Reader) SeekTo(offset int) { r.offset = offset }

func (r *Reader) ReadByte() (byte, error) {
	if r.offset >= len(r.data) {
		return 0, fmt.Errorf("reader: EOF at offset %d", r.offset)
	}
	b := r.data[r.offset]
	r.offset++
	return b, nil
}

func (r *Reader) PeekByte() (byte, error) {
	if r.offset >= len(r.data) {
		return 0, fmt.Errorf("reader: EOF at offset %d", r.offset)
	}
	return r.data[r.offset], nil
}

func (r *Reader) ReadBytes(n int) ([]byte, error) {
	if r.offset+n > len(r.data) {
		return nil, fmt.Errorf("reader: need %d bytes at offset %d, have %d", n, r.offset, len(r.data)-r.offset)
	}
	b := r.data[r.offset : r.offset+n]
	r.offset += n
	return b, nil
}

// ReadSlice returns a slice backed by the original data (no copy).
func (r *Reader) ReadSlice(n int) ([]byte, error) {
	if r.offset+n > len(r.data) {
		return nil, fmt.Errorf("reader: need %d bytes at offset %d", n, r.offset)
	}
	sl := r.data[r.offset : r.offset+n]
	r.offset += n
	return sl, nil
}

func (r *Reader) ReadUint32LE() (uint32, error) {
	b, err := r.ReadBytes(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

func (r *Reader) ReadUint64LE() (uint64, error) {
	b, err := r.ReadBytes(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b), nil
}

func (r *Reader) ReadInt32LE() (int32, error) {
	v, err := r.ReadUint32LE()
	return int32(v), err
}

func (r *Reader) ReadInt64LE() (int64, error) {
	v, err := r.ReadUint64LE()
	return int64(v), err
}

// ReadCompactSize reads a Bitcoin CompactSize integer (standard block/tx format).
func (r *Reader) ReadCompactSize() (uint64, error) {
	b, err := r.ReadByte()
	if err != nil {
		return 0, err
	}
	switch b {
	case 0xFD:
		raw, err := r.ReadBytes(2)
		if err != nil {
			return 0, err
		}
		return uint64(binary.LittleEndian.Uint16(raw)), nil
	case 0xFE:
		raw, err := r.ReadBytes(4)
		if err != nil {
			return 0, err
		}
		return uint64(binary.LittleEndian.Uint32(raw)), nil
	case 0xFF:
		raw, err := r.ReadBytes(8)
		if err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint64(raw), nil
	default:
		return uint64(b), nil
	}
}

// ReadVarInt7 reads a Bitcoin Core 7-bit VarInt (used in undo/UTXO files).
// Format: MSB-first, high bit = more bytes follow; n += 1 after each continuation byte.
func (r *Reader) ReadVarInt7() (uint64, error) {
	var n uint64
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n = (n << 7) | uint64(b&0x7F)
		if b&0x80 != 0 {
			n++
		} else {
			return n, nil
		}
	}
}

// SHA256d computes double-SHA256 (Bitcoin's standard hash).
func SHA256d(data []byte) [32]byte {
	first := sha256.Sum256(data)
	return sha256.Sum256(first[:])
}
