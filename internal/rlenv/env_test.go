package rlenv

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"reflect"
	"testing"
	"time"

	"frontage/internal/maingame"
)

func randomChoices(random *rand.Rand, b *Batch, choices []int32) {
	for i, count := range b.Counts {
		choices[i] = int32(random.Intn(int(count)))
		if random.Intn(8) == 0 {
			choices[i] = count - 1 // end the turn now and then so games finish
		}
	}
}

func generatedConfig(envs int, seed int64, opponents ...Opponent) Config {
	generation := maingame.DefaultCardGeneration()
	return Config{Envs: envs, Seed: seed, Generation: &generation, Opponents: opponents}
}

func TestVectorIsDeterministic(t *testing.T) {
	run := func() []*Batch {
		v, err := New(generatedConfig(4, 11, SelfPlay, GreedyBot, RandomBot))
		if err != nil {
			t.Fatal(err)
		}
		b := v.NewBatch()
		if err := v.Reset(b); err != nil {
			t.Fatal(err)
		}
		random := rand.New(rand.NewSource(5))
		choices := make([]int32, v.Envs())
		var history []*Batch
		for range 200 {
			randomChoices(random, b, choices)
			if err := v.Step(choices, b); err != nil {
				t.Fatal(err)
			}
			copied := *v.NewBatch()
			for _, pair := range [][2]any{{copied.Board, b.Board}, {copied.Global, b.Global}, {copied.Actions, b.Actions}, {copied.Counts, b.Counts}, {copied.Winners, b.Winners}} {
				reflect.Copy(reflect.ValueOf(pair[0]), reflect.ValueOf(pair[1]))
			}
			history = append(history, &copied)
		}
		return history
	}
	if !reflect.DeepEqual(run(), run()) {
		t.Fatal("the same seed and choices produced different batches")
	}
}

func TestEpisodesFinishAgainstEveryOpponent(t *testing.T) {
	for _, mode := range []maingame.Mode{maingame.CTF, maingame.Duel} {
		t.Run(string(mode), func(t *testing.T) { episodesFinish(t, mode) })
	}
}

func episodesFinish(t *testing.T, mode maingame.Mode) {
	opponents := []Opponent{SelfPlay, GreedyBot, RandomBot}
	config := generatedConfig(6, 3, append(opponents, opponents...)...)
	config.Mode = mode
	v, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	b := v.NewBatch()
	if err := v.Reset(b); err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewSource(1))
	choices := make([]int32, v.Envs())
	finished := make([]int, v.Envs())
	sides := make([]int32, v.Envs())
	copy(sides, b.Sides)
	for step := 0; step < 20000 && slicesMin(finished) < 2; step++ {
		randomChoices(random, b, choices)
		if err := v.Step(choices, b); err != nil {
			t.Fatal(err)
		}
		for i := range v.Envs() {
			if b.Counts[i] < 1 || b.Counts[i] > int32(v.MaxActions()) {
				t.Fatalf("env %d has %d legal commands", i, b.Counts[i])
			}
			if b.Done[i] == 1 {
				finished[i]++
				if b.Winners[i] < 0 || b.Winners[i] > 2 || b.Lengths[i] <= 0 {
					t.Fatalf("env %d finished with winner %d after %d commands", i, b.Winners[i], b.Lengths[i])
				}
			} else if opponents[i%3] != SelfPlay && b.Sides[i] != sides[i] {
				t.Fatalf("env %d: the bot's side reached the caller", i)
			}
			sides[i] = b.Sides[i]
		}
	}
	for i, count := range finished {
		if count < 2 {
			t.Fatalf("env %d finished only %d episodes", i, count)
		}
	}
	if v.Overflows() != 0 {
		t.Logf("%d observations exceeded %d commands", v.Overflows(), v.MaxActions())
	}
}

