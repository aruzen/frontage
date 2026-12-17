// Package rlenv runs batches of two-player battles, such as CTF or the leader
// duel, for reinforcement learning. Every
// observation is encoded from the side that must act, and both sides can be
// driven by the caller or one side by a built-in opponent.
package rlenv

import (
	"errors"
	"fmt"
	"io"
	"math/rand"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"frontage/internal/maingame"
)

// Opponent selects who plays the side the caller does not control.
type Opponent int32

const (
	// SelfPlay leaves both sides to the caller.
	SelfPlay Opponent = iota
	// GreedyBot plays one random side with the game's one-ply heuristic.
	GreedyBot
	// RandomBot plays one random side with uniformly random legal commands.
	RandomBot
)

const (
	BoardSize     = maingame.ObsBoardChannels * maingame.ObsCells
	GlobalSize    = maingame.ObsGlobalSize
	HandSize      = maingame.ObsHandSlots * maingame.ObsCardSize
	ActionFields  = maingame.ObsActionFields
	botTurnLimit  = 32
	defaultCap    = 256
	defaultLength = 3000
)

// Config describes a batch of environments.
type Config struct {
	Envs int   `json:"envs"`
	Seed int64 `json:"seed"`
	// Mode is a two-player mode such as ctf or duel. Empty uses ctf.
	Mode maingame.Mode `json:"mode"`
	// Generation deals generated training decks. Nil uses the starter decks.
	Generation *maingame.CardGeneration `json:"generation"`
	// Opponents sets each environment's initial opponent. Missing entries use SelfPlay.
	Opponents []Opponent `json:"opponents"`
	// MaxActions caps the commands in one observation. The end command is always kept.
	MaxActions int `json:"max_actions"`
	// MaxDecisions ends an episode as a draw after this many commands.
	MaxDecisions int `json:"max_decisions"`
	Workers      int `json:"workers"`
	// Record keeps each environment's last finished game for Replay.
	Record bool `json:"record"`
	// Leaders fixes each environment's leader picks as {P1, P2} indexes into
	// the leader choices, so the starter decks of those leaders meet. Missing
	// entries pick both leaders at random.
	Leaders [][2]int `json:"leaders"`
	// Starter deals the starter decks to these environments even when
	// Generation is set, so training can mix both. Missing entries use Generation.
	Starter []bool `json:"starter"`
}

// Replay lists every command of a finished game, both sides and the leader
// picks included. Creating a Mode game with Seed and Generation's rules (the
// starter decks when it is nil) and executing Commands in order rebuilds it.
type Replay struct {
	Mode       maingame.Mode
	Seed       int64
	Generation *maingame.CardGeneration
	// Winner is 0 or 1, or 2 for a draw, including a game cut at MaxDecisions.
	Winner   int
	Commands []string
}

// WriteFrames rebuilds the game and writes it in the frontage-replay JSON Lines
// format, the one the CLI's -record and the game DLL's FrontageGetGameReplay
// produce, so the CLI and the frontend can play it back.
func (r Replay) WriteFrames(w io.Writer) error {
	game, err := maingame.NewWithRules(r.Mode, r.Seed, maingame.Rules{CardGeneration: r.Generation})
	if err != nil {
		return err
	}
	recorder, err := maingame.NewReplayRecorder(w, game.Status().State)
	if err != nil {
		return err
	}
	for k, command := range r.Commands {
		response := game.Execute(command)
		if !response.OK {
			return fmt.Errorf("replay command %d %q was rejected: %s", k, command, response.Error)
		}
		if err := recorder.Record(command, response.State); err != nil {
			return err
		}
	}
	return nil
}

// Batch holds one row per environment. Step fills every slice; Done, Winners,
// and Lengths describe an episode that ended during that step, after which the
// row already holds the first observation of the next episode.
type Batch struct {
	Board      []float32 // Envs * BoardSize
	Global     []float32 // Envs * GlobalSize
	Hand       []float32 // Envs * HandSize
	Actions    []int32   // Envs * MaxActions * ActionFields
	Counts     []int32   // legal commands per row
	Sides      []int32   // acting side per row
	Potentials []float32 // heuristic score for the acting side
	Done       []uint8
	Winners    []int32 // 0 or 1, 2 for a draw, -1 when the row did not finish
	Lengths    []int32 // commands in the finished episode, both sides included
}

