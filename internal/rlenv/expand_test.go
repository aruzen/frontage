package rlenv

import (
	"slices"
	"testing"

	"frontage/internal/maingame"
)

// A child must be exactly what stepping that command gives, and the environment
// itself only changes when it is stepped.
func TestExpandMatchesStepping(t *testing.T) {
	for _, mode := range []string{"ctf", "duel"} {
		t.Run(mode, func(t *testing.T) {
			config := generatedConfig(6, 21)
			config.Mode = maingame.Mode(mode)
			v, err := New(config)
			if err != nil {
				t.Fatal(err)
			}
			b := v.NewBatch()
			if err := v.Reset(b); err != nil {
				t.Fatal(err)
			}
			const k = 3
			children := v.NewChildren(k)
			for step := range 40 {
				choices := make([]int32, v.Envs()*k)
				for i := range v.Envs() {
					count := b.Counts[i]
					choices[i*k] = int32(step) % count
					choices[i*k+1] = count - 1 // end
					choices[i*k+2] = -1
				}
				if err := v.Expand(choices, children); err != nil {
					t.Fatal(err)
				}
				for i := range v.Envs() {
					if children.Sides[i*k+2] != -1 || children.Winners[i*k+2] != -1 {
						t.Fatalf("an unused row was filled")
					}
					if w := children.Winners[i*k+1]; w < 0 && children.Sides[i*k+1] == b.Sides[i] {
						t.Fatalf("env %d: the same side still acts after end", i)
					}
				}
				first := make([]int32, v.Envs())
				for i := range first {
					first[i] = choices[i*k]
				}
				if err := v.Step(first, b); err != nil {
					t.Fatal(err)
				}
				for i := range v.Envs() {
					row := i * k
					if b.Done[i] != 0 {
						if children.Winners[row] < 0 && b.Lengths[i] < int32(defaultLength) {
							t.Fatalf("env %d: the game ended but the child goes on", i)
						}
						continue
					}
					if children.Sides[row] != b.Sides[i] {
						t.Fatalf("env %d: child side %d, stepped side %d", i, children.Sides[row], b.Sides[i])
					}
					if !slices.Equal(children.Board[row*BoardSize:(row+1)*BoardSize], b.Board[i*BoardSize:(i+1)*BoardSize]) ||
						!slices.Equal(children.Global[row*GlobalSize:(row+1)*GlobalSize], b.Global[i*GlobalSize:(i+1)*GlobalSize]) ||
						!slices.Equal(children.Hand[row*HandSize:(row+1)*HandSize], b.Hand[i*HandSize:(i+1)*HandSize]) {
						t.Fatalf("env %d step %d: the child observation differs from stepping", i, step)
					}
				}
			}
		})
	}
}

// A sandbox row must follow the same game as the source when both take the
// same commands, and skipped or empty rows must stay as they are.
func TestForkFollowsTheSourceGame(t *testing.T) {
	config := generatedConfig(4, 33)
	config.Mode = maingame.Duel
	v, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	b := v.NewBatch()
	if err := v.Reset(b); err != nil {
		t.Fatal(err)
	}
	const k = 2
	rows := v.Envs() * k
	choices := make([]int32, rows)
	for i := range v.Envs() {
		choices[i*k], choices[i*k+1] = b.Counts[i]/2, -1
	}
	sb := &Batch{
		Board: make([]float32, rows*BoardSize), Global: make([]float32, rows*GlobalSize),
		Hand: make([]float32, rows*HandSize), Actions: make([]int32, rows*v.MaxActions()*ActionFields),
		Counts: make([]int32, rows), Sides: make([]int32, rows), Potentials: make([]float32, rows),
		Done: make([]uint8, rows), Winners: make([]int32, rows), Lengths: make([]int32, rows),
	}
	s, err := v.Fork(choices, k, sb)
	if err != nil {
		t.Fatal(err)
	}
	source := make([]int32, v.Envs())
	for i := range source {
		source[i] = choices[i*k]
	}
	following := []bool{true, true, true, true}
	for step := 0; slices.Contains(following, true); step++ {
		if err := v.Step(source, b); err != nil {
			t.Fatal(err)
		}
		for i := range v.Envs() {
			row := i * k
			if sb.Done[row+1] == 0 || sb.Winners[row+1] != -1 {
				t.Fatalf("the empty row %d changed", row+1)
			}
			if !following[i] {
				continue
			}
			if (b.Done[i] != 0) != (sb.Done[row] != 0) {
				t.Fatalf("step %d env %d: source done %d, sandbox done %d", step, i, b.Done[i], sb.Done[row])
			}
			if b.Done[i] != 0 {
				if b.Winners[i] != sb.Winners[row] {
					t.Fatalf("env %d: source winner %d, sandbox winner %d", i, b.Winners[i], sb.Winners[row])
				}
				following[i] = false
				continue
			}
			if !slices.Equal(sb.Board[row*BoardSize:(row+1)*BoardSize], b.Board[i*BoardSize:(i+1)*BoardSize]) ||
				sb.Counts[row] != b.Counts[i] || sb.Sides[row] != b.Sides[i] {
				t.Fatalf("step %d env %d: the sandbox row left the source game", step, i)
			}
		}
		next := make([]int32, rows)
		for i := range v.Envs() {
			next[i*k], next[i*k+1] = -1, -1
			source[i] = 0
			if following[i] {
				next[i*k] = b.Counts[i] - 1 - int32(step%2) // end, or the command before it
				source[i] = next[i*k]
			}
		}
		if err := s.Step(next, sb); err != nil {
			t.Fatal(err)
		}
		if step > 2000 {
			t.Fatal("the games did not end")
		}
	}
}
