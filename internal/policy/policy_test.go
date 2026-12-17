package policy

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"frontage/internal/maingame"
)

const modelDir = "../../rl/models"

type samples struct {
	Samples []struct {
		Board   [][][]float64 `json:"board"`
		Global  []float64     `json:"global"`
		Hand    [][]float64   `json:"hand"`
		Actions [][]int32     `json:"actions"`
		Logits  []float64     `json:"logits"`
		Value   float64       `json:"value"`
	} `json:"samples"`
}

func releases(t *testing.T) map[string]struct {
	Weights string `json:"weights"`
	Samples string `json:"samples"`
	Mode    string `json:"mode"`
} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(modelDir, "manifest.json"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no release models")
	}
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]struct {
		Weights string `json:"weights"`
		Samples string `json:"samples"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func floats(rows ...[]float64) []float32 {
	var out []float32
	for _, row := range rows {
		for _, v := range row {
			out = append(out, float32(v))
		}
	}
	return out
}

// The Go network must give the logits and value that PyTorch gave for the
// same observations.
func TestMatchesPyTorch(t *testing.T) {
	for name, entry := range releases(t) {
		t.Run(name, func(t *testing.T) {
			net, err := Load(filepath.Join(modelDir, entry.Weights))
			if err != nil {
				t.Fatal(err)
			}
			if string(net.Mode) != entry.Mode {
				t.Fatalf("mode %s, manifest %s", net.Mode, entry.Mode)
			}
			raw, err := os.ReadFile(filepath.Join(modelDir, entry.Samples))
			if err != nil {
				t.Fatal(err)
			}
			var data samples
			if err := json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			for i, s := range data.Samples {
				var board []float32
				for _, plane := range s.Board {
					board = append(board, floats(plane...)...)
				}
				var actions []int32
				for _, row := range s.Actions {
					actions = append(actions, row...)
				}
				start := time.Now()
				logits, value, err := net.Evaluate(board, floats(s.Global), floats(s.Hand...), actions, len(s.Actions))
				if err != nil {
					t.Fatal(err)
				}
				elapsed := time.Since(start)
				worst := math.Abs(float64(value) - s.Value)
				best, want := 0, 0
				for k := range logits {
					worst = max(worst, math.Abs(float64(logits[k])-s.Logits[k]))
					if logits[k] > logits[best] {
						best = k
					}
					if s.Logits[k] > s.Logits[want] {
						want = k
					}
				}
				if worst > 1e-3 {
					t.Fatalf("sample %d: differs from PyTorch by %g", i, worst)
				}
				if best != want {
					t.Fatalf("sample %d: picks command %d, PyTorch picked %d", i, best, want)
				}
				t.Logf("sample %d: %d commands, max difference %.2g, %v", i, len(logits), worst, elapsed)
			}
		})
	}
}

// A released model must play whole games through Choose.
func TestChoosePlaysAGame(t *testing.T) {
	for name, entry := range releases(t) {
		t.Run(name, func(t *testing.T) {
			net, err := Load(filepath.Join(modelDir, entry.Weights))
			if err != nil {
				t.Fatal(err)
			}
			game, err := maingame.New(net.Mode, 3)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := game.Apply(game.LegalCommands()[0]); err != nil { // leader picks
					t.Fatal(err)
				}
			}
			for moves := 0; game.Winner() < 0; moves++ {
				if moves > 3000 {
					t.Fatal("the game did not end")
				}
				command, err := net.Choose(game)
				if err != nil {
					t.Fatal(err)
				}
				if err := game.Apply(command); err != nil {
					t.Fatalf("move %d: %v", moves, err)
				}
			}
		})
	}
}