func TestStepRejectsIllegalChoices(t *testing.T) {
	v, err := New(Config{Envs: 2, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	b := v.NewBatch()
	if err := v.Step([]int32{0, 0}, b); err == nil {
		t.Fatal("Step before Reset succeeded")
	}
	if err := v.Reset(b); err != nil {
		t.Fatal(err)
	}
	if err := v.Step([]int32{0, b.Counts[1]}, b); err == nil {
		t.Fatal("an out-of-range choice was accepted")
	}
	if _, err := New(Config{Envs: 1, Opponents: []Opponent{7}}); err == nil {
		t.Fatal("an unknown opponent was accepted")
	}
	for _, mode := range []maingame.Mode{maingame.Story, "chess"} {
		if _, err := New(Config{Envs: 1, Mode: mode}); err == nil {
			t.Fatalf("mode %q was accepted", mode)
		}
	}
	for _, leaders := range [][2]int{{-1, 0}, {0, 99}} {
		if _, err := New(Config{Envs: 1, Leaders: [][2]int{leaders}}); err == nil {
			t.Fatalf("leaders %v were accepted", leaders)
		}
	}
}

func TestFixedLeadersMeetEveryGame(t *testing.T) {
	fixed := [][2]int{{0, 5}, {11, 11}, {3, 0}}
	for _, mode := range []maingame.Mode{maingame.CTF, maingame.Duel} {
		v, err := New(Config{Envs: len(fixed) + 1, Seed: 3, Mode: mode, Leaders: fixed})
		if err != nil {
			t.Fatal(err)
		}
		b := v.NewBatch()
		if err := v.Reset(b); err != nil {
			t.Fatal(err)
		}
		random, choices := rand.New(rand.NewSource(3)), make([]int32, v.Envs())
		games := make([]int, v.Envs())
		choicesOf := func() []maingame.LeaderView {
			game, _ := maingame.New(mode, 0)
			return game.Status().State.LeaderChoices
		}()
		for slicesMin(games[:len(fixed)]) < 3 {
			for i, pair := range fixed {
				status, _, err := v.Describe(i)
				if err != nil {
					t.Fatal(err)
				}
				for side, leader := range status.State.Leaders {
					if leader == nil || leader.Key != choicesOf[pair[side]].Key {
						t.Fatalf("%s env %d side %d did not get leader %d", mode, i, side, pair[side])
					}
				}
			}
			randomChoices(random, b, choices)
			if err := v.Step(choices, b); err != nil {
				t.Fatal(err)
			}
			for i, done := range b.Done {
				games[i] += int(done)
			}
		}
	}
}

func slicesMin(values []int) int {
	least := values[0]
	for _, value := range values[1:] {
		least = min(least, value)
	}
	return least
}

// TestThroughput reports environment speed; run with -v to see the numbers.
func TestThroughput(t *testing.T) {
	if testing.Short() {
		t.Skip("throughput measurement")
	}
	for _, setup := range []struct {
		name     string
		envs     int
		workers  int
		opponent Opponent
	}{
		{"self-play 1 worker", 64, 1, SelfPlay},
		{"self-play all workers", 256, 0, SelfPlay},
		{"vs greedy all workers", 256, 0, GreedyBot},
	} {
		config := generatedConfig(setup.envs, 1)
		config.Workers = setup.workers
		for range setup.envs {
			config.Opponents = append(config.Opponents, setup.opponent)
		}
		v, err := New(config)
		if err != nil {
			t.Fatal(err)
		}
		b := v.NewBatch()
		if err := v.Reset(b); err != nil {
			t.Fatal(err)
		}
		random := rand.New(rand.NewSource(2))
		choices := make([]int32, v.Envs())
		steps, episodes := 0, 0
		start := time.Now()
		for time.Since(start) < 2*time.Second {
			randomChoices(random, b, choices)
			if err := v.Step(choices, b); err != nil {
				t.Fatal(err)
			}
			steps += v.Envs()
			for _, done := range b.Done {
				episodes += int(done)
			}
		}
		elapsed := time.Since(start).Seconds()
		t.Logf("%-22s %8.0f decisions/s %6.1f episodes/s", setup.name, float64(steps)/elapsed, float64(episodes)/elapsed)
	}
}

func TestBotOpeningWinsAreRedealt(t *testing.T) {
	opponents := make([]Opponent, 64)
	for i := range opponents {
		opponents[i] = GreedyBot
	}
	v, err := New(generatedConfig(len(opponents), 1, opponents...))
	if err != nil {
		t.Fatal(err)
	}
	b := v.NewBatch()
	for range 60 {
		if err := v.Reset(b); err != nil {
			t.Fatal(err)
		}
		for i, count := range b.Counts {
			if count < 1 || b.Sides[i] < 0 {
				t.Fatalf("env %d starts without a pending decision", i)
			}
		}
	}
	// The greedy bot sometimes summons a unit and teleports it twice onto the
	// castle on the first turn; those games must be replaced, not handed over.
	if v.Forfeits() == 0 {
		t.Fatal("no opening win was redealt; the regression is no longer exercised")
	}
	t.Logf("%d of %d games were won by the bot before the first decision", v.Forfeits(), 60*len(opponents))
}

// Replays must rebuild through the same text commands the CLI and the game
// DLL accept, for the starter decks and for generated cards.
func TestReplaysRebuildTheGame(t *testing.T) {
	starter := Config{Envs: 6, Seed: 9, Opponents: []Opponent{SelfPlay, GreedyBot, RandomBot, SelfPlay, GreedyBot, RandomBot}}
	generated := generatedConfig(6, 9, starter.Opponents...)
	duel := generatedConfig(6, 9, starter.Opponents...)
	duel.Mode = maingame.Duel
	mixed := generatedConfig(6, 9, starter.Opponents...)
	mixed.Starter = []bool{true, false, false, true}
	for name, config := range map[string]Config{"starter": starter, "generated": generated, "duel": duel, "mixed": mixed} {
		t.Run(name, func(t *testing.T) {
			config.Record = true
			v, err := New(config)
			if err != nil {
				t.Fatal(err)
			}
			b := v.NewBatch()
			if err := v.Reset(b); err != nil {
				t.Fatal(err)
			}
			if _, err := v.Replay(0); err == nil {
				t.Fatal("a replay was returned before any game finished")
			}
			random := rand.New(rand.NewSource(4))
			choices := make([]int32, v.Envs())
			checked := 0
			for step := 0; step < 20000 && checked < 12; step++ {
				randomChoices(random, b, choices)
				if err := v.Step(choices, b); err != nil {
					t.Fatal(err)
				}
				for i, done := range b.Done {
					if done == 1 {
						replay, err := v.Replay(i)
						if err != nil {
							t.Fatal(err)
						}
						checkReplay(t, replay, int(b.Winners[i]), int(b.Lengths[i]))
						starterRow := config.Generation == nil || (i < len(config.Starter) && config.Starter[i])
						if (replay.Generation == nil) != starterRow {
							t.Fatalf("env %d dealt the wrong decks: starter %v, generation %v", i, starterRow, replay.Generation)
						}
						checked++
					}
				}
			}
			if checked < 12 {
				t.Fatalf("only %d games finished", checked)
			}
		})
	}
	if _, err := (&Vector{config: Config{}, envs: []*env{{}}}).Replay(0); err == nil {
		t.Fatal("a replay was returned without recording")
	}
}

func checkReplay(t *testing.T, replay Replay, winner, length int) {
	t.Helper()
	if replay.Winner != winner || len(replay.Commands) != length+2 {
		t.Fatalf("replay has winner %d and %d commands, want winner %d and %d decisions plus two leader picks",
			replay.Winner, len(replay.Commands), winner, length)
	}
	var data bytes.Buffer
	if err := replay.WriteFrames(&data); err != nil {
		t.Fatal(err)
	}
	frames, err := maingame.ReadReplay(&data)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != len(replay.Commands)+1 {
		t.Fatalf("%d frames for %d commands", len(frames), len(replay.Commands))
	}
	var last maingame.State
	if err := json.Unmarshal(frames[len(frames)-1].State, &last); err != nil {
		t.Fatal(err)
	}
	if got := last.Battle.Winner; got != winner && !(winner == 2 && got < 0) {
		t.Fatalf("the replay ends with winner %d, want %d", got, winner)
	}
}
