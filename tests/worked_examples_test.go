package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mini-delivery/internal/data"
	"mini-delivery/internal/engine"
	"mini-delivery/internal/models"
)

type ExampleBlock struct {
	Name     string               `json:"name"`
	Orders   []json.RawMessage    `json:"orders"`
	Expected []models.QuoteOutput `json:"expected"`
}

func TestAllWorkedExamples(t *testing.T) {
	ds, err := data.LoadAll("../data")
	if err != nil {
		t.Fatalf("Failed to load reference data: %v", err)
	}

	content, err := os.ReadFile(filepath.Join("..", "examples", "worked-examples.json"))
	if err != nil {
		t.Fatalf("Failed to read worked-examples.json: %v", err)
	}

	var blocks []ExampleBlock
	if err := json.Unmarshal(content, &blocks); err != nil {
		t.Fatalf("Failed to parse worked-examples.json: %v", err)
	}

	for _, block := range blocks {
		t.Run(block.Name, func(t *testing.T) {
			// Each block starts from fresh engine with empty hubs
			eng := engine.New(ds)

			if len(block.Orders) != len(block.Expected) {
				t.Fatalf("Block %s: order count (%d) != expected count (%d)", block.Name, len(block.Orders), len(block.Expected))
			}

			for i, rawOrder := range block.Orders {
				exp := block.Expected[i]
				outBytes := eng.ProcessOrder(rawOrder)

				var got models.QuoteOutput
				if err := json.Unmarshal(outBytes, &got); err != nil {
					t.Fatalf("Failed to parse engine output: %v, raw: %s", err, string(outBytes))
				}

				if !reflect.DeepEqual(got, exp) {
					gotJSON, _ := json.Marshal(got)
					expJSON, _ := json.Marshal(exp)
					t.Errorf("Mismatch in block %q, order %d (%s):\nGot:      %s\nExpected: %s",
						block.Name, i, exp.OrderID, string(gotJSON), string(expJSON))
				}
			}
		})
	}
}

// TestAllWorkedExamplesViaRunScript executes every block of worked-examples.json
// end-to-end through ./run.sh (stdin JSONL -> stdout JSONL).
func TestAllWorkedExamplesViaRunScript(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	runScript := filepath.Join(repoRoot, "run.sh")

	content, err := os.ReadFile(filepath.Join(repoRoot, "examples", "worked-examples.json"))
	if err != nil {
		t.Fatalf("Failed to read worked-examples.json: %v", err)
	}

	var blocks []ExampleBlock
	if err := json.Unmarshal(content, &blocks); err != nil {
		t.Fatalf("Failed to parse worked-examples.json: %v", err)
	}

	for _, block := range blocks {
		t.Run(block.Name, func(t *testing.T) {
			var stdinBuf bytes.Buffer
			for _, rawOrder := range block.Orders {
				var compact bytes.Buffer
				if err := json.Compact(&compact, rawOrder); err != nil {
					t.Fatalf("compact order json: %v", err)
				}
				stdinBuf.Write(compact.Bytes())
				stdinBuf.WriteByte('\n')
			}

			cmd := exec.Command(runScript)
			cmd.Dir = repoRoot
			cmd.Stdin = &stdinBuf
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			if err := cmd.Run(); err != nil {
				t.Fatalf("run.sh failed for block %q: %v\nstderr: %s", block.Name, err, stderr.String())
			}

			lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			if len(lines) != len(block.Expected) {
				t.Fatalf("block %q: got %d output lines, want %d\nstdout:\n%s",
					block.Name, len(lines), len(block.Expected), stdout.String())
			}

			for i, line := range lines {
				var got models.QuoteOutput
				if err := json.Unmarshal([]byte(line), &got); err != nil {
					t.Fatalf("parse output line %d: %v\nraw: %s", i, err, line)
				}
				exp := block.Expected[i]
				if !reflect.DeepEqual(got, exp) {
					gotJSON, _ := json.Marshal(got)
					expJSON, _ := json.Marshal(exp)
					t.Errorf("CLI mismatch in block %q, order %d (%s):\nGot:      %s\nExpected: %s",
						block.Name, i, exp.OrderID, string(gotJSON), string(expJSON))
				}
			}
		})
	}
}
