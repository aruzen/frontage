"""One-ply lookahead over the policy's best commands, scored by the value network.

    .venv\\Scripts\\python -m frontage_rl.search models\\duel.pt --games 400

For each decision the network proposes its k-1 most likely commands besides
"end". Each is tried on a copy of the game (VecEnv.expand) and its result is
scored by the value network from the side that acts next; a finished game
scores +1, -1, or 0. The command's logit then moves by (Q - V) / temperature,
where V is the value of the current position, so commands that look better
than the position's average rise and worse ones fall. "end" moves only when it
ends the game, because the next position is the opponent's turn and its
observation shows the opponent's hand, which the searching side cannot see.

The CLI plays the lookahead against the plain policy of the same checkpoint
(and against the greedy bot) to measure what the lookahead adds.
"""

from __future__ import annotations

import argparse
import math

import numpy as np
import torch

from .env import DRAW, GREEDY_BOT, SELF_PLAY, VecEnv
from .evaluate import load_policy
from .model import NEG_INF
from .train import env_tensors


def lookahead(net, env: VecEnv, logits: torch.Tensor, value: torch.Tensor, k: int, temperature: float,
              rows: np.ndarray | None = None) -> torch.Tensor:
    """Logits improved by a one-ply lookahead. rows limits the search to some environments."""
    device = logits.device
    counts = torch.from_numpy(env.counts).to(device).long()
    end = counts - 1
    masked = logits.clone()
    masked.scatter_(1, end[:, None], NEG_INF)
    width = min(k - 1, logits.shape[1])
    top_logits, top = masked.topk(width, dim=1) if width > 0 else (masked[:, :0], masked[:, :0].long())
    choices = torch.cat([top, end[:, None]], 1)
    usable = torch.cat([top_logits > NEG_INF / 2, torch.ones_like(end[:, None], dtype=torch.bool)], 1)
    if rows is not None:
        usable &= torch.from_numpy(np.isin(np.arange(env.envs), rows)).to(device)[:, None]
    picked = torch.where(usable, choices, torch.full_like(choices, -1)).int().cpu().numpy()
    children = env.expand(picked)

    flat_sides = torch.from_numpy(children.sides).to(device)
    flat_winners = torch.from_numpy(children.winners).to(device)
    q = torch.zeros(picked.size, device=device)
    live = torch.from_numpy(np.flatnonzero(children.sides >= 0)).to(device)
    if len(live):
        board = torch.from_numpy(children.board).to(device)[live]
        global_ = torch.from_numpy(children.global_).to(device)[live]
        hand = torch.from_numpy(children.hand).to(device)[live]
        q[live] = net.value(board, global_, hand).float()
    acting = torch.from_numpy(env.sides).to(device).repeat_interleave(choices.shape[1])
    q = torch.where(flat_sides == acting, q, -q)  # the child's value is for the side that acts there
    finished = flat_winners >= 0
    outcome = torch.where(flat_winners == acting, 1.0, torch.where(flat_winners == DRAW, 0.0, -1.0))
    q = torch.where(finished, outcome, q).view(choices.shape)
    base = value.float()[:, None].expand_as(q)
    is_end = torch.zeros_like(usable)
    is_end[:, -1] = True
    unknown = is_end & ~finished.view(choices.shape)  # the opponent's turn: no fair estimate
    q = torch.where(unknown, base, q)
    shift = torch.where(usable, (q - base) / temperature, torch.zeros_like(q))
    improved = logits.float().clone()
    improved.scatter_add_(1, choices.clamp(min=0), shift)
    return improved


def potential(net, potentials: np.ndarray, device: torch.device) -> torch.Tensor:
    """The shaping potential the value head left out: value + potential estimates the outcome."""
    return torch.from_numpy(np.tanh(potentials / net.shaping_scale) * net.shaping).float().to(device)