type env struct {
	game      *maingame.Game
	legal     []maingame.Command
	random    *rand.Rand
	rules     maingame.Rules
	mode      maingame.Mode
	truncated bool
	opponent  Opponent
	next      Opponent
	botSide   int
	decisions int
	forfeits  int // games the bot won before the caller's first decision
	record    bool
	seed      int64
	leaders   *[2]int // fixed leader picks, nil for random ones
	finished  bool    // a sandbox row whose game ended or was never started
	history   []string
	replay    *Replay // the last finished game when recording
}

// Vector steps many environments in parallel.
type Vector struct {
	config    Config
	envs      []*env
	overflows atomic.Int64
	sandbox   bool // made by Fork: no opponents, no new games, and -1 skips a row
}

// New creates the environments. Call Reset before the first Step.
func New(config Config) (*Vector, error) {
	if config.Envs <= 0 {
		return nil, errors.New("envs must be positive")
	}
	if config.MaxActions == 0 {
		config.MaxActions = defaultCap
	}
	if config.MaxActions < 2 {
		return nil, errors.New("max_actions must be at least 2")
	}
	if config.MaxDecisions == 0 {
		config.MaxDecisions = defaultLength
	}
	if config.Workers <= 0 {
		config.Workers = runtime.GOMAXPROCS(0)
	}
	if config.Mode == "" {
		config.Mode = maingame.CTF
	}
	if config.Mode == maingame.Story {
		return nil, errors.New("story is not a two-player mode")
	}
	rules := maingame.Rules{CardGeneration: config.Generation}
	game, err := maingame.NewWithRules(config.Mode, 0, rules)
	if err != nil {
		return nil, err
	}
	choices := len(game.LegalCommands())
	v := &Vector{config: config, envs: make([]*env, config.Envs)}
	for i := range v.envs {
		e := &env{random: rand.New(rand.NewSource(config.Seed + int64(i)*1_000_003)), rules: rules, mode: config.Mode, record: config.Record}
		if i < len(config.Opponents) {
			if err := validOpponent(config.Opponents[i]); err != nil {
				return nil, err
			}
			e.next = config.Opponents[i]
		}
		if i < len(config.Leaders) {
			for _, leader := range config.Leaders[i] {
				if leader < 0 || leader >= choices {
					return nil, fmt.Errorf("env %d: leader %d is not one of the %d choices", i, leader, choices)
				}
			}
			e.leaders = &config.Leaders[i]
		}
		if i < len(config.Starter) && config.Starter[i] {
			e.rules.CardGeneration = nil
		}
		v.envs[i] = e
	}
	return v, nil
}

func validOpponent(o Opponent) error {
	if o < SelfPlay || o > RandomBot {
		return fmt.Errorf("unknown opponent %d", o)
	}
	return nil
}

// Envs reports the number of environments.
func (v *Vector) Envs() int { return len(v.envs) }

// MaxActions reports the per-row command capacity of Batch.Actions.
func (v *Vector) MaxActions() int { return v.config.MaxActions }

// Overflows counts observations whose legal commands exceeded MaxActions.
func (v *Vector) Overflows() int64 { return v.overflows.Load() }

// Forfeits counts games the bot won before the caller's first decision. Reset
// replaces those games, so they never reach a batch. Do not call it during Step.
func (v *Vector) Forfeits() int {
	total := 0
	for _, e := range v.envs {
		total += e.forfeits
	}
	return total
}

// SetOpponent takes effect when the environment's current episode ends.
func (v *Vector) SetOpponent(index int, o Opponent) error {
	if index < 0 || index >= len(v.envs) {
		return fmt.Errorf("env %d is out of range", index)
	}
	if err := validOpponent(o); err != nil {
		return err
	}
	v.envs[index].next = o
	return nil
}

