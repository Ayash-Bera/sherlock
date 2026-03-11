package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	_ "embed"
)

//go:embed static/index.html
var indexHTML []byte

// Serve starts the HTTP server on addr and blocks until it exits.
func Serve(addr string) error {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})

	mux.HandleFunc("GET /api/blocks", func(w http.ResponseWriter, r *http.Request) {
		files, err := filepath.Glob(filepath.Join("out", "*.json"))
		if err != nil || len(files) == 0 {
			http.Error(w, `{"error":"no output files found"}`, http.StatusNotFound)
			return
		}
		var results []json.RawMessage
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			results = append(results, json.RawMessage(data))
		}
		w.Header().Set("Content-Type", "application/json")
		enc, _ := json.Marshal(results)
		w.Write(enc)
	})

	mux.HandleFunc("GET /api/blocks/{stem}", func(w http.ResponseWriter, r *http.Request) {
		stem := r.PathValue("stem")
		// Sanitize to prevent path traversal
		stem = filepath.Base(stem)
		if strings.Contains(stem, "..") {
			http.Error(w, "invalid stem", http.StatusBadRequest)
			return
		}
		jsonPath := filepath.Join("out", stem+".json")
		data, err := os.ReadFile(jsonPath)
		if err != nil {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})

	return http.ListenAndServe(addr, mux)
}
