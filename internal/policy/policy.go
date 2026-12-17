// Package policy runs the trained Frontage policy network in pure Go, so the
// game can pick commands with a released model (rl/models/<name>.safetensors)
// without Python. It mirrors rl/frontage_rl/model.py: a residual CNN over the
// board, a shared card encoder for the hand, and a score for every legal
// command built from its source and target cells, its card, and its kind.
package policy

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"

	"frontage/internal/maingame"
)

// MaxActions caps the commands scored for one decision, as in training: the
// first MaxActions-1 legal commands and "end" are kept.
const MaxActions = 256

const (
	cells     = maingame.ObsCells
	boardSide = maingame.ObsWidth
	kinds     = 5
	slots     = 4
)

// Net is a loaded policy network. It is read-only and safe for concurrent use.
type Net struct {
	Mode   maingame.Mode
	Width  int
	Blocks int

	globalIn, cardIn, summary, valueHead, actionOut [2]linear
	stem                                            conv
	context, actionContext                          linear
	blocks                                          [][2]conv
	sourceIn, targetIn, cardProj                    linear
	kind, skillSlot                                 []float32 // embeddings, rows of Width
	nullCell, nullCard                              []float32
}

type linear struct {
	in, out int
	w       []float32 // out rows of in
	b       []float32 // nil without bias
}

// apply writes w*x+b into out.
func (l *linear) apply(x, out []float32) {
	for o := range l.out {
		row := l.w[o*l.in : (o+1)*l.in]
		var sum float32
		for i, v := range row {
			sum += v * x[i]
		}
		if l.b != nil {
			sum += l.b[o]
		}
		out[o] = sum
	}
}

type conv struct {
	in, out int
	w       []float32 // out, in, 3, 3
	b       []float32
}

// apply runs a 3x3 convolution with zero padding over a 7x7 board, from
// in channels of x to out channels of out.
func (c *conv) apply(x, out []float32) {
	// im2col: col[(i*9+k)*cells + p] is input channel i at cell p shifted by kernel offset k.
	col := make([]float32, c.in*9*cells)
	for i := range c.in {
		plane := x[i*cells : (i+1)*cells]
		for k := range 9 {
			dy, dx := k/3-1, k%3-1
			dst := col[(i*9+k)*cells : (i*9+k+1)*cells]
			for y := range boardSide {
				sy := y + dy
				if sy < 0 || sy >= boardSide {
					continue
				}
				for xx := range boardSide {
					sx := xx + dx
					if sx < 0 || sx >= boardSide {
						continue
					}
					dst[y*boardSide+xx] = plane[sy*boardSide+sx]
				}
			}
		}
	}
	parallel(c.out, func(o int) {
		dst := out[o*cells : (o+1)*cells]
		for p := range dst {
			dst[p] = c.b[o]
		}
		weights := c.w[o*c.in*9 : (o+1)*c.in*9]
		for k, wv := range weights {
			if wv == 0 {
				continue
			}
			src := col[k*cells : (k+1)*cells]
			for p, v := range src {
				dst[p] += wv * v
			}
		}
	})
}

// parallel runs work(0..n-1) on all processors.
func parallel(n int, work func(int)) {
	workers := min(runtime.GOMAXPROCS(0), n)
	if workers <= 1 {
		for i := range n {
			work(i)
		}
		return
	}
	var group sync.WaitGroup
	chunk := (n + workers - 1) / workers
	for start := 0; start < n; start += chunk {
		group.Add(1)
		go func(start, end int) {
			defer group.Done()
			for i := start; i < end; i++ {
				work(i)
			}
		}(start, min(n, start+chunk))
	}
	group.Wait()
}

func relu(x []float32) {
	for i, v := range x {
		if v < 0 {
			x[i] = 0
		}
	}
}

// Load reads a model written by rl/frontage_rl/release.py.
func Load(path string) (*Net, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return Read(file)
}

type tensorInfo struct {
	Dtype   string   `json:"dtype"`
	Shape   []int    `json:"shape"`
	Offsets [2]int64 `json:"data_offsets"`
}

