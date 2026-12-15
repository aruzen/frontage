package maingame

import (
	"fmt"
	"strconv"
	"strings"

	"frontage/pkg"
)

type Command struct {
	Kind   string
	Index  int // Zero-based hand, offer, or deck index.
	Skill  string
	Points []pkg.Point
}

func ParseCommand(text string) (Command, error) {
	fields := strings.Fields(strings.ToLower(text))
	if len(fields) == 0 {
		return Command{}, fmt.Errorf("操作を入力してください")
	}
	c := Command{Kind: fields[0]}
	args := fields[1:]
	switch c.Kind {
	case "leader", "reward", "buy", "remove", "play":
		if len(args) == 0 {
			return Command{}, fmt.Errorf("%s に番号を指定してください", c.Kind)
		}
		number, err := strconv.Atoi(args[0])
		if err != nil || number < 1 {
			return Command{}, fmt.Errorf("番号は1以上の整数で指定してください")
		}
		c.Index, args = number-1, args[1:]
		if c.Kind != "play" && len(args) != 0 {
			return Command{}, fmt.Errorf("%s に追加の引数は不要です", c.Kind)
		}
	case "skill":
		if len(args) != 2 && len(args) != 3 {
			return Command{}, fmt.Errorf("skill 発動元 スキル名 [対象] の形式で指定してください")
		}
		c.Skill = args[1]
		args = append(args[:1], args[2:]...)
	case "move", "attack":
		if len(args) != 2 {
			return Command{}, fmt.Errorf("%s に出発点と対象を指定してください", c.Kind)
		}
	case "end", "skip", "merchant", "pray", "leave":
		if len(args) != 0 {
			return Command{}, fmt.Errorf("%s に引数は不要です", c.Kind)
		}
	default:
		return Command{}, fmt.Errorf("不明な操作です")
	}
	if len(args) > 2 {
		return Command{}, fmt.Errorf("操作に指定できる座標は2つまでです")
	}
	for _, arg := range args {
		if len(arg) != 2 || arg[0] < 'a' || arg[0] > 'g' || arg[1] < '1' || arg[1] > '7' {
			return Command{}, fmt.Errorf("不正な座標 %q", arg)
		}
		c.Points = append(c.Points, pkg.Point{X: int(arg[0] - 'a'), Y: int(arg[1] - '1')})
	}
	return c, nil
}

func PointName(p pkg.Point) string { return fmt.Sprintf("%c%d", 'A'+p.X, p.Y+1) }

func (c Command) String() string {
	parts := []string{c.Kind}
	switch c.Kind {
	case "play", "leader", "reward", "buy", "remove":
		parts = append(parts, strconv.Itoa(c.Index+1))
	}
	for i, p := range c.Points {
		parts = append(parts, PointName(p))
		if c.Kind == "skill" && i == 0 {
			parts = append(parts, c.Skill)
		}
	}
	return strings.Join(parts, " ")
}
