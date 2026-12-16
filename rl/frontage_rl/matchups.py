"""Round-robin the leaders' starter decks with one checkpoint playing both sides.

    .venv\\Scripts\\python -m frontage_rl.matchups runs\\duel-v1\\latest.pt --games 100

Every pair of leaders plays --games games, each leader moving first in half of
them. The table scores a draw as half a win. The JSON file keeps the raw counts
of every (first, second) pairing.
"""

from __future__ import annotations

import argparse
import json
import math
from pathlib import Path

import numpy as np
import torch

from .env import DRAW, VecEnv
from .evaluate import choose, load_policy


def leader_names(mode: str) -> list[str]:
    """The leader choices in index order, found by fixing each index until the env rejects one."""
    names: list[str] = []
    while True:
        try:
            env = VecEnv(1, generation=None, mode=mode, leaders=[(len(names), len(names))])
        except RuntimeError:
            if not names:
                raise
            return names
        with env:
            env.reset()
            names.append(env.describe(0)["state"]["state"]["leaders"][0]["name"])


def round_robin(net, leaders: int, games: int, envs: int, seed: int, device: torch.device,
                greedy: bool) -> np.ndarray:
    """counts[first, second] = (first wins, second wins, draws)."""
    ordered = [(a, b) for a in range(leaders) for b in range(leaders) if a != b]
    copies = max(1, envs // len(ordered))
    rows, left = [], []
    for a, b in ordered:
        quota = games // 2 + (games % 2 if a < b else 0)
        for k in range(copies):
            rows.append((a, b))
            left.append(quota // copies + (k < quota % copies))
    left = np.array(left)
    counts = np.zeros((leaders, leaders, 3), np.int64)
    total, finished = int(left.sum()), 0
    with VecEnv(len(rows), seed=seed, generation=None, mode=net.mode, leaders=rows) as env:
        env.reset()
        while left.any():
            env.step(choose(net, env, device, greedy))
            for i in map(int, np.flatnonzero(env.done)):
                if left[i] == 0:
                    continue
                left[i] -= 1
                finished += 1
                a, b = rows[i]
                winner = int(env.winners[i])
                counts[a, b, 2 if winner == DRAW else winner] += 1
                if finished % 1000 == 0:
                    print(f"{finished}/{total} games", flush=True)
    return counts


def scores(counts: np.ndarray) -> tuple[np.ndarray, np.ndarray]:
    """score[a, b] is a's share against b with draws as halves, and games[a, b] the games they played."""
    wins = counts[:, :, 0] + counts[:, :, 1].T
    draws = counts[:, :, 2] + counts[:, :, 2].T
    games = counts.sum(-1) + counts.sum(-1).T
    with np.errstate(invalid="ignore"):
        return (wins + draws / 2) / games, games


def report(names: list[str], counts: np.ndarray) -> None:
    score, games = scores(counts)
    n = len(names)
    others = ~np.eye(n, dtype=bool)
    average = np.array([score[a][others[a]].mean() for a in range(n)])
    print("\n順位  リーダー            平均勝率  最も得意な相手 / 最も苦手な相手")
    for rank, a in enumerate(np.argsort(-average), 1):
        opponents = [b for b in range(n) if b != a]
        best = max(opponents, key=lambda b: score[a, b])
        worst = min(opponents, key=lambda b: score[a, b])
        print(f"{rank:>3}  {names[a]:<14}  {average[a]:7.1%}   {names[best]} {score[a, best]:.0%} / "
              f"{names[worst]} {score[a, worst]:.0%}")
    margin = 1.96 * math.sqrt(0.25 / max(1, int(games[others].min())))
    print(f"\n対戦表（行のリーダーから見た勝率、引き分けは0.5勝。1組あたり±{margin:.0%}程度の誤差）")
    print("    " + "".join(f"{b + 1:>5}" for b in range(n)))
    for a in range(n):
        cells = "".join("    -" if a == b else f"{score[a, b]:5.0%}" for b in range(n))
        print(f"{a + 1:>3} {cells}  {names[a]}")
    first, second, draw = (counts[others][:, k].sum() for k in range(3))
    played = first + second + draw
    print(f"\n先手 {first / played:.1%}  後手 {second / played:.1%}  引き分け {draw / played:.1%}  ({played} 戦)")


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("checkpoint")
    p.add_argument("--games", type=int, default=100, help="games per pair of leaders")
    p.add_argument("--envs", type=int, default=512)
    p.add_argument("--seed", type=int, default=20_000)
    p.add_argument("--sample", action="store_true", help="sample moves instead of taking the most likely one")
    p.add_argument("--mode", choices=["ctf", "duel"], help="play this mode instead of the checkpoint's own")
    p.add_argument("--out", type=Path, help="JSON file for the raw counts (default runs/matchups/RUN-MODE.json)")
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    args = p.parse_args(argv)
    device = torch.device(args.device)
    net = load_policy(args.checkpoint, device)
    net.mode = args.mode or net.mode
    names = leader_names(net.mode)
    counts = round_robin(net, len(names), args.games, args.envs, args.seed, device, not args.sample)
    report(names, counts)
    checkpoint = Path(args.checkpoint)
    out = args.out or Path("runs/matchups") / f"{checkpoint.parent.name}-{net.mode}.json"
    out.parent.mkdir(parents=True, exist_ok=True)
    pairs = [{"first": a, "second": b, "first_wins": int(c[0]), "second_wins": int(c[1]), "draws": int(c[2])}
             for a in range(len(names)) for b in range(len(names)) if a != b for c in [counts[a, b]]]
    out.write_text(json.dumps({"checkpoint": str(checkpoint), "mode": net.mode, "games_per_pair": args.games,
                               "greedy": not args.sample, "leaders": names, "pairs": pairs},
                              ensure_ascii=False, indent=1), encoding="utf-8")
    print(f"\n{out}")


if __name__ == "__main__":
    main()
