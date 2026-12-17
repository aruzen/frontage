"""Train a value network for the lookahead: the win chance of a fixed policy, learned from game results.

    .venv\\Scripts\\python -m frontage_rl.value_train models\\duel.pt --run value-duel --time-limit 120

The policy's own value head learned the outcome minus a shaping potential,
with bootstrapped targets that move with the policy. The lookahead compares
positions a few commands apart, so it needs a sharper estimate of one fixed
policy's chances. This plays the policy against itself (a share of the games
sampling its commands, the rest taking the most likely one), labels every
decision with the final result from the side that made it (+1, 0, or -1), and
regresses a copy of the network's value head on those results. The trained
network is saved like a policy checkpoint with no shaping, so
frontage_rl.search --value can load it.
"""

from __future__ import annotations

import argparse
import json
import time
from pathlib import Path

import numpy as np
import torch

from .env import DRAW, VecEnv
from .evaluate import load_policy
from .train import RUNS, env_tensors


class Buffer:
    """A ring of observations whose labels arrive when their game ends."""

    def __init__(self, capacity: int, layout, device: torch.device):
        self.capacity, self.next, self.size = capacity, 0, 0
        half = torch.float16
        self.board = torch.zeros((capacity, layout.channels, layout.width, layout.width), dtype=half, device=device)
        self.global_ = torch.zeros((capacity, layout.global_size), dtype=half, device=device)
        self.hand = torch.zeros((capacity, layout.hand_slots, layout.card_size), dtype=half, device=device)
        self.side = torch.zeros(capacity, dtype=torch.int8, device=device)
        self.key = torch.full((capacity,), -1, dtype=torch.int64, device=device)
        self.target = torch.full((capacity,), float("nan"), device=device)

    def add(self, board, global_, hand, side, key) -> torch.Tensor:
        n = len(side)
        index = (torch.arange(n, device=side.device) + self.next) % self.capacity
        self.board[index], self.global_[index], self.hand[index] = board.half(), global_.half(), hand.half()
        self.side[index], self.key[index] = side.to(torch.int8), key
        self.target[index] = float("nan")
        self.next = (self.next + n) % self.capacity
        self.size = min(self.capacity, self.size + n)
        return index

    def label(self, index: torch.Tensor, key: int, winner: int) -> torch.Tensor:
        """Sets the result for the entries still holding this game; returns them."""
        index = index[self.key[index] == key]
        side = self.side[index].long()
        self.target[index] = 0.0 if winner == DRAW else torch.where(side == winner, 1.0, -1.0)
        return index

    def labelled(self) -> torch.Tensor:
        return torch.nonzero(~torch.isnan(self.target[:self.size])).squeeze(1)


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("policy", help="the fixed policy checkpoint whose chances are learned")
    p.add_argument("--run", required=True)
    p.add_argument("--init", help="value checkpoint to start from (default: the policy's own network)")
    p.add_argument("--envs", type=int, default=512)
    p.add_argument("--sample-share", type=float, default=0.5, help="games where the policy samples its commands")
    p.add_argument("--starter-share", type=float, default=0.25)
    p.add_argument("--keep", type=float, default=1 / 16,
                   help="share of decisions stored: a game's positions share one result, so storing them all "
                        "lets the network memorize games")
    p.add_argument("--buffer", type=int, default=200_000)
    p.add_argument("--warmup", type=int, default=20_000, help="labelled positions before training starts")
    p.add_argument("--batch", type=int, default=512, help="one batch per this many new labelled positions")
    p.add_argument("--lr", type=float, default=1e-4)
    p.add_argument("--time-limit", type=float, default=120.0, help="minutes")
    p.add_argument("--save-every", type=float, default=10.0, help="minutes")
    p.add_argument("--seed", type=int, default=50_000)
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    args = p.parse_args(argv)
    device = torch.device(args.device)
    run_dir = RUNS / args.run
    run_dir.mkdir(parents=True, exist_ok=True)

    policy = load_policy(args.policy, device)
    value = load_policy(args.init or args.policy, device).train()
    optimizer = torch.optim.Adam(value.parameters(), lr=args.lr)
    n = args.envs
    rng = np.random.default_rng(args.seed)
    sampling = torch.from_numpy(rng.permutation(n) < round(n * args.sample_share)).to(device)
    starter = (rng.permutation(n) < round(n * args.starter_share)).tolist()
    buffer = Buffer(args.buffer, policy.layout, device)
    episode = np.zeros(n, np.int64)
    pending: list[list[torch.Tensor]] = [[] for _ in range(n)]
    log = (run_dir / "log.jsonl").open("a")
    started = last_log = last_save = time.time()
    decisions = games = updates = waiting = 0
    fresh_err, fresh_count, train_err, train_count = 0.0, 0, 0.0, 0
    print(f"run {run_dir}  policy {args.policy}  mode {policy.mode}  envs {n}  "
          f"sampling {int(sampling.sum())}  starter {sum(starter)}", flush=True)

    def save(name: str) -> None:
        state = {"model": value.state_dict(), "args": {"mode": policy.mode, "width": value.width,
                                                       "blocks": len(value.blocks), "shaping": 0.0,
                                                       "shaping_scale": 1.0, "run": args.run, "policy": args.policy},
                 "layout": torch.load(args.policy, map_location="cpu", weights_only=False)["layout"],
                 "decisions": decisions, "updates": updates}
        torch.save(state, run_dir / name)

    with VecEnv(n, seed=args.seed, mode=policy.mode, starter=starter) as env:
        env.reset()
        while time.time() - started < args.time_limit * 60:
            obs = env_tensors(env, device)
            with torch.no_grad():
                logits, _ = policy(*obs)
                sampled = torch.distributions.Categorical(logits=logits.float()).sample()
                choice = torch.where(sampling, sampled, logits.argmax(-1))
            kept = np.flatnonzero(rng.random(n) < args.keep)
            if len(kept):
                rows_kept = torch.from_numpy(kept).to(device)
                keys = torch.from_numpy(kept * 1_000_000_000 + episode[kept]).to(device)
                index = buffer.add(obs[0][rows_kept], obs[1][rows_kept], obs[2][rows_kept],
                                   torch.from_numpy(env.sides[kept]).to(device), keys)
                for j, i in enumerate(kept):
                    pending[i].append(index[j:j + 1])
            env.step(choice.cpu().numpy())
            decisions += n
            finished = []
            for i in map(int, np.flatnonzero(env.done)):
                if pending[i]:
                    rows = buffer.label(torch.cat(pending[i]), i * 1_000_000_000 + int(episode[i]),
                                        int(env.winners[i]))
                    finished.append(rows)
                pending[i] = []
                episode[i] += 1
                games += 1
            if finished:
                rows = torch.cat(finished)
                with torch.no_grad():
                    guess = value.value(buffer.board[rows].float(), buffer.global_[rows].float(),
                                        buffer.hand[rows].float())
                    fresh_err += float(((guess - buffer.target[rows]) ** 2).sum())
                    fresh_count += len(rows)
                waiting += len(rows)
            labelled = buffer.labelled() if waiting >= args.batch else None
            if labelled is not None and len(labelled) < args.warmup:
                waiting = 0  # positions seen during the warmup count as used
            elif labelled is not None:
                while waiting >= args.batch:
                    waiting -= args.batch
                    batch = labelled[torch.randint(len(labelled), (args.batch,), device=device)]
                    with torch.autocast(device.type, dtype=torch.bfloat16, enabled=device.type == "cuda"):
                        guess = value.value(buffer.board[batch].float(), buffer.global_[batch].float(),
                                            buffer.hand[batch].float()).float()
                    loss = ((guess - buffer.target[batch]) ** 2).mean()
                    optimizer.zero_grad(set_to_none=True)
                    loss.backward()
                    torch.nn.utils.clip_grad_norm_(value.parameters(), 1.0)
                    optimizer.step()
                    updates += 1
                    train_err += loss.item() * args.batch
                    train_count += args.batch
            now = time.time()
            if now - last_log > 60:
                record = {"minutes": (now - started) / 60, "decisions": decisions, "games": games, "updates": updates,
                          "fresh_mse": fresh_err / max(1, fresh_count), "train_mse": train_err / max(1, train_count),
                          "labelled": int(len(buffer.labelled())), "sps": decisions / (now - started)}
                log.write(json.dumps(record) + "\n")
                log.flush()
                print(f"{record['minutes']:6.1f} min  {decisions / 1e6:7.2f}M  games {games}  updates {updates}  "
                      f"fresh mse {record['fresh_mse']:.4f}  train mse {record['train_mse']:.4f}  "
                      f"{record['sps']:.0f}/s", flush=True)
                fresh_err, fresh_count, train_err, train_count = 0.0, 0, 0.0, 0
                last_log = now
            if now - last_save > args.save_every * 60:
                save("latest.pt")
                save(f"minute_{int((now - started) / 60):04d}.pt")
                last_save = now
    save("latest.pt")
    print(f"saved {run_dir / 'latest.pt'}", flush=True)


if __name__ == "__main__":
    main()
