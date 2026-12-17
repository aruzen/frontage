package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"frontage/internal/maingame"
	"frontage/internal/policy"
)

func openGame(t *testing.T, mode maingame.Mode, seed int64) uint64 {
	t.Helper()
	game, err := maingame.New(mode, seed)
	if err != nil {
		t.Fatal(err)
	}
	games.Lock()
	games.last++
	id := games.last
	games.list[id] = &gameHandle{game: game}
	games.Unlock()
	t.Cleanup(func() {
		games.Lock()
		delete(games.list, id)
		games.Unlock()
	})
	return id
}

func openPolicy(t *testing.T, mode maingame.Mode) uint64 {
	t.Helper()
	path := filepath.Join("..", "..", "rl", "models", string(mode)+".safetensors")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		t.Skip("no release model")
	}
	net, err := policy.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	policies.Lock()
	policies.last++
	id := policies.last
	policies.list[id] = net
	policies.Unlock()
	t.Cleanup(func() {
		policies.Lock()
		delete(policies.list, id)
		policies.Unlock()
	})
	return id
}

func command(t *testing.T, id uint64, text string) maingame.Response {
	t.Helper()
	response := respond(id, &text)
	if !response.OK {
		t.Fatalf("%s: %s", text, response.Error)
	}
	return response
}

func TestSuggestPlaysBothLeaderSelectionAndBattle(t *testing.T) {
	for _, mode := range []maingame.Mode{maingame.Duel, maingame.CTF} {
		t.Run(string(mode), func(t *testing.T) {
			id, model := openGame(t, mode, 42), openPolicy(t, mode)
			var response maingame.Response
			for step := 0; step < 3000; step++ {
				s := suggest(id, model)
				if !s.OK {
					t.Fatalf("step %d: %s", step, s.Error)
				}
				response = command(t, id, s.Command)
				if response.State.Battle != nil && response.State.Phase != maingame.BattlePhase {
					break
				}
			}
			state := response.State
			if state.Leaders[0] == nil || state.Leaders[1] == nil {
				t.Fatal("the computer did not choose both leaders")
			}
			if state.Phase == maingame.BattlePhase {
				t.Fatal("the match did not end")
			}
		})
	}
}

func TestSuggestChoosesTheCLILeader(t *testing.T) {
	id, model := openGame(t, maingame.Duel, 42), openPolicy(t, maingame.Duel)
	s := suggest(id, model)
	if !s.OK || !strings.HasPrefix(s.Command, "leader ") {
		t.Fatalf("leader selection suggested %+v", s)
	}
	games.Lock()
	game := games.list[id].game
	games.Unlock()
	policies.Lock()
	net := policies.list[model]
	policies.Unlock()
	want, ok, err := policy.NewPlayer(net, 0, 0, 42).Next(game)
	if err != nil || !ok || want != s.Command {
		t.Fatalf("DLL chose %q, the CLI %q (%v)", s.Command, want, err)
	}
}

func TestSuggestRejectsAnotherMode(t *testing.T) {
	id, model := openGame(t, maingame.CTF, 1), openPolicy(t, maingame.Duel)
	if s := suggest(id, model); s.OK || !strings.Contains(s.Error, "duel") {
		t.Fatalf("a duel model played CTF: %+v", s)
	}
	if s := suggest(id, 0); s.OK {
		t.Fatal("accepted an invalid policy handle")
	}
}

func TestViewerShowsOnlyItsHand(t *testing.T) {
	id := openGame(t, maingame.Duel, 42)
	command(t, id, "leader 1")
	command(t, id, "leader 2")
	games.Lock()
	game := games.list[id].game
	games.Unlock()
	if game.ActiveSide() < 0 {
		t.Fatal("the battle did not start")
	}
	encode := func(state *maingame.State) string {
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	other := 1 - game.ActiveSide()
	if setViewer(id, 2) || setViewer(id, -2) || setViewer(0, 0) {
		t.Fatal("accepted an invalid viewer")
	}
	if !setViewer(id, other) {
		t.Fatal("viewer rejected")
	}
	want := game.StateFor(other)
	if got := respond(id, nil).State; encode(got) != encode(&want) {
		t.Fatal("the state does not show the viewer's hand")
	}
	if encode(&want) == encode(func() *maingame.State { s := game.Snapshot(); return &s }()) {
		t.Fatal("the test needs the two sides' hands to differ")
	}
	command(t, id, "end")
	want = game.StateFor(other)
	if got := respond(id, nil).State; encode(got) != encode(&want) {
		t.Fatal("the viewer changed with the turn")
	}
	setViewer(id, -1)
	want = game.Snapshot()
	if got := respond(id, nil).State; encode(got) != encode(&want) {
		t.Fatal("-1 did not restore the side to act")
	}
}
