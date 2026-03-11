package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sherlock/internal/analysis"
	"sherlock/internal/btc"
	"sherlock/internal/output"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		writeErrorJSON(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 1 || args[0] != "--block" {
		return fmt.Errorf("INVALID_ARGS|Usage: cli.sh --block <blk.dat> <rev.dat> <xor.dat>")
	}
	if len(args) < 4 {
		return fmt.Errorf("INVALID_ARGS|Block mode requires 3 file arguments after --block")
	}

	blkPath := args[1]
	revPath := args[2]
	xorPath := args[3]

	for _, p := range []string{blkPath, revPath, xorPath} {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return fmt.Errorf("FILE_NOT_FOUND|File not found: %s", p)
		}
	}

	// Derive output stem from blk filename (e.g. "blk04330.dat" → "blk04330")
	blkBase := filepath.Base(blkPath)
	blkStem := strings.TrimSuffix(blkBase, filepath.Ext(blkBase))

	fmt.Fprintf(os.Stderr, "[sherlock] parsing %s ...\n", blkBase)
	blocks, err := btc.ParseBlkFile(blkPath, xorPath)
	if err != nil {
		return fmt.Errorf("PARSE_ERROR|%s", err)
	}
	if len(blocks) == 0 {
		return fmt.Errorf("PARSE_ERROR|No blocks found in %s", blkBase)
	}
	fmt.Fprintf(os.Stderr, "[sherlock] parsed %d blocks\n", len(blocks))

	// Parse undo file for fee calculation (non-fatal on failure)
	fmt.Fprintf(os.Stderr, "[sherlock] parsing %s ...\n", filepath.Base(revPath))
	if err := btc.ParseRevFile(revPath, xorPath, blocks); err != nil {
		fmt.Fprintf(os.Stderr, "[sherlock] WARNING: undo file parse error: %v — using estimated fee stats\n", err)
	}

	// Run heuristics
	fmt.Fprintf(os.Stderr, "[sherlock] running heuristics ...\n")
	analyses := analysis.AnalyzeBlocks(blocks)

	// Create output directory
	outDir := "out"
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return fmt.Errorf("IO_ERROR|cannot create out/: %s", err)
	}

	// Write JSON
	fmt.Fprintf(os.Stderr, "[sherlock] writing %s/%s.json ...\n", outDir, blkStem)
	if err := output.WriteJSON(outDir, blkStem, blkBase, blocks, analyses); err != nil {
		return fmt.Errorf("IO_ERROR|%s", err)
	}

	// Write Markdown
	fmt.Fprintf(os.Stderr, "[sherlock] writing %s/%s.md ...\n", outDir, blkStem)
	if err := output.WriteMarkdown(outDir, blkStem, blkBase, blocks, analyses); err != nil {
		return fmt.Errorf("IO_ERROR|%s", err)
	}

	fmt.Fprintf(os.Stderr, "[sherlock] done.\n")
	return nil
}

// writeErrorJSON prints a structured JSON error to stdout, as required by the spec.
func writeErrorJSON(err error) {
	code := "INTERNAL_ERROR"
	msg := err.Error()
	// Errors formatted as "CODE|message"
	if idx := strings.Index(msg, "|"); idx >= 0 {
		code = msg[:idx]
		msg = msg[idx+1:]
	}
	out := map[string]interface{}{
		"ok": false,
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	}
	enc, _ := json.Marshal(out)
	fmt.Println(string(enc))
}
