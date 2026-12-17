package rlenv

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The release models in rl/models learned the observation code as it was when
// they were saved. Each one ships a sample game with the observations it saw;
// replaying that game must give the same numbers bit for bit, or the models
// will quietly play worse. If this fails on purpose, retrain and release new
// models (rl/models/README.md), which also rewrites the samples.

const releaseDir = "../../rl/models"

type releaseSamples struct {
	Mode    string  `json:"mode"`
	Config  Config  `json:"config"`
	Choices []int32 `json:"choices"`
	Samples []struct {
		Step    int           `json:"step"`
		Legal   []string      `json:"legal"`
		Board   [][][]float64 `json:"board"`
		Global  []float64     `json:"global"`
		Hand    [][]float64   `json:"hand"`
		Actions [][]int32     `json:"actions"`
	} `json:"samples"`
}

func TestReleaseModelsSeeTheSameObservations(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(releaseDir, "manifest.json"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no release models")
	}
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]struct {
		Samples string `json:"samples"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	for name, entry := range manifest {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(releaseDir, entry.Samples))
			if err != nil {
				t.Fatal(err)
			}
			var game releaseSamples
			if err := json.Unmarshal(raw, &game); err != nil {
				t.Fatal(err)
			}
			if len(game.Samples) == 0 {
				t.Fatal("no samples")
			}
			v, err := New(game.Config)
			if err != nil {
				t.Fatal(err)
			}
			b := v.NewBatch()
			if err := v.Reset(b); err != nil {
				t.Fatal(err)
			}
			next := 0
			for step := 0; next < len(game.Samples); step++ {
				if sample := game.Samples[next]; sample.Step == step {
					_, legal, err := v.Describe(0)
					if err != nil {
						t.Fatal(err)
					}
					if !slices.Equal(legal, sample.Legal) {
						t.Fatalf("step %d: legal commands changed\n got %q\nwant %q", step, legal, sample.Legal)
					}
					checkFloats(t, step, "board", b.Board[:BoardSize], flatten(sample.Board))
					checkFloats(t, step, "global", b.Global[:GlobalSize], sample.Global)
					checkFloats(t, step, "hand", b.Hand[:HandSize], slices.Concat(sample.Hand...))
					actions := slices.Concat(sample.Actions...)
					if got := b.Actions[:len(actions)]; !slices.Equal(got, actions) {
						t.Fatalf("step %d: encoded commands changed\n got %v\nwant %v", step, got, actions)
					}
					next++
				}
				if next == len(game.Samples) {
					break
				}
				if step >= len(game.Choices) {
					t.Fatalf("the sample game has no choice for step %d", step)
				}
				if err := v.Step([]int32{game.Choices[step]}, b); err != nil {
					t.Fatalf("step %d: %v", step, err)
				}
				if b.Done[0] != 0 {
					t.Fatalf("step %d: the sample game ended early, so the rules or the bot changed", step)
				}
			}
		})
	}
}

func checkFloats(t *testing.T, step int, part string, got []float32, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("step %d: %s has %d values, the release model learned %d", step, part, len(got), len(want))
	}
	for k := range got {
		if got[k] != float32(want[k]) {
			t.Fatalf("step %d: %s[%d] = %v, the release model learned %v", step, part, k, got[k], float32(want[k]))
		}
	}
}

func flatten(channels [][][]float64) []float64 {
	var out []float64
	for _, rows := range channels {
		out = append(out, slices.Concat(rows...)...)
	}
	return out
}
