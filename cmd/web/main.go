package main

import (
	"fmt"
	"os"
	"strconv"

	"sherlock/web"
)

func main() {
	port := 3000
	if p := os.Getenv("PORT"); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	fmt.Printf("http://%s\n", addr)

	if err := web.Serve(addr); err != nil {
		fmt.Fprintf(os.Stderr, "web server error: %v\n", err)
		os.Exit(1)
	}
}
