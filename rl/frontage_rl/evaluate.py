"""Measure a checkpoint against the built-in bots or other checkpoints, or save its games as replays.

    .venv\\Scripts\\python -m frontage_rl.evaluate runs\\first\\latest.pt --games 400
    .venv\\Scripts\\python -m frontage_rl.evaluate runs\\first\\latest.pt --versus runs\\first\\update_00100.pt
    .venv\\Scripts\\python -m frontage_rl.evaluate runs\\first\\latest.pt --replay runs\\replays --games 10 --starter-decks

Replays use the frontage-replay JSON Lines format of `frontage -record`, so
`go run ./cmd/frontage -replay runs\\replays\\001.jsonl` and the frontend play them back.
index.json lists each file's players by side, winner, and length.
"""

from __future__ import annotations

import argparse
import json
import math
from pathlib import Path

import numpy as np
import torch

from .env import DRAW, GREEDY_BOT, RANDOM_BOT, SELF_PLAY, VecEnv, layout, load_library
from .model import PolicyNet
from .train import env_tensors, outcome

OPPONENTS = {"greedy": GREEDY_BOT, "random": RANDOM_BOT}


def load_policy(path: str, device: torch.device) -> PolicyNet:
    state = torch.load(path, map_location=device)
    args = state["args"]
    net = PolicyNet(layout(load_library()), args["width"], args["blocks"]).to(device)
    net.load_state_dict(state["model"])
    net.mode = args.get("mode", "ctf")  # checkpoints from before --mode learned CTF
    # The value head learned the outcome minus this potential (see train.compute_advantages).
    net.shaping, net.shaping_scale = args.get("shaping", 0.3), args.get("shaping_scale", 20.0)
    return net.eval()


def choose(net: PolicyNet, env: VecEnv, device: torch.device, greedy: bool) -> np.ndarray:
    with torch.no_grad():
        logits, _ = net(*env_tensors(env, device))
    if greedy:
        return logits.argmax(-1).cpu().numpy()
    return torch.distributions.Categorical(logits=logits).sample().cpu().numpy()


def evaluate(net: PolicyNet, opponent: int, games: int, envs: int, seed: int, device: torch.device,
             greedy: bool, generation) -> dict:
    results: list[float] = []
    with VecEnv(envs, seed=seed, generation=generation, mode=net.mode, opponents=[opponent] * envs) as env:
        env.reset()
        while len(results) < games:
            sides = env.sides.copy()
            env.step(choose(net, env, device, greedy))
            for i in np.flatnonzero(env.done):
                results.append(outcome(env.winners[i], sides[i]))
    return summarize(results[:games])


def versus(net: PolicyNet, other: PolicyNet, games: int, envs: int, seed: int, device: torch.device,
           greedy: bool, generation) -> dict:
    """Head-to-head from net's side; each game gives net a random seat."""
    rng = np.random.default_rng(seed)
    results: list[float] = []
    with VecEnv(envs, seed=seed, generation=generation, mode=net.mode) as env:
        env.reset()
        seat = rng.integers(0, 2, envs)
        while len(results) < games:
            sides = env.sides.copy()
            env.step(np.where(sides == seat, choose(net, env, device, greedy), choose(other, env, device, greedy)))
            for i in np.flatnonzero(env.done):
                results.append(outcome(env.winners[i], seat[i]))
                seat[i] = rng.integers(0, 2)
    return summarize(results[:games])


def summarize(results: list[float]) -> dict:
    r = np.array(results)
    win = float((r > 0).mean())
    return {"games": len(r), "win": win, "draw": float((r == 0).mean()), "loss": float((r < 0).mean()),
            "ci95": 1.96 * math.sqrt(max(win * (1 - win), 1e-9) / len(r))}


def report(name: str, r: dict) -> None:
    print(f"vs {name}  win {r['win']:.3f} ±{r['ci95']:.3f}  draw {r['draw']:.3f}  loss {r['loss']:.3f}  "
          f"({r['games']} games)", flush=True)


