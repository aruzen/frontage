package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"frontage/internal/maingame"
)

func TestReplayRecordsAcceptedCommandsAndSupportsNavigation(t *testing.T) {
	config := maingame.DefaultCardGeneration()
	game, err := maingame.NewWithRules(maingame.CTF, 42, maingame.Rules{CardGeneration: &config})
	if err != nil {
		t.Fatal(err)
	}
	input := strings.NewReader("leader 4\ninvalid command\nleader 6\nstate\nend\nquit\n")
	var live, recording bytes.Buffer
	if err := run(input, &live, game, true, &recording, nil); err != nil {
		t.Fatal(err)
	}

	var replayed bytes.Buffer
	if err := playReplay(nil, bytes.NewReader(recording.Bytes()), &replayed, true); err != nil {
		t.Fatal(err)
	}
	liveLines := bytes.Split(bytes.TrimSpace(live.Bytes()), []byte("\n"))
	replayLines := bytes.Split(bytes.TrimSpace(replayed.Bytes()), []byte("\n"))
	wantCommands := []string{"", "leader 4", "leader 6", "end"}
	if len(liveLines) != 6 || len(replayLines) != len(wantCommands) {
		t.Fatalf("unexpected state counts live=%d replay=%d", len(liveLines), len(replayLines))
	}
	for step, liveIndex := range []int{0, 1, 3, 5} {
		var actual maingame.ReplayFrame
		if err := json.Unmarshal(replayLines[step], &actual); err != nil {
			t.Fatal(err)
		}
		var expected struct {
			State json.RawMessage
		}
		if err := json.Unmarshal(liveLines[liveIndex], &expected); err != nil {
			t.Fatal(err)
		}
		if actual.Command != wantCommands[step] || !bytes.Equal(actual.State, expected.State) {
			t.Fatalf("frame %d differs from live play", step)
		}
	}

	var screen bytes.Buffer
	navigation := strings.NewReader("next\ngoto 3\nprev\nnext\nnext\nquit\n")
	if err := playReplay(navigation, bytes.NewReader(recording.Bytes()), &screen, false); err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, line := range strings.Split(screen.String(), "\n") {
		if strings.HasPrefix(line, "リプレイ ") {
			steps = append(steps, strings.Fields(line)[1])
		}
	}
	if got := strings.Join(steps, " "); got != "0/3 1/3 3/3 2/3 3/3" {
		t.Fatalf("unexpected replay navigation: %s", got)
	}
	if !strings.Contains(screen.String(), "最終手です") {
		t.Fatal("playback did not stop at the final recorded action")
	}
}