// Read parses a model in the safetensors format.
func Read(r io.Reader) (*Net, error) {
	var size uint64
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, fmt.Errorf("model header: %w", err)
	}
	if size > 1<<24 {
		return nil, errors.New("model header is too large")
	}
	header := make([]byte, size)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, fmt.Errorf("model header: %w", err)
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(header, &entries); err != nil {
		return nil, fmt.Errorf("model header: %w", err)
	}
	var meta map[string]string
	if raw, ok := entries["__metadata__"]; ok {
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, fmt.Errorf("model metadata: %w", err)
		}
		delete(entries, "__metadata__")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	tensors := make(map[string]tensorInfo, len(entries))
	for name, raw := range entries {
		var info tensorInfo
		if err := json.Unmarshal(raw, &info); err != nil {
			return nil, fmt.Errorf("tensor %s: %w", name, err)
		}
		if info.Dtype != "F32" || info.Offsets[0] < 0 || info.Offsets[1] > int64(len(data)) || info.Offsets[0] > info.Offsets[1] {
			return nil, fmt.Errorf("tensor %s: unsupported dtype %s or bad offsets", name, info.Dtype)
		}
		tensors[name] = info
	}
	l := loader{tensors: tensors, data: data}
	n := &Net{Mode: maingame.Mode(meta["mode"])}
	if n.Width, err = strconv.Atoi(meta["width"]); err != nil {
		return nil, fmt.Errorf("model width: %w", err)
	}
	if n.Blocks, err = strconv.Atoi(meta["blocks"]); err != nil {
		return nil, fmt.Errorf("model blocks: %w", err)
	}
	if err := checkLayout(meta["layout"]); err != nil {
		return nil, err
	}
	w := n.Width
	n.globalIn = l.mlp("global_in", maingame.ObsGlobalSize, w, w)
	n.cardIn = l.mlp("card_in", maingame.ObsCardSize, w, w)
	n.stem = l.conv("stem", maingame.ObsBoardChannels, w)
	n.context = l.linear("context", 3*w, w, true)
	for i := range n.Blocks {
		n.blocks = append(n.blocks, [2]conv{l.conv(fmt.Sprintf("blocks.%d.conv1", i), w, w), l.conv(fmt.Sprintf("blocks.%d.conv2", i), w, w)})
	}
	n.summary = l.mlp("summary", 4*w, w, w)
	n.valueHead = l.mlp("value_head", w, w, 1)
	n.kind = l.tensor("kind.weight", kinds, w)
	n.skillSlot = l.tensor("skill_slot.weight", slots, w)
	n.nullCell = l.tensor("null_cell", w)
	n.nullCard = l.tensor("null_card", w)
	n.sourceIn = l.linear("source_in", w, w, false)
	n.targetIn = l.linear("target_in", w, w, false)
	n.cardProj = l.linear("card_proj", w, w, false)
	n.actionContext = l.linear("action_context", w, w, true)
	n.actionOut = l.mlp("action_out", w, w, 1)
	if l.err != nil {
		return nil, l.err
	}
	return n, nil
}

