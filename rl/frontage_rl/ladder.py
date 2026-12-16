"""Rate checkpoints against each other: a round robin of head-to-head games and Elo ratings fitted to it.

    .venv\\Scripts\\python -m frontage_rl.ladder runs\\duel-v1 runs\\duel-v2 --every 250 --games 100

A run directory stands for its numbered checkpoints at multiples of --every and
its latest.pt. Every pair plays --games games with seats swapped in half of
them, and with --decks both, half with generated cards and half with the
starter decks. A draw counts as half a win. Ratings are anchored at 0 for the
first checkpoint, and 100 points mean about a 64% expected score.
"""

from __future__ import annotations

import argparse
import json
import math
from itertools import combinations
from pathlib import Path

import numpy as np
import torch

from .env import DRAW, VecEnv
from .evaluate import load_policy
from .train import env_tensors


def expand(paths: list[str], every: int) -> list[Path]:
    found: list[Path] = []
    for raw in paths:
        path = Path(raw)
        if path.is_dir():
            numbered = sorted(path.glob("update_*.pt"))
            found += [p for p in numbered if int(p.stem.split("_")[1]) % every == 0]
            if (path / "latest.pt").exists():
                found.append(path / "latest.pt")
        else:
            found.append(path)
    return found


def label(path: Path) -> str:
    return f"{path.parent.name}/{path.stem}"


def round_robin(nets: list, games: int, envs: int, seed: int, device: torch.device, greedy: bool,
                decks: str) -> tuple[np.ndarray, np.ndarray]:
    """score[a, b] = a's wins + half its draws against b; played[a, b] = their games."""
    pairs = list(combinations(range(len(nets)), 2))
    kinds = [(seat, starter) for starter in ((False, True) if decks == "both" else (decks == "starter",))
             for seat in (0, 1)]  # seat: which of the pair is P1
    copies = len(kinds) * max(1, envs // (len(pairs) * len(kinds)))
    rows, left = [], []
    for a, b in pairs:
        for k in range(copies):
            seat, starter = kinds[k % len(kinds)]
            rows.append(((a, b) if seat == 0 else (b, a), starter))
            left.append(games // copies + (k < games % copies))
    left = np.array(left)
    players = np.array([players for players, _ in rows])  # [env, side] -> net index
    score = np.zeros((len(nets), len(nets)))
    played = np.zeros((len(nets), len(nets)))
    mode = nets[0].mode
    with VecEnv(len(rows), seed=seed, generation="default", mode=mode, starter=[s for _, s in rows]) as env:
        env.reset()
        index = np.arange(len(rows))
        while left.any():
            obs = env_tensors(env, device)
            acting = players[index, env.sides]
            choices = np.zeros(len(rows), np.int64)
            with torch.no_grad():
                for k in np.unique(acting):
                    mask = torch.from_numpy(np.flatnonzero(acting == k)).to(device)
                    logits = nets[k](*(x[mask] for x in obs))[0].float()
                    pick = logits.argmax(-1) if greedy else torch.distributions.Categorical(logits=logits).sample()
                    choices[mask.cpu().numpy()] = pick.cpu().numpy()
            env.step(choices)
            for i in map(int, np.flatnonzero(env.done)):
                if left[i] == 0:
                    continue
                left[i] -= 1
                p1, p2 = players[i]
                winner = int(env.winners[i])
                played[p1, p2] += 1
                played[p2, p1] += 1
                if winner == DRAW:
                    score[p1, p2] += 0.5
                    score[p2, p1] += 0.5
                else:
                    score[players[i, winner], players[i, 1 - winner]] += 1
    return score, played


def elo(score: np.ndarray, played: np.ndarray, iterations: int = 2000) -> np.ndarray:
    """Bradley-Terry ratings by minorization-maximization, with one virtual draw per pair so no rating diverges."""
    n = len(score)
    off = ~np.eye(n, dtype=bool)
    s = score + 0.5 * off
    games = played + off
    strength = np.ones(n)
    for _ in range(iterations):
        expected = (games / (strength[:, None] + strength[None, :])).sum(1)
        strength = s.sum(1) / expected
        strength /= math.exp(np.log(strength).mean())
    ratings = 400 * np.log10(strength)
    return ratings - ratings[0]


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("checkpoints", nargs="+", help="checkpoint files or run directories")
    p.add_argument("--every", type=int, default=250, help="numbered checkpoints of a run directory to include")
    p.add_argument("--games", type=int, default=100, help="games per pair")
    p.add_argument("--envs", type=int, default=512)
    p.add_argument("--seed", type=int, default=30_000)
    p.add_argument("--decks", choices=["both", "generated", "starter"], default="both")
    p.add_argument("--sample", action="store_true", help="sample moves instead of taking the most likely one")
    p.add_argument("--out", type=Path, help="also write the ratings and pair results to this JSON file")
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    args = p.parse_args(argv)
    device = torch.device(args.device)
    paths = expand(args.checkpoints, args.every)
    if len(paths) < 2:
        p.error("need at least two checkpoints")
    nets = [load_policy(str(path), device) for path in paths]
    if len({net.mode for net in nets}) > 1:
        p.error("the checkpoints learned different modes")
    score, played = round_robin(nets, args.games, args.envs, args.seed, device, not args.sample, args.decks)
    ratings = elo(score, played)
    names = [label(path) for path in paths]
    margin = 1.96 * math.sqrt(0.25 / max(1, args.games * (len(paths) - 1)))
    print(f"\n{nets[0].mode}  {len(paths)} checkpoints  {args.games} games per pair  decks {args.decks}")
    print(f"{'checkpoint':<28} {'Elo':>6}  {'score':>6}   (score: share against the field, ±{margin:.0%})")
    for k in np.argsort(-ratings):
        share = score[k].sum() / played[k].sum()
        print(f"{names[k]:<28} {ratings[k]:+6.0f}  {share:6.1%}")
    if args.out:
        args.out.parent.mkdir(parents=True, exist_ok=True)
        args.out.write_text(json.dumps({
            "mode": nets[0].mode, "games_per_pair": args.games, "decks": args.decks, "greedy": not args.sample,
            "checkpoints": [{"name": name, "path": str(path), "elo": float(rating)}
                            for name, path, rating in zip(names, paths, ratings)],
            "score": score.tolist(), "played": played.tolist(),
        }, indent=1), encoding="utf-8")
        print(f"\n{args.out}")


if __name__ == "__main__":
    main()
