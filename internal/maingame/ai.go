package maingame

import "frontage/pkg"

func (g *Game) playNPC() error {
	for actions := 0; g.battle.winner == ongoing && g.battle.side() == 1 && g.mode == Story; actions++ {
		command := Command{Kind: "end"}
		if actions < 32 {
			command = g.battle.bestCommand()
		}
		next, err := g.battle.trial(command)
		if err != nil {
			return err
		}
		g.battle = next
	}
	return nil
}

func (b *battle) bestCommand() Command {
	side := b.side()
	best := Command{Kind: "end"}
	bestScore := b.score(side) + 0.001
	for _, c := range b.legal() {
		if c.Kind == "end" && b.goal != siege && b.goal != flag {
			continue
		}
		next, err := b.trial(c)
		if err != nil {
			continue
		}
		if c.Kind == "end" && next.winner != side {
			continue
		}
		if score := next.score(side); score > bestScore {
			best, bestScore = c, score
		}
	}
	return best
}

func (b *battle) score(side int) float64 {
	if b.winner == side {
		return 10000
	}
	if b.winner == 1-side {
		return -10000
	}
	if b.winner == draw {
		return 0
	}
	scores := [2]float64{}
	for owner := range scores {
		player := b.player(owner)
		total := 0
		for _, amount := range player.Materials() {
			total += amount
		}
		scores[owner] = float64(total)*0.8 + float64(len(player.Hand))*0.2
	}
	// Estimate at most three future payouts when comparing land with immediate actions.
	futurePayouts := min(3, (turnLimit-b.endedTurns)/2)
	var income [2]int
	for _, tile := range b.lands {
		income[tile.Side] += tile.Income
	}
	for owner, amount := range income {
		payouts := futurePayouts
		if limit := b.rules.IncomeTurnLimit; limit > 0 {
			payouts = min(payouts, max(0, limit-b.ownTurns[owner]))
		}
		scores[owner] += float64(amount*payouts) * 0.65
	}
	for y := range b.size() {
		for x := range b.size() {
			point := pkg.Point{X: x, Y: y}
			if w, ok := b.wall(point); ok {
				scores[w.side] += float64(w.hp) * 0.2
			}
			p := b.piece(point)
			if p == nil {
				continue
			}
			owner := b.owner(p)
			if b.isLeader(p) {
				scores[owner] += float64(p.HP()) * 1.3
				continue
			}
			goal := pkg.Point{X: b.size() / 2, Y: (b.size() - 1) * owner}
			if b.goal == siege || b.goal == flag {
				goal = b.castle(owner)
			} else if b.goal == eliminate && owner == 0 {
				goal = b.nearestEnemy(point, owner, goal)
			}
			distance := abs(x-goal.X) + abs(y-goal.Y)
			scores[owner] += 2 + float64(p.HP())*0.55 + float64(p.ATK())*0.8 - float64(distance)*0.65
			if (b.goal == siege || b.goal == flag) && point == goal {
				scores[owner] += 5
			}
		}
	}
	return scores[side] - scores[1-side]
}

func (b *battle) nearestEnemy(from pkg.Point, owner int, fallback pkg.Point) pkg.Point {
	distance := 2 * b.size()
	for _, column := range b.board.Entities() {
		for _, p := range column {
			if p == nil || b.owner(p) == owner {
				continue
			}
			to := p.Position()
			if d := abs(to.X-from.X) + abs(to.Y-from.Y); d < distance {
				fallback, distance = to, d
			}
		}
	}
	return fallback
}
