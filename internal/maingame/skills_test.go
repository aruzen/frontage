package maingame

import (
	"encoding/json"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

func TestUnitSkillDefinitionDrivesAIAndObservation(t *testing.T) {
	b := fixtureBattle(3, eliminate)
	from, to := pkg.Point{X: 0, Y: 1}, pkg.Point{}
	def := CardDefinition{Key: "test_unit", HP: 6, unitSkills: []skillDefinition{{
		ID: "test_strike", Timing: onActivate, Target: enemyTarget, MinRange: 1, MaxRange: 1,
		Effect: dealDamage, Amount: 4,
	}}}
	unit := model.NewBasePiece(uuid.New(), b.player(0), from, def.HP, 0, 0, nil, nil, def.skills()...)
	unit.SetLocalizeTag(pkg.LocalizeTag(def.Key))
	b.board.SetPiece(from, unit)
	addBattleUnit(b, 1, "aether_warden", to)
	raw, err := json.Marshal(b.view().Cells[3].Piece)
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		SkillDetails []struct {
			ID       string
			Timing   string
			Target   string
			Effect   string
			Amount   int
			MaxRange int `json:"max_range"`
		} `json:"skill_details"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if len(view.SkillDetails) != 1 {
		t.Fatalf("missing skill metadata: %s", raw)
	}
	if s := view.SkillDetails[0]; s.ID != "test_strike" || s.Timing != "active" ||
		s.Target != "enemy_piece_or_wall" || s.Effect != "damage" || s.Amount != 4 || s.MaxRange != 1 {
		t.Fatalf("unexpected skill metadata: %s", raw)
	}
	if got := b.bestCommand().String(); got != "skill A2 test_strike A1" {
		t.Fatalf("AI chose %s instead of the winning skill", got)
	}
	b = battleStep(t, b, "skill A2 test_strike A1")
	if b.winner != 0 {
		t.Fatal("skill definition did not resolve its damage")
	}
}

func TestTurnStartSkillCanHealAnAdjacentAlly(t *testing.T) {
	b := fixtureBattle(5, siege)
	from, to := pkg.Point{X: 1, Y: 4}, pkg.Point{X: 1, Y: 3}
	addBattleUnit(b, 0, "aether_warden", from)
	addBattleUnit(b, 0, "aether_warden", to)
	b.piece(from).(model.MutablePiece).AddSkill(skillDefinition{
		ID: "test_recovery", Timing: onTurnStart, Target: allyUnit, MinRange: 1, MaxRange: 1,
		Effect: healPiece, Amount: 2, Condition: injured,
	})
	b.piece(from).(model.MutablePiece).SetHP(1)
	b.piece(to).(model.MutablePiece).SetHP(1)
	if err := b.startTurn(); err != nil {
		t.Fatal(err)
	}
	if b.piece(from).HP() != 1 || b.piece(to).HP() != 3 {
		t.Fatal("turn start did not heal only the adjacent ally")
	}
}

func TestHealingAndBlessUsePieceStats(t *testing.T) {
	b := leaderBattle(10)
	target := pkg.Point{X: 1, Y: 3}
	unit := model.NewBasePiece(uuid.New(), b.player(0), target, 8, 0, 4, nil, nil)
	unit.SetLocalizeTag("unlisted_unit")
	unit.SetHP(7)
	b.board.SetPiece(target, unit)
	b.player(0).SetMaterials(model.Materials{model.AETHER: 1})
	b.player(0).Hand = model.Cards{makeCard("aether_haven")}
	b = battleStep(t, b, "play 1 B4")
	b = battleStep(t, b, "skill C5 bless B4")
	piece := b.piece(target)
	if piece.HP() != 8 || piece.MaxHP() != 8 || piece.ATK() != 5 || piece.BaseATK() != 4 {
		t.Fatal("the application did not use the piece's own base stats")
	}
	if mirror := piece.Mirror(); mirror.MaxHP() != 8 || mirror.BaseATK() != 4 || mirror.ATK() != 5 {
		t.Fatal("base stats were lost when mirroring a buffed piece")
	}
}
