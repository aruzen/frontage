package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"frontage/internal/maingame"
)

func TestCLICompletesReplays(t *testing.T) {
	for _, tc := range []struct {
		mode  maingame.Mode
		file  string
		phase maingame.Phase
	}{
		{maingame.Story, "testdata/story-seed42.txt", maingame.WonPhase},
		{maingame.CTF, "testdata/ctf-seed42.txt", maingame.EndedPhase},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			commands, err := os.Open(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			defer commands.Close()
			var output bytes.Buffer
			input := io.MultiReader(strings.NewReader("\ufeff"), commands)
			game, err := maingame.New(tc.mode, 42)
			if err != nil {
				t.Fatal(err)
			}
			if err := run(input, &output, game, true, nil, nil); err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(&output)
			var last maingame.State
			for {
				var entry struct {
					OK    bool
					Error string
					State maingame.State
				}
				if err := decoder.Decode(&entry); err != nil {
					if err == io.EOF {
						break
					}
					t.Fatal(err)
				}
				if !entry.OK {
					t.Fatal(entry.Error)
				}
				last = entry.State
			}
			if last.Phase != tc.phase || last.Battle.Winner != 0 || len(last.Legal) != 0 {
				t.Fatalf("replay ended at phase %s with winner %d", last.Phase, last.Battle.Winner)
			}
		})
	}
}
