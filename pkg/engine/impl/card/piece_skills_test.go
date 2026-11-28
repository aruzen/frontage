package card

import (
	"testing"

	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

type immutableCardSkill string

func (s immutableCardSkill) Tag() model.SkillTag { return model.SkillTag(s) }

func TestPieceCardCopiesRetainIsolatedSkillLists(t *testing.T) {
	skills := []model.Skill{immutableCardSkill("build")}
	card := NewBasePiece(model.NewBaseCard("architect", nil), 3, 1, 1, nil, nil, skills...)
	skills[0] = immutableCardSkill("other")
	copies := []model.Card{card, card.CardCopy(), card.CardMirror(uuid.New()), card.Copy(), card.Mirror(uuid.New())}
	for _, copy := range copies {
		provider, ok := copy.(model.SkillProvider)
		if !ok || len(provider.Skills()) != 1 || provider.Skills()[0].Tag() != "build" {
			t.Fatal("card copy lost the skill definition")
		}
		exposed := provider.Skills()
		exposed[0] = immutableCardSkill("changed")
		if provider.Skills()[0].Tag() != "build" || card.Skills()[0].Tag() != "build" {
			t.Fatal("skill list was shared with its caller or another card")
		}
	}
}
