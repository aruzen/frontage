package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"frontage/internal/maingame"
)

func testComputer(t *testing.T, mode maingame.Mode, side, leader int) *computer {
	t.Helper()
	path := filepath.Join("..", "..", defaultModelPath(mode))
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		t.Skip("no release model")
	}
	ai, err := newComputer(mode, path, side, leader, 7)
	if err != nil {
		t.Fatal(err)
	}
	return ai
}

func TestComputerPlaysAMatchToTheEnd(t *testing.T) {
	for _, tc := range []struct {
		mode maingame.Mode
		side int
	}{{maingame.Duel, 1}, {maingame.CTF, 2}} {
		t.Run(string(tc.mode), func(t *testing.T) {
			ai := testComputer(t, tc.mode, tc.side, 0)
			human := 2 - tc.side
			game, err := maingame.New(tc.mode, 42)
			if err != nil {
				t.Fatal(err)
			}
			// The player picks a leader and then only ends turns.
			input := "leader 3\n" + strings.Repeat("end\n", 60)
			var output, recording bytes.Buffer
			if err := run(strings.NewReader(input), &output, game, true, &recording, ai); err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(&output)
			var last maingame.State
			acted := false
			for {
				var entry struct {
					AI string
					maingame.Response
				}
				if err := decoder.Decode(&entry); err == io.EOF {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				if entry.State == nil {
					t.Fatal("entry without state")
				}
				last = *entry.State
				if entry.AI != "" && !strings.HasPrefix(entry.AI, "leader") && entry.AI != "end" {
					acted = true
				}
				if last.Battle != nil && last.Battle.HandSide != human {
					t.Fatalf("player was shown P%d's hand", last.Battle.HandSide+1)
				}
			}
			if !acted {
				t.Fatal("the computer never played a card or moved")
			}
			if last.Phase != maingame.EndedPhase {
				t.Fatalf("match ended in phase %s", last.Phase)
			}
			if last.Battle.Winner == human {
				t.Fatal("the computer lost to a player who only ends turns")
			}
			if game.Snapshot().Leaders[tc.side-1] == nil {
				t.Fatal("the computer did not choose a leader")
			}
			// The recording holds both sides' commands and replays to the same end.
			var replayed bytes.Buffer
			if err := playReplay(nil, bytes.NewReader(recording.Bytes()), &replayed, true); err != nil {
				t.Fatal(err)
			}
			lines := bytes.Split(bytes.TrimSpace(replayed.Bytes()), []byte("\n"))
			var final maingame.ReplayFrame
			if err := json.Unmarshal(lines[len(lines)-1], &final); err != nil {
				t.Fatal(err)
			}
			var state maingame.State
			if err := json.Unmarshal(final.State, &state); err != nil {
				t.Fatal(err)
			}
			if state.Phase != maingame.EndedPhase || state.Battle.Winner != last.Battle.Winner {
				t.Fatalf("replay ended in phase %s with winner %d", state.Phase, state.Battle.Winner)
			}
		})
	}
}

func TestComputerRejectsMismatchedModels(t *testing.T) {
	path := filepath.Join("..", "..", defaultModelPath(maingame.Duel))
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		t.Skip("no release model")
	}
	if _, err := newComputer(maingame.CTF, path, 2, 0, 1); err == nil {
		t.Fatal("a duel model was accepted for ctf")
	}
	if _, err := newComputer(maingame.Story, "", 2, 0, 1); err == nil {
		t.Fatal("story accepted a computer opponent")
	}
	if _, err := newComputer(maingame.Duel, path, 3, 0, 1); err == nil {
		t.Fatal("side 3 was accepted")
	}
}

func TestComputerUsesRequestedLeader(t *testing.T) {
	ai := testComputer(t, maingame.Duel, 2, 5)
	game, err := maingame.New(maingame.Duel, 1)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(strings.NewReader("leader 1\nquit\n"), &output, game, false, nil, ai); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "AI(P2) > leader 5（") {
		t.Fatalf("computer did not announce leader 5:\n%s", output.String())
	}
	if game.Snapshot().Leaders[1] == nil {
		t.Fatal("computer leader missing")
	}
}
