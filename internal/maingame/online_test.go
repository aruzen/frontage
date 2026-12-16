package maingame

import "testing"

func TestOnlineCTFRequiresAnEnemyCastle(t *testing.T) {
	game, err := NewOnlineMatch(CTF, 42, [2][]string{
		startingDeck(leaderDefinitions[0].material), startingDeck(leaderDefinitions[1].material),
	})
	if err != nil {
		t.Fatal(err)
	}
	selectCTFLeaders(t, game)
	battle := game.battle
	leader, found := battle.board.GetPiece(battle.leaders[1])
	if !found {
		t.Fatal("missing CTF leader")
	}
	battle.board.RemovePiece(leader.Position())
	battle.checkOutcome()
	if battle.winner != ongoing {
		t.Fatal("online CTF ended without a castle capture")
	}
}