func checkLayout(raw string) error {
	var got struct {
		Channels     int `json:"channels"`
		Width        int `json:"width"`
		GlobalSize   int `json:"global_size"`
		HandSlots    int `json:"hand_slots"`
		CardSize     int `json:"card_size"`
		ActionFields int `json:"action_fields"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return fmt.Errorf("model layout: %w", err)
	}
	if got.Channels != maingame.ObsBoardChannels || got.Width*got.Width != maingame.ObsCells || got.Width != boardSide ||
		got.GlobalSize != maingame.ObsGlobalSize || got.HandSlots != maingame.ObsHandSlots ||
		got.CardSize != maingame.ObsCardSize || got.ActionFields != maingame.ObsActionFields {
		return fmt.Errorf("the model was trained on observation layout %s, the game now writes %d board channels, "+
			"%d global, %d hand slots of %d, and %d command fields", raw, maingame.ObsBoardChannels,
			maingame.ObsGlobalSize, maingame.ObsHandSlots, maingame.ObsCardSize, maingame.ObsActionFields)
	}
	return nil
}

type loader struct {
	tensors map[string]tensorInfo
	data    []byte
	err     error
}

func (l *loader) tensor(name string, shape ...int) []float32 {
	if l.err != nil {
		return nil
	}
	info, ok := l.tensors[name]
	if !ok {
		l.err = fmt.Errorf("the model has no tensor %s", name)
		return nil
	}
	size := 1
	for _, d := range shape {
		size *= d
	}
	got := 1
	for _, d := range info.Shape {
		got *= d
	}
	if got != size || int(info.Offsets[1]-info.Offsets[0]) != 4*size {
		l.err = fmt.Errorf("tensor %s has shape %v, expected %v", name, info.Shape, shape)
		return nil
	}
	raw := l.data[info.Offsets[0]:info.Offsets[1]]
	out := make([]float32, size)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
	}
	return out
}

func (l *loader) linear(name string, in, out int, bias bool) linear {
	layer := linear{in: in, out: out, w: l.tensor(name+".weight", out, in)}
	if bias {
		layer.b = l.tensor(name+".bias", out)
	}
	return layer
}

// mlp loads a Linear, ReLU, Linear stack.
func (l *loader) mlp(name string, in, hidden, out int) [2]linear {
	return [2]linear{l.linear(name+".0", in, hidden, true), l.linear(name+".2", hidden, out, true)}
}

func (l *loader) conv(name string, in, out int) conv {
	return conv{in: in, out: out, w: l.tensor(name+".weight", out, in, 3, 3), b: l.tensor(name+".bias", out)}
}

func runMLP(m [2]linear, x []float32) []float32 {
	hidden := make([]float32, m[0].out)
	m[0].apply(x, hidden)
	relu(hidden)
	out := make([]float32, m[1].out)
	m[1].apply(hidden, out)
	return out
}

// Evaluate scores count commands for one observation, laid out as Game.Observe
// and Game.EncodeCommand write them (actions holds count rows of
// ObsActionFields). It returns one logit per command and the value head's
// estimate for the side to act, which leaves out the training's shaping
// potential.
func (n *Net) Evaluate(board, global, hand []float32, actions []int32, count int) ([]float32, float32, error) {
	w := n.Width
	if len(board) != maingame.ObsBoardChannels*cells || len(global) != maingame.ObsGlobalSize ||
		len(hand) != maingame.ObsHandSlots*maingame.ObsCardSize || len(actions) < count*maingame.ObsActionFields {
		return nil, 0, errors.New("observation buffers do not match the layout")
	}
	g := runMLP(n.globalIn, global)
	cards := make([][]float32, maingame.ObsHandSlots)
	handMean := make([]float32, w)
	handMax := make([]float32, w)
	held := 0
	for s := range cards {
		card := hand[s*maingame.ObsCardSize : (s+1)*maingame.ObsCardSize]
		cards[s] = runMLP(n.cardIn, card)
		if card[0] <= 0.5 {
			continue
		}
		for j, v := range cards[s] {
			handMean[j] += v
			if held == 0 || v > handMax[j] {
				handMax[j] = v
			}
		}
		held++
	}
	for j := range handMean {
		handMean[j] /= float32(max(1, held))
	}

	x := make([]float32, w*cells)
	n.stem.apply(board, x)
	ctx := make([]float32, w)
	n.context.apply(concat(g, handMean, handMax), ctx)
	for c := range w {
		plane := x[c*cells : (c+1)*cells]
		for p := range plane {
			plane[p] += ctx[c]
		}
	}
	relu(x)
	inner := make([]float32, w*cells)
	residual := make([]float32, w*cells)
	for _, block := range n.blocks {
		block[0].apply(x, inner)
		relu(inner)
		block[1].apply(inner, residual)
		for i := range x {
			x[i] += residual[i]
		}
		relu(x)
	}
	// cellFeatures[p] is the feature vector of cell p; p == cells is the null cell.
	cellFeatures := make([][]float32, cells+1)
	mean := make([]float32, w)
	maxima := make([]float32, w)
	for p := range cells {
		cellFeatures[p] = make([]float32, w)
		for c := range w {
			v := x[c*cells+p]
			cellFeatures[p][c] = v
			mean[c] += v / cells
			if p == 0 || v > maxima[c] {
				maxima[c] = v
			}
		}
	}
	cellFeatures[cells] = n.nullCell
	summary := runMLP(n.summary, concat(mean, maxima, g, handMean))
	value := runMLP(n.valueHead, summary)[0]

	project := func(l *linear, rows [][]float32) [][]float32 {
		out := make([][]float32, len(rows))
		for i, row := range rows {
			out[i] = make([]float32, w)
			l.apply(row, out[i])
		}
		return out
	}
	sources := project(&n.sourceIn, cellFeatures)
	targets := project(&n.targetIn, cellFeatures)
	cardsOut := project(&n.cardProj, append(append([][]float32(nil), cards...), n.nullCard))
	actionCtx := make([]float32, w)
	n.actionContext.apply(summary, actionCtx)

	logits := make([]float32, count)
	parallel(count, func(a int) {
		fields := actions[a*maingame.ObsActionFields : (a+1)*maingame.ObsActionFields]
		pick := func(index int32, null int) int {
			if index < 0 {
				return null
			}
			return int(index)
		}
		kind := min(max(int(fields[0]), 0), kinds-1)
		slot := min(max(int(fields[4])+1, 0), slots-1)
		src, dst := sources[pick(fields[2], cells)], targets[pick(fields[3], cells)]
		card := cardsOut[pick(fields[1], maingame.ObsHandSlots)]
		hidden := make([]float32, w)
		for j := range hidden {
			hidden[j] = src[j] + dst[j] + card[j] + n.kind[kind*w+j] + n.skillSlot[slot*w+j] + actionCtx[j]
		}
		relu(hidden)
		logits[a] = runMLP(n.actionOut, hidden)[0]
	})
	return logits, value, nil
}

func concat(parts ...[]float32) []float32 {
	var out []float32
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// Decision is the network's view of one position.
type Decision struct {
	Legal  []maingame.Command // the commands it scored, "end" last
	Logits []float32
	Value  float32
	Best   int // index into Legal of the highest logit
}

// Decide scores the legal commands of the side to act in a battle.
func (n *Net) Decide(game *maingame.Game) (Decision, error) {
	if game.ActiveSide() < 0 {
		return Decision{}, errors.New("no battle decision is pending")
	}
	legal := game.LegalCommands()
	if len(legal) == 0 {
		return Decision{}, errors.New("no legal command")
	}
	if len(legal) > MaxActions {
		end := legal[len(legal)-1]
		legal = append(legal[:MaxActions-1:MaxActions-1], end)
	}
	board := make([]float32, maingame.ObsBoardChannels*cells)
	global := make([]float32, maingame.ObsGlobalSize)
	hand := make([]float32, maingame.ObsHandSlots*maingame.ObsCardSize)
	game.Observe(legal, board, global, hand)
	actions := make([]int32, len(legal)*maingame.ObsActionFields)
	for k, c := range legal {
		game.EncodeCommand(c, actions[k*maingame.ObsActionFields:(k+1)*maingame.ObsActionFields])
	}
	logits, value, err := n.Evaluate(board, global, hand, actions, len(legal))
	if err != nil {
		return Decision{}, err
	}
	best := 0
	for k, v := range logits {
		if v > logits[best] {
			best = k
		}
	}
	return Decision{Legal: legal, Logits: logits, Value: value, Best: best}, nil
}

// Choose returns the command the network rates highest, as the released
// models were evaluated. The game must be in the mode the model learned (Mode).
func (n *Net) Choose(game *maingame.Game) (maingame.Command, error) {
	d, err := n.Decide(game)
	if err != nil {
		return maingame.Command{}, err
	}
	return d.Legal[d.Best], nil
}