// NewBatch allocates Go-owned buffers sized for this vector.
func (v *Vector) NewBatch() *Batch {
	n := len(v.envs)
	return &Batch{
		Board: make([]float32, n*BoardSize), Global: make([]float32, n*GlobalSize), Hand: make([]float32, n*HandSize),
		Actions: make([]int32, n*v.config.MaxActions*ActionFields), Counts: make([]int32, n), Sides: make([]int32, n),
		Potentials: make([]float32, n), Done: make([]uint8, n), Winners: make([]int32, n), Lengths: make([]int32, n),
	}
}

func (v *Vector) checkBatch(b *Batch) error {
	n := len(v.envs)
	if len(b.Board) < n*BoardSize || len(b.Global) < n*GlobalSize || len(b.Hand) < n*HandSize ||
		len(b.Actions) < n*v.config.MaxActions*ActionFields || len(b.Counts) < n || len(b.Sides) < n ||
		len(b.Potentials) < n || len(b.Done) < n || len(b.Winners) < n || len(b.Lengths) < n {
		return errors.New("batch buffers are too small")
	}
	return nil
}

// Reset starts a new episode in every environment and writes the observations.
func (v *Vector) Reset(b *Batch) error {
	if err := v.checkBatch(b); err != nil {
		return err
	}
	return v.parallel(func(i int) error {
		if err := v.envs[i].reset(v.config.MaxActions); err != nil {
			return err
		}
		b.Done[i], b.Winners[i], b.Lengths[i] = 0, -1, 0
		v.observe(i, b)
		return nil
	})
}

// Step applies one chosen legal command index per environment.
func (v *Vector) Step(choices []int32, b *Batch) error {
	if err := v.checkBatch(b); err != nil {
		return err
	}
	if len(choices) < len(v.envs) {
		return errors.New("one choice per environment is required")
	}
	if v.sandbox {
		return v.stepSandbox(choices, b)
	}
	for i, e := range v.envs {
		if e.game == nil {
			return errors.New("call Reset before Step")
		}
		if choice := int(choices[i]); choice < 0 || choice >= len(e.legal) {
			return fmt.Errorf("env %d: choice %d is not one of %d legal commands", i, choice, len(e.legal))
		}
	}
	return v.parallel(func(i int) error {
		done, winner, length, err := v.envs[i].step(int(choices[i]), v.config)
		if err != nil {
			return fmt.Errorf("env %d: %w", i, err)
		}
		b.Done[i], b.Winners[i], b.Lengths[i] = 0, -1, 0
		if done {
			b.Done[i], b.Winners[i], b.Lengths[i] = 1, int32(winner), int32(length)
		}
		v.observe(i, b)
		return nil
	})
}

// Replay returns the last game that finished in an environment. It needs
// Config.Record. Do not call it during Step.
func (v *Vector) Replay(index int) (Replay, error) {
	if index < 0 || index >= len(v.envs) {
		return Replay{}, fmt.Errorf("env %d is out of range", index)
	}
	if !v.config.Record {
		return Replay{}, errors.New("replays need record in the config")
	}
	if v.envs[index].replay == nil {
		return Replay{}, fmt.Errorf("env %d has not finished a game yet", index)
	}
	return *v.envs[index].replay, nil
}

// Describe returns the environment's current game state and legal commands.
func (v *Vector) Describe(index int) (maingame.Response, []string, error) {
	if index < 0 || index >= len(v.envs) || v.envs[index].game == nil {
		return maingame.Response{}, nil, fmt.Errorf("env %d is not running", index)
	}
	e := v.envs[index]
	legal := make([]string, len(e.legal))
	for i, c := range e.legal {
		legal[i] = c.String()
	}
	return e.game.Status(), legal, nil
}

func (v *Vector) observe(i int, b *Batch) {
	e := v.envs[i]
	if e.truncated {
		v.overflows.Add(1)
	}
	e.game.Observe(e.legal, b.Board[i*BoardSize:(i+1)*BoardSize], b.Global[i*GlobalSize:(i+1)*GlobalSize], b.Hand[i*HandSize:(i+1)*HandSize])
	row := v.config.MaxActions * ActionFields
	actions := b.Actions[i*row : (i+1)*row]
	for k, c := range e.legal {
		e.game.EncodeCommand(c, actions[k*ActionFields:(k+1)*ActionFields])
	}
	for k := len(e.legal) * ActionFields; k < row; k++ {
		actions[k] = -1
	}
	side := e.game.ActiveSide()
	b.Counts[i], b.Sides[i], b.Potentials[i] = int32(len(e.legal)), int32(side), float32(e.game.Score(side))
}

