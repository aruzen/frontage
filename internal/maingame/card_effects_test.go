package maingame

import (
	"slices"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

func TestFactionCompositeCardsUseTheirEffects(t *testing.T) {
	from := pkg.Point{X: 1, Y: 4}
	to := pkg.Point{X: 1, Y: 3}
	core := pkg.Point{X: 2, Y: 4}
	for i, leader := range leaderDefinitions {
		def := cardDefinitions[factionCards[leader.material][4].Key]
		t.Run(def.Key, func(t *testing.T) {
			b := leaderBattle(i)
			b.setSupply(0, maxSupply)
			b.player(0).Hand = model.Cards{makeCard(def.Key)}
			b.player(0).MainDeck = model.Cards{makeCard(landKey(leader.material)), makeCard(landKey(leader.material))}
			b.piece(core).(model.MutablePiece).SetHP(8)
			addBattleUnit(b, 0, "aether_warden", from)

			// The fixture selects the target type specified by this card's recipe.
			c := Command{Kind: "play", Points: []pkg.Point{to}}
			pieceSide := 0
			if def.hasEffect(dealDamage) {
				pieceSide = 1
			}
			if def.hasEffect(movePiece) {
				c.Points = []pkg.Point{from, to}
			} else {
				addBattleUnit(b, pieceSide, "aether_warden", to)
			}
			unit := b.piece(c.Points[0]).(model.MutablePiece)
			unit.SetUsedActionCost(1)
			if pieceSide == 0 {
				unit.SetHP(1)
			}
			if !slices.ContainsFunc(b.legal(), func(legal Command) bool { return legal.String() == c.String() }) {
				t.Fatalf("%s was absent from legal commands", c.String())
			}
			view := b.view().Hand[0]
			if !slices.Equal(view.Effects, def.effects) {
				t.Fatal("the card view lost its ordered effect definitions")
			}
			wantHP, wantCore, wantAttack, wantUsed, wantDraw := unit.HP(), 8, unit.ATK(), 1, 0
			for _, step := range def.effects {
				switch step.Effect {
				case dealDamage:
					wantHP -= step.Amount
				case healPiece:
					if step.Target == ownCore {
						wantCore = min(leaderHP, wantCore+step.Amount)
					} else {
						wantHP = min(unit.MaxHP(), wantHP+step.Amount)
					}
				case increaseATK:
					wantAttack += step.Amount
				case refreshUnit:
					wantUsed = 0
				case drawCards:
					wantDraw += step.Amount
				}
			}

			next := battleStep(t, b, c.String())
			if next.supply(0) != maxSupply-def.materialCost[leader.material] || len(next.player(0).Graveyard) != 1 ||
				len(next.player(0).Hand) != wantDraw || len(next.player(0).MainDeck) != 2-wantDraw {
				t.Fatal("the card did not spend its cost, enter the graveyard, and draw the expected cards")
			}
			if next.piece(core).HP() != wantCore {
				t.Fatalf("core HP = %d, want %d", next.piece(core).HP(), wantCore)
			}
			piece := next.piece(to)
			if wantHP <= 0 {
				if piece != nil {
					t.Fatal("lethal card effect left the enemy on the board")
				}
			} else if piece == nil || piece.Id() != unit.Id() || piece.HP() != wantHP ||
				piece.ATK() != wantAttack || piece.UsedActionCost() != wantUsed {
				t.Fatalf("card did not apply the expected effects to its target: %+v", piece)
			}
			if b.supply(0) != maxSupply || len(b.player(0).Hand) != 1 || len(b.player(0).MainDeck) != 2 {
				t.Fatal("trying a composite card changed the original battle")
			}
		})
	}
}