def record(net: PolicyNet, name: str, out: Path, games: int, seed: int, device: torch.device, greedy: bool,
           generation, opponent: str, other: PolicyNet | None = None) -> list[Path]:
    """Save the first game of each of `games` environments, so short games are not favored.

    `opponent` names a bot, "self" for the network against itself, or the checkpoint `other` plays.
    """
    out.mkdir(parents=True, exist_ok=True)
    bot = OPPONENTS.get(opponent, SELF_PLAY) if other is None else SELF_PLAY
    rng = np.random.default_rng(seed)
    seat = rng.integers(0, 2, games)  # net's side against another checkpoint
    saved: dict[int, Path] = {}
    index: list[dict] = []
    with VecEnv(games, seed=seed, generation=generation, mode=net.mode, opponents=[bot] * games,
                record=True) as env:
        env.reset()
        while len(saved) < games:
            sides = env.sides.copy()
            choices = choose(net, env, device, greedy)
            if other is not None:
                choices = np.where(sides == seat, choices, choose(other, env, device, greedy))
            env.step(choices)
            for i in map(int, np.flatnonzero(env.done)):
                if i in saved:
                    continue
                if other is not None:
                    players = [name if side == seat[i] else opponent for side in range(2)]
                elif bot == SELF_PLAY:
                    players = [name, name]
                else:  # the bot never hands its side to the caller
                    players = [name if side == sides[i] else opponent for side in range(2)]
                path = out / f"{len(saved) + 1:03d}.jsonl"
                path.write_bytes(env.replay(i).encode("utf-8"))
                saved[i] = path
                winner, length = int(env.winners[i]), int(env.lengths[i])
                index.append({"file": path.name, "players": players, "winner": winner, "length": length})
                result = "引き分け" if winner == DRAW else f"P{winner + 1} {players[winner]} の勝ち"
                print(f"{path}  P1 {players[0]} 対 P2 {players[1]}  {result} ({length} 手)", flush=True)
    (out / "index.json").write_text(json.dumps(index, ensure_ascii=False, indent=1), encoding="utf-8")
    return list(saved.values())


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("checkpoint")
    p.add_argument("--opponent", choices=sorted(OPPONENTS) + ["self"], nargs="+", default=["greedy", "random"],
                   help="bots to measure against; with --replay the first one, where self is the network itself")
    p.add_argument("--games", type=int, default=400)
    p.add_argument("--envs", type=int, default=64)
    p.add_argument("--seed", type=int, default=10_000)
    p.add_argument("--sample", action="store_true", help="sample moves instead of taking the most likely one")
    p.add_argument("--starter-decks", action="store_true")
    p.add_argument("--versus", nargs="+", default=[], metavar="CHECKPOINT",
                   help="play these checkpoints instead of the bots")
    p.add_argument("--replay", type=Path, metavar="DIR",
                   help="save --games games against the first opponent (or --versus checkpoint) here")
    p.add_argument("--mode", choices=["ctf", "duel"], help="play this mode instead of the checkpoint's own")
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    args = p.parse_args(argv)
    device = torch.device(args.device)
    net = load_policy(args.checkpoint, device)
    net.mode = args.mode or net.mode
    generation = None if args.starter_decks else "default"
    if args.replay:
        other = load_policy(args.versus[0], device) if args.versus else None
        opponent = Path(args.versus[0]).name if args.versus else args.opponent[0]
        record(net, Path(args.checkpoint).name, args.replay, args.games, args.seed, device, not args.sample,
               generation, opponent, other)
        return
    if "self" in args.opponent:
        p.error("--opponent self only works with --replay")
    for path in args.versus:
        other = load_policy(path, device)
        report(path, versus(net, other, args.games, args.envs, args.seed, device, not args.sample, generation))
    if args.versus:
        return
    for name in args.opponent:
        report(f"{name:6s}", evaluate(net, OPPONENTS[name], args.games, args.envs, args.seed, device,
                                      not args.sample, generation))


if __name__ == "__main__":
    main()