func (v *Vector) parallel(work func(int) error) error {
	var next atomic.Int64
	var failure error
	var once sync.Once
	var group sync.WaitGroup
	for range min(v.config.Workers, len(v.envs)) {
		group.Add(1)
		go func() {
			defer group.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(v.envs) {
					return
				}
				if err := work(i); err != nil {
					once.Do(func() { failure = err })
				}
			}
		}()
	}
	group.Wait()
	return failure
}

// A bot that moves first can win before the caller decides anything, for
// example by summoning a unit and teleporting it twice onto the CTF castle.
// Those games teach the caller nothing, so reset deals another one.
const resetAttempts = 100

func (e *env) reset(maxActions int) error {
	for range resetAttempts {
		e.seed = e.random.Int63()
		game, err := maingame.NewWithRules(e.mode, e.seed, e.rules)
		if err != nil {
			return err
		}
		e.game, e.history = game, e.history[:0]
		for side := range 2 {
			leaders := game.LegalCommands()
			var pick int
			if e.leaders != nil {
				pick = e.leaders[side]
			} else {
				pick = e.random.Intn(len(leaders))
			}
			if err := e.apply(leaders[pick]); err != nil {
				return err
			}
		}
		e.opponent, e.botSide, e.decisions = e.next, e.random.Intn(2), 0
		if err := e.playBot(); err != nil {
			return err
		}
		if e.game.Winner() < 0 {
			return e.refresh(maxActions)
		}
		e.forfeits++
	}
	return fmt.Errorf("the opponent won before the first decision in %d games in a row", resetAttempts)
}

func (e *env) apply(command maingame.Command) error {
	if err := e.game.Apply(command); err != nil {
		return err
	}
	if e.record {
		e.history = append(e.history, command.String())
	}
	return nil
}

func (e *env) step(choice int, config Config) (bool, int, int, error) {
	if err := e.apply(e.legal[choice]); err != nil {
		return false, 0, 0, fmt.Errorf("legal command %s failed: %w", e.legal[choice], err)
	}
	e.decisions++
	if err := e.playBot(); err != nil {
		return false, 0, 0, err
	}
	if winner := e.game.Winner(); winner >= 0 || e.decisions >= config.MaxDecisions {
		if winner < 0 {
			winner = 2
		}
		if e.record {
			e.replay = &Replay{Mode: e.mode, Seed: e.seed, Generation: e.rules.CardGeneration,
				Winner: winner, Commands: slices.Clone(e.history)}
		}
		length := e.decisions
		return true, winner, length, e.reset(config.MaxActions)
	}
	return false, 0, 0, e.refresh(config.MaxActions)
}

// playBot lets the built-in opponent act until the caller's side is to move.
func (e *env) playBot() error {
	if e.opponent == SelfPlay {
		return nil
	}
	for actions := 0; e.game.Winner() < 0 && e.game.ActiveSide() == e.botSide; actions++ {
		command := maingame.Command{Kind: "end"}
		if actions < botTurnLimit {
			if e.opponent == GreedyBot {
				command = e.game.GreedyCommand()
			} else {
				legal := e.game.LegalCommands()
				command = legal[e.random.Intn(len(legal))]
			}
		}
		if err := e.apply(command); err != nil {
			return fmt.Errorf("opponent command %s failed: %w", command, err)
		}
		e.decisions++
	}
	return nil
}

func (e *env) refresh(maxActions int) error {
	e.legal = e.game.LegalCommands()
	if e.game.ActiveSide() < 0 || len(e.legal) == 0 {
		return fmt.Errorf("no decision is pending (winner %d after %d commands)", e.game.Winner(), e.decisions)
	}
	e.truncated = len(e.legal) > maxActions
	if e.truncated {
		end := e.legal[len(e.legal)-1]
		e.legal = append(e.legal[:maxActions-1:maxActions-1], end)
	}
	return nil
}
