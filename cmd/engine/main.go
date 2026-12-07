package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"

	"mini-delivery/internal/data"
	"mini-delivery/internal/engine"
	"mini-delivery/internal/fuelsync"
)

func main() {
	dataDir := "./data"
	if len(os.Args) > 1 {
		dataDir = os.Args[1]
	}

	// Sync today's live fuel prices into fuel-prices.json if stale.
	// Any network/extraction/write failure is non-fatal and falls back to existing JSON data.
	if os.Getenv("FUEL_SYNC_DISABLE") != "1" {
		if res, err := fuelsync.SyncIfStale(dataDir); err != nil {
			fmt.Fprintf(os.Stderr, "[FuelSync] Fallback to existing fuel-prices.json: %v\n", err)
		} else if res.Updated {
			fmt.Fprintf(os.Stderr, "[FuelSync] Updated fuel-prices.json for %s (petrol=%d, diesel=%d)\n",
				res.Entry.EffectiveFrom, res.Entry.Petrol, res.Entry.Diesel)
		}
	}

	ds, err := data.LoadAll(dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading data: %v\n", err)
		os.Exit(1)
	}

	eng := engine.New(ds)

	scanner := bufio.NewScanner(os.Stdin)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, len(buf))

	writer := bufio.NewWriterSize(os.Stdout, 256*1024)
	defer writer.Flush()

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		result := eng.ProcessOrder(line)
		writer.Write(result)
		writer.WriteByte('\n')
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "Error reading input: %v\n", err)
		os.Exit(1)
	}
}
