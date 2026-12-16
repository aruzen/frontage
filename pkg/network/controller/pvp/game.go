package pvp

import (
	"frontage/pkg"
	"frontage/pkg/engine/model"
	"frontage/pkg/network/repository"
	"github.com/google/uuid"
)

type RequireContents struct {
	CardRepo *repository.CardRepository
}

func DemoDecks(requireRepos *RequireContents) (model.Cards, model.Cards, model.Cards, model.Cards) {
	mainNaturoDeck := make(model.Cards, 0, 8)
	subNaturoDeck := make(model.Cards, 0, 8)
	for k, v := range map[pkg.LocalizeTag]int{
		"少年グルーシャ":    4,
		"爛漫に咲く花・姫百子": 4,
	} {
		find, err := requireRepos.CardRepo.Find(k)
		if err != nil {
			continue
		}
		for i := 0; i < v; i++ {
			mainNaturoDeck = append(mainNaturoDeck, find.CardMirror(uuid.New()))
			subNaturoDeck = append(subNaturoDeck, find.CardMirror(uuid.New()))
		}
	}

	mainPyroDeck := make(model.Cards, 0, 8)
	subPyroDeck := make(model.Cards, 0, 8)
	for k, v := range map[pkg.LocalizeTag]int{
		"生まれたばかりの灯・ベビードレイク": 4,
		"旗将炎猿・ドモルドス":        4,
	} {
		find, err := requireRepos.CardRepo.Find(k)
		if err != nil {
			continue
		}
		for i := 0; i < v; i++ {
			mainPyroDeck = append(mainPyroDeck, find.CardMirror(uuid.New()))
			subPyroDeck = append(subPyroDeck, find.CardMirror(uuid.New()))
		}
	}

	return mainNaturoDeck, subNaturoDeck, mainPyroDeck, subPyroDeck
}
