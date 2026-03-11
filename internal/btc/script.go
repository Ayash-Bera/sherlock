package btc

// ClassifyScript returns (scriptType, addrHex) for a scriptPubKey.
// addrHex is the key material (hash or witness program) as hex — used for
// address-reuse tracking without needing to derive bech32/base58 addresses.
func ClassifyScript(script []byte) (string, string) {
	n := len(script)
	switch {
	// P2PKH: OP_DUP OP_HASH160 <20> OP_EQUALVERIFY OP_CHECKSIG
	case n == 25 && script[0] == 0x76 && script[1] == 0xa9 && script[2] == 0x14 &&
		script[23] == 0x88 && script[24] == 0xac:
		return "p2pkh", hexEncode(script[3:23])

	// P2SH: OP_HASH160 <20> OP_EQUAL
	case n == 23 && script[0] == 0xa9 && script[1] == 0x14 && script[22] == 0x87:
		return "p2sh", hexEncode(script[2:22])

	// P2WPKH: OP_0 <20>
	case n == 22 && script[0] == 0x00 && script[1] == 0x14:
		return "p2wpkh", hexEncode(script[2:22])

	// P2WSH: OP_0 <32>
	case n == 34 && script[0] == 0x00 && script[1] == 0x20:
		return "p2wsh", hexEncode(script[2:34])

	// P2TR: OP_1 <32>
	case n == 34 && script[0] == 0x51 && script[1] == 0x20:
		return "p2tr", hexEncode(script[2:34])

	// P2PK compressed: <33> OP_CHECKSIG
	case n == 35 && script[0] == 0x21 && script[34] == 0xac:
		return "p2pk", hexEncode(script[1:34])

	// P2PK uncompressed: <65> OP_CHECKSIG
	case n == 67 && script[0] == 0x41 && script[66] == 0xac:
		return "p2pk", hexEncode(script[1:34])

	// OP_RETURN
	case n > 0 && script[0] == 0x6a:
		if n > 1 {
			end := n
			if end > 33 {
				end = 33
			}
			return "op_return", hexEncode(script[1:end])
		}
		return "op_return", ""

	default:
		return "unknown", ""
	}
}

// InferInputType infers the prevout script type from the spending input's
// scriptSig and witness stack. This is used when undo data is unavailable.
func InferInputType(scriptSig []byte, witness [][]byte) string {
	if len(witness) > 0 {
		switch {
		// P2WPKH key path: witness = [<sig>, <pubkey>]
		case len(witness) == 2 && len(witness[1]) == 33:
			return "p2wpkh"
		// P2TR key path: witness = [<64-byte schnorr sig>]
		case len(witness) == 1 && len(witness[0]) == 64:
			return "p2tr"
		// P2TR script path: witness = [..., <script>, <control block>]
		case len(witness) >= 2 && len(witness[len(witness)-1]) > 32:
			if len(scriptSig) == 0 {
				return "p2tr"
			}
		// Nested P2WPKH (P2SH-P2WPKH): scriptSig pushes a P2WPKH redeemScript
		case len(scriptSig) > 0 && len(scriptSig) == 23:
			return "p2sh-p2wpkh"
		// P2WSH: witness ends with redeem script
		case len(witness) >= 2:
			return "p2wsh"
		}
		return "p2wpkh"
	}

	if len(scriptSig) > 0 {
		// P2PKH: OP_DATA<sig> OP_DATA<pubkey(33 or 65)>
		// Minimal check: scriptSig[0] is a PUSH of a DER sig
		if len(scriptSig) > 2 && scriptSig[0] >= 0x47 && scriptSig[0] <= 0x49 {
			return "p2pkh"
		}
		// P2SH: ends with a serialized redeem script push
		return "p2sh"
	}

	return "unknown"
}

// ExtractBlockHeight decodes block height from coinbase BIP34 scriptSig.
// Returns -1 on failure.
func ExtractBlockHeight(coinbaseScript []byte) int32 {
	if len(coinbaseScript) < 2 {
		return -1
	}
	heightLen := int(coinbaseScript[0])
	if heightLen < 1 || heightLen > 4 || len(coinbaseScript) < 1+heightLen {
		return -1
	}
	var h int32
	for i := 0; i < heightLen; i++ {
		h |= int32(coinbaseScript[1+i]) << (8 * i)
	}
	return h
}

// hexEncode encodes bytes as lowercase hex (avoids importing "encoding/hex" everywhere).
func hexEncode(b []byte) string {
	const chars = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = chars[v>>4]
		out[i*2+1] = chars[v&0xf]
	}
	return string(out)
}