def turn_lookahead(net, env: VecEnv, logits: torch.Tensor, value: torch.Tensor, k: int, temperature: float,
                   rows: np.ndarray | None = None, depth: int = 16, peek: bool = False,
                   critic=None, relative: bool = False) -> torch.Tensor:
    """Logits improved by playing each candidate's turn out with the greedy policy.

    Each of the k-1 most likely commands besides "end" is applied to a copy of
    the game, and the policy then takes its most likely command until it would
    end the turn; the value of that last position, from the searching side,
    scores the candidate. Positions where the policy ends its turn are the ones
    the value network was trained on, unlike the half-played positions right
    after a command. "end" itself scores as the current position. critic, a
    network trained by frontage_rl.value_train, replaces net's value head.
    """
    critic = critic or net
    device = logits.device
    counts = torch.from_numpy(env.counts).to(device).long()
    end = counts - 1
    masked = logits.clone()
    masked.scatter_(1, end[:, None], NEG_INF)
    width = max(0, min(k - 1, logits.shape[1]))
    top_logits, top = masked.topk(width, dim=1)
    usable = top_logits > NEG_INF / 2
    if peek:  # also try ending the turn now
        top = torch.cat([top, end[:, None]], 1)
        usable = torch.cat([usable, torch.ones_like(usable[:, :1])], 1)
        width += 1
    if rows is not None:
        usable &= torch.from_numpy(np.isin(np.arange(env.envs), rows)).to(device)[:, None]
    picked = torch.where(usable, top, torch.full_like(top, -1)).int().cpu().numpy()
    if critic is not net:
        value = critic.value(*env_tensors(env, device)[:3])
    base = value.float() + potential(critic, env.potentials, device)
    q = base[:, None].repeat(1, width).reshape(-1).clone()
    if width == 0 or not usable.any():
        return logits.float()
    acting = np.repeat(env.sides, width)
    with env.fork(picked) as sandbox:
        open_ = (picked.reshape(-1) >= 0) & (sandbox.done == 0)
        for _ in range(depth + 1):
            finished = (sandbox.done != 0) & (sandbox.winners >= 0)
            if finished.any():
                w = sandbox.winners[finished]
                q[torch.from_numpy(np.flatnonzero(finished)).to(device)] = torch.from_numpy(
                    np.where(w == acting[finished], 1.0, np.where(w == DRAW, 0.0, -1.0)).astype(np.float32)).to(device)
            open_ &= sandbox.done == 0
            live = np.flatnonzero(open_)
            if len(live) == 0:
                break
            obs = env_tensors(sandbox, device)
            index = torch.from_numpy(live).to(device)
            sub_logits, sub_value = net(*(x[index] for x in obs))
            if critic is not net:
                sub_value = critic.value(*(x[index] for x in obs[:3]))
            v = sub_value.float() + potential(critic, sandbox.potentials[live], device)
            other = torch.from_numpy(sandbox.sides[live] != acting[live]).to(device)
            q[index] = torch.where(other, -v, v)
            choice = sub_logits.argmax(-1)
            ends = (choice == torch.from_numpy(sandbox.counts[live]).to(device).long() - 1) | other
            if peek:  # play the end too and score the opponent's first position
                ends = other
            step = np.full(sandbox.envs, -1, np.int32)
            keep = ~ends.cpu().numpy()
            step[live[keep]] = choice.cpu().numpy()[keep]
            open_[live[~keep]] = False
            if not keep.any():
                break
            sandbox.step(step)
    q = q.view(-1, width)
    if relative:
        # Compare candidates with each other: the baseline is their policy-weighted mean score.
        prior = torch.softmax(torch.where(usable, logits.float().gather(1, top.clamp(min=0)),
                                          torch.full_like(q, NEG_INF)), 1)
        reference = (prior * torch.where(usable, q, torch.zeros_like(q))).sum(1, keepdim=True)
    else:
        reference = base[:, None]
    shift = torch.where(usable, (q - reference) / temperature, torch.zeros_like(q))
    improved = logits.float().clone()
    improved.scatter_add_(1, top.clamp(min=0), shift)
    return improved


def versus(net, games: int, envs: int, seed: int, device: torch.device, k: int, temperature: float,
           opponent: str, generation, greedy: bool, method: str = "turn", critic=None,
           relative: bool = False) -> dict:
    """The lookahead player against the plain policy ("self") or the greedy bot."""
    opponents = [GREEDY_BOT if opponent == "greedy" else SELF_PLAY] * envs
    searcher = np.arange(envs) % 2  # which side searches, in self-play
    results: list[float] = []
    with VecEnv(envs, seed=seed, generation=generation, mode=net.mode, opponents=opponents) as env:
        env.reset()
        while len(results) < games:
            obs = env_tensors(env, device)
            with torch.no_grad():
                logits, value = net(*obs)
                search_rows = np.arange(envs) if opponent == "greedy" else np.flatnonzero(env.sides == searcher)
                if method == "one":
                    improved = lookahead(net, env, logits, value, k, temperature, search_rows)
                else:
                    improved = turn_lookahead(net, env, logits, value, k, temperature, search_rows,
                                              peek=method == "peek", critic=critic, relative=relative)
                mixed = logits.float().clone()
                rows = torch.from_numpy(search_rows).to(device)
                mixed[rows] = improved[rows]
                pick = mixed.argmax(-1) if greedy else torch.distributions.Categorical(logits=mixed).sample()
            sides = env.sides.copy()
            env.step(pick.cpu().numpy())
            for i in map(int, np.flatnonzero(env.done)):
                # against the bot the caller plays every decision it is given, so sides[i] is its side
                me = int(searcher[i]) if opponent == "self" else int(sides[i])
                winner = int(env.winners[i])
                results.append(0.5 if winner == DRAW else float(winner == me))
    results = results[:games]
    score = float(np.mean(results))
    return {"score": score, "margin": 1.96 * math.sqrt(score * (1 - score) / len(results)), "games": len(results)}


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("checkpoint")
    p.add_argument("--games", type=int, default=400)
    p.add_argument("--envs", type=int, default=128)
    p.add_argument("--k", type=int, default=8, help="candidates per decision, end included")
    p.add_argument("--temperature", type=float, nargs="+", default=[0.05])
    p.add_argument("--opponent", choices=["self", "greedy"], nargs="+", default=["self", "greedy"])
    p.add_argument("--method", choices=["turn", "one", "peek"], default="turn",
                   help="score candidates after playing the turn out, or right after the command")
    p.add_argument("--value", help="value network from frontage_rl.value_train (default: the policy's own)")
    p.add_argument("--relative", action="store_true",
                   help="score candidates against their mean instead of the current position's value")
    p.add_argument("--starter-decks", action="store_true")
    p.add_argument("--sample", action="store_true")
    p.add_argument("--seed", type=int, default=40_000)
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    args = p.parse_args(argv)
    device = torch.device(args.device)
    net = load_policy(args.checkpoint, device)
    critic = load_policy(args.value, device) if args.value else None
    generation = None if args.starter_decks else "default"
    for temperature in args.temperature:
        for opponent in args.opponent:
            r = versus(net, args.games, args.envs, args.seed, device, args.k, temperature, opponent, generation,
                       not args.sample, args.method, critic, args.relative)
            label = "plain policy" if opponent == "self" else "greedy bot"
            print(f"{net.mode} {args.method} k={args.k} T={temperature}: lookahead vs {label}  "
                  f"score {r['score']:.3f} ±{r['margin']:.3f}  ({r['games']} games)", flush=True)


if __name__ == "__main__":
    main()
