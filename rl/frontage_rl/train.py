"""PPO self-play training for Frontage CTF or leader duels.

Run from rl/:  .venv\\Scripts\\python -m frontage_rl.train --run first

Environments are split into groups: plain self-play (both sides learn), games
against past snapshots of the policy (only the learner side is trained),
and games against the built-in greedy and random bots, which double as the
running evaluation. Rewards are +1/-1/0 at the end of a game plus optional
potential-based shaping from the game's heuristic score, which leaves the
optimal policy unchanged.
"""

from __future__ import annotations

import argparse
import json
import os
import random
import time
from collections import deque
from dataclasses import asdict
from pathlib import Path

import numpy as np
import torch
from torch.nn import functional as F

from .env import DRAW, GREEDY_BOT, RANDOM_BOT, SELF_PLAY, VecEnv
from .model import PolicyNet

POOL = 3  # Python-side label: the opponent is a frozen snapshot of the policy
GROUP_NAMES = {SELF_PLAY: "self", GREEDY_BOT: "greedy", RANDOM_BOT: "random", POOL: "pool"}
RUNS = Path(__file__).resolve().parents[1] / "runs"


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--run", default=None, help="run name under rl/runs (default: timestamp)")
    p.add_argument("--mode", default="ctf", choices=["ctf", "duel"], help="two-player mode to learn")
    p.add_argument("--envs", type=int, default=512)
    p.add_argument("--steps", type=int, default=64, help="decisions per env per rollout")
    p.add_argument("--total", type=float, default=50e6, help="stop after this many env decisions")
    p.add_argument("--time-limit", type=float, default=0, help="stop after this many minutes (0: no limit)")
    p.add_argument("--epochs", type=int, default=3)
    p.add_argument("--minibatch", type=int, default=4096)
    p.add_argument("--lr", type=float, default=3e-4)
    p.add_argument("--lr-end", type=float, default=0.1,
                   help="learning rate at the end as a fraction of --lr, reached linearly by --total or "
                        "--time-limit, whichever comes first (1 keeps it constant)")
    p.add_argument("--gamma", type=float, default=0.997)
    p.add_argument("--lam", type=float, default=0.95)
    p.add_argument("--clip", type=float, default=0.2)
    p.add_argument("--target-kl", type=float, default=0.03,
                   help="stop an update's epochs once a minibatch's KL exceeds 1.5x this (0 disables)")
    p.add_argument("--entropy", type=float, default=0.01)
    p.add_argument("--value-coef", type=float, default=0.5)
    p.add_argument("--max-grad", type=float, default=0.5)
    p.add_argument("--shaping", type=float, default=0.3, help="weight of the heuristic potential (0 disables)")
    p.add_argument("--shaping-scale", type=float, default=20.0)
    p.add_argument("--greedy-share", type=float, default=0.05)
    p.add_argument("--random-share", type=float, default=0.02)
    p.add_argument("--pool-share", type=float, default=0.25)
    p.add_argument("--pool-size", type=int, default=32)
    p.add_argument("--snapshot-every", type=int, default=10, help="updates between pool snapshots")
    p.add_argument("--save-every", type=int, default=50, help="updates between numbered checkpoints")
    p.add_argument("--starter-decks", action="store_true", help="use starter decks instead of generated cards")
    p.add_argument("--starter-share", type=float, default=0.25,
                   help="share of envs, spread over every group, that deal the starter decks instead of generated cards")
    p.add_argument("--width", type=int, default=128)
    p.add_argument("--blocks", type=int, default=4)
    p.add_argument("--no-amp", action="store_true", help="disable bfloat16 autocast on CUDA")
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    p.add_argument("--resume", default=None, help="checkpoint to continue from")
    return p.parse_args(argv)


def env_tensors(env: VecEnv, device: torch.device) -> tuple[torch.Tensor, ...]:
    amax = max(1, int(env.counts.max()))
    return (torch.from_numpy(env.board).to(device), torch.from_numpy(env.global_).to(device),
            torch.from_numpy(env.hand).to(device), torch.from_numpy(env.actions[:, :amax]).to(device),
            torch.from_numpy(env.counts).to(device))


def compute_advantages(valid, sides, phi, values, done, winners, final_sides, final_phi, final_values, gamma, lam):
    """GAE over each player's own decisions.

    A player's next state is its next decision in the same game, so the
    opponent's replies are part of the transition. Terminal rewards go to the
    last decision of both players; shaping is gamma*phi(next) - phi(now) with
    phi = 0 at the end. A trajectory cut by the rollout bootstraps from the
    final observation, negated when the other side is to act (zero-sum).
    """
    steps, envs = valid.shape
    adv = np.zeros((steps, envs), np.float32)
    for i in range(envs):
        boot = {s: (final_values[i], final_phi[i]) if final_sides[i] == s else (-final_values[i], -final_phi[i])
                for s in (0, 1)}
        chain: list = [("boot", boot[0]), ("boot", boot[1])]
        for t in range(steps - 1, -1, -1):
            if done[t, i]:
                w = winners[t, i]
                chain = [("end", 0.0 if w == DRAW else (1.0 if w == s else -1.0)) for s in (0, 1)]
            if not valid[t, i]:
                continue
            s = sides[t, i]
            kind, data = chain[s]
            if kind == "end":
                adv[t, i] = data - phi[t, i] - values[t, i]
            elif kind == "boot":
                v_next, phi_next = data
                adv[t, i] = gamma * (phi_next + v_next) - phi[t, i] - values[t, i]
            else:
                adv[t, i] = (gamma * (phi[data, i] + values[data, i]) - phi[t, i] - values[t, i]
                             + gamma * lam * adv[data, i])
            chain[s] = ("next", t)
    return adv


def outcome(winner: int, side: int) -> float:
    return 0.0 if winner == DRAW else (1.0 if winner == side else -1.0)


def save(checkpoint: dict, path: Path, attempts: int = 5) -> None:
    """Write through a temporary file; scanners can briefly lock the target on Windows."""
    temporary = path.with_suffix(".tmp")
    for attempt in range(attempts):
        try:
            torch.save(checkpoint, temporary)
            os.replace(temporary, path)
            return
        except (OSError, RuntimeError) as error:
            if attempt == attempts - 1:
                print(f"warning: could not save {path}: {error}", flush=True)
            time.sleep(1 + attempt)


def main(argv: list[str] | None = None) -> None:
    args = parse_args(argv)
    random.seed(args.seed)
    np.random.seed(args.seed)
    torch.manual_seed(args.seed)
    rng = np.random.default_rng(args.seed)
    device = torch.device(args.device)
    torch.backends.cuda.matmul.allow_tf32 = True
    torch.backends.cudnn.allow_tf32 = True
    run_dir = RUNS / (args.run or time.strftime("%Y%m%d-%H%M%S"))
    run_dir.mkdir(parents=True, exist_ok=True)
    (run_dir / "args.json").write_text(json.dumps(vars(args), indent=2))

    n = args.envs
    counts = [round(n * args.greedy_share), round(n * args.random_share), round(n * args.pool_share)]
    groups = np.array([GREEDY_BOT] * counts[0] + [RANDOM_BOT] * counts[1] + [POOL] * counts[2]
                      + [SELF_PLAY] * (n - sum(counts)))
    is_pool = groups == POOL
    starter = np.zeros(n, bool)  # every group gets its share of starter-deck games
    for group in np.unique(groups):
        rows = rng.permutation(np.flatnonzero(groups == group))
        starter[rows[:round(len(rows) * args.starter_share)]] = True
    env = VecEnv(n, seed=args.seed, generation=None if args.starter_decks else "default", mode=args.mode,
                 opponents=[int(g) if g in (GREEDY_BOT, RANDOM_BOT) else SELF_PLAY for g in groups],
                 starter=starter.tolist())
    env.reset()
    lay = env.layout

    net = PolicyNet(lay, args.width, args.blocks).to(device).to(memory_format=torch.channels_last)
    opponent = PolicyNet(lay, args.width, args.blocks).to(device).to(memory_format=torch.channels_last).eval()
    amp = device.type == "cuda" and not args.no_amp

    def autocast() -> torch.autocast:
        return torch.autocast("cuda", dtype=torch.bfloat16, enabled=amp)

    optimizer = torch.optim.Adam(net.parameters(), lr=args.lr, eps=1e-5)
    update, decisions = 0, 0
    if args.resume:
        state = torch.load(args.resume, map_location=device)
        net.load_state_dict(state["model"])
        optimizer.load_state_dict(state["optimizer"])
        update, decisions = state["update"], state["decisions"]
    pool: list[dict] = []
    opp_side = rng.integers(0, 2, n)
    params = sum(p.numel() for p in net.parameters())
    decks = "starter decks" if args.starter_decks else f"{starter.sum()} with starter decks"
    print(f"run {run_dir}  mode {args.mode}  envs {n} (greedy {counts[0]}, random {counts[1]}, pool {counts[2]}; "
          f"{decks})  params {params / 1e6:.2f}M  device {device}", flush=True)

    steps, amax = args.steps, env.max_actions
    board = torch.zeros((steps, n, lay.channels, lay.width, lay.width), device=device)
    glob = torch.zeros((steps, n, lay.global_size), device=device)
    hand = torch.zeros((steps, n, lay.hand_slots, lay.card_size), device=device)
    actions = torch.full((steps, n, amax, lay.action_fields), -1, dtype=torch.int16, device=device)
    legal_counts = torch.zeros((steps, n), dtype=torch.int32, device=device)
    choices = torch.zeros((steps, n), dtype=torch.long, device=device)
    old_logp = torch.zeros((steps, n), device=device)
    values = np.zeros((steps, n), np.float32)
    valid = np.zeros((steps, n), bool)
    sides = np.zeros((steps, n), np.int32)
    potentials = np.zeros((steps, n), np.float32)
    done = np.zeros((steps, n), bool)
    winners = np.zeros((steps, n), np.int32)

    results = {g: deque(maxlen=400) for g in (GREEDY_BOT, RANDOM_BOT, POOL)}
    lengths: deque = deque(maxlen=400)
    log = (run_dir / "log.jsonl").open("a")
    started = time.time()

    while decisions < args.total and (not args.time_limit or time.time() - started < args.time_limit * 60):
        update += 1
        progress = decisions / args.total
        if args.time_limit:
            progress = max(progress, (time.time() - started) / (args.time_limit * 60))
        lr = args.lr * (1 - (1 - args.lr_end) * min(1.0, progress))
        for group in optimizer.param_groups:
            group["lr"] = lr
        use_pool = bool(pool) and is_pool.any()
        if use_pool:
            opponent.load_state_dict(random.choice(pool))
        rollout_start = time.time()
        net.eval()
        for t in range(steps):
            obs = env_tensors(env, device)
            width = obs[3].shape[1]
            with torch.no_grad(), autocast():
                logits, value = net(*obs)
                logits, value = logits.float(), value.float()
                choice = torch.distributions.Categorical(logits=logits).sample()
                opp_turn = is_pool & (env.sides == opp_side) if use_pool else np.zeros(n, bool)
                if opp_turn.any():
                    rows = torch.from_numpy(np.flatnonzero(opp_turn)).to(device)
                    opp_logits = opponent(*(x[rows] for x in obs))[0].float()
                    choice[rows] = torch.distributions.Categorical(logits=opp_logits).sample()
                logp = F.log_softmax(logits, -1).gather(1, choice[:, None]).squeeze(1)
            board[t], glob[t], hand[t] = obs[0], obs[1], obs[2]
            actions[t, :, :width] = obs[3].to(torch.int16)
            actions[t, :, width:] = -1
            legal_counts[t], choices[t], old_logp[t] = obs[4], choice, logp
            values[t] = value.cpu().numpy()
            valid[t] = ~opp_turn
            sides[t], potentials[t] = env.sides, env.potentials
            env.step(choice.cpu().numpy())
            done[t], winners[t] = env.done.astype(bool), env.winners
            for i in np.flatnonzero(env.done):
                lengths.append(int(env.lengths[i]))
                group = groups[i]
                if group in (GREEDY_BOT, RANDOM_BOT):
                    results[group].append(outcome(env.winners[i], sides[t, i]))
                elif group == POOL and use_pool:
                    results[POOL].append(outcome(env.winners[i], 1 - opp_side[i]))
                if group == POOL:
                    opp_side[i] = rng.integers(0, 2)
        with torch.no_grad(), autocast():
            final_value = net(*env_tensors(env, device))[1].float()
        phi = np.tanh(potentials / args.shaping_scale) * args.shaping
        final_phi = np.tanh(env.potentials / args.shaping_scale) * args.shaping
        adv = compute_advantages(valid, sides, phi, values, done, winners, env.sides.copy(), final_phi,
                                 final_value.cpu().numpy(), args.gamma, args.lam)
        rollout_time = time.time() - rollout_start
        decisions += steps * n

        update_start = time.time()
        net.train()
        flat = np.flatnonzero(valid.reshape(-1))
        index = torch.from_numpy(flat).to(device)
        adv_t = torch.from_numpy(adv.reshape(-1)).to(device)
        ret_t = adv_t + torch.from_numpy(values.reshape(-1)).to(device)
        boards, globs, hands = board.flatten(0, 1), glob.flatten(0, 1), hand.flatten(0, 1)
        acts, cnts, chosen, logp_old = actions.flatten(0, 1), legal_counts.flatten(0, 1), choices.flatten(), old_logp.flatten()
        stats: dict[str, list[float]] = {"policy": [], "value": [], "entropy": [], "kl": [], "clip": []}
        # Normalize over the whole rollout; a tiny minibatch has no usable spread.
        adv_valid = adv_t[index]
        adv_t[index] = (adv_valid - adv_valid.mean()) / (adv_valid.std() + 1e-8)
        batches = max(1, round(len(index) / args.minibatch))
        skipped, epochs, kl_stop = 0, 0, False
        for _ in range(args.epochs if len(index) > 1 else 0):
            if kl_stop:
                break
            epochs += 1
            order = index[torch.randperm(len(index), device=device)]
            for rows in order.tensor_split(batches):
                cnt = cnts[rows]
                width = int(cnt.max())
                with autocast():
                    logits, value = net(boards[rows], globs[rows], hands[rows], acts[rows, :width], cnt)
                logits, value = logits.float(), value.float()
                logp_all = F.log_softmax(logits, -1)
                logp = logp_all.gather(1, chosen[rows, None]).squeeze(1)
                log_ratio = logp - logp_old[rows]
                ratio = log_ratio.exp()
                a = adv_t[rows]
                policy_loss = -torch.min(ratio * a, ratio.clamp(1 - args.clip, 1 + args.clip) * a).mean()
                entropy = -(logp_all.exp() * logp_all).sum(-1).mean()
                value_loss = 0.5 * (value - ret_t[rows]).pow(2).mean()
                loss = policy_loss + args.value_coef * value_loss - args.entropy * entropy
                optimizer.zero_grad(set_to_none=True)
                loss.backward()
                grad_norm = torch.nn.utils.clip_grad_norm_(net.parameters(), args.max_grad)
                if not (torch.isfinite(loss) and torch.isfinite(grad_norm)):
                    skipped += 1
                    continue
                optimizer.step()
                with torch.no_grad():
                    stats["policy"].append(policy_loss.item())
                    stats["value"].append(value_loss.item())
                    stats["entropy"].append(entropy.item())
                    stats["kl"].append(((ratio - 1) - log_ratio).mean().item())
                    stats["clip"].append(((ratio - 1).abs() > args.clip).float().mean().item())
                if args.target_kl and stats["kl"][-1] > 1.5 * args.target_kl:
                    kl_stop = True  # the policy moved far enough from the one that collected the rollout
                    break
        update_time = time.time() - update_start

        if args.snapshot_every and update % args.snapshot_every == 0:
            pool.append({k: v.detach().clone() for k, v in net.state_dict().items()})
            if len(pool) > args.pool_size:
                pool.pop(random.randrange(len(pool) - 1))  # always keep the newest
        record = {
            "update": update, "decisions": decisions, "minutes": (time.time() - started) / 60,
            "sps": steps * n / (rollout_time + update_time), "rollout_sps": steps * n / rollout_time,
            "trained": len(flat), "episode_length": float(np.mean(lengths)) if lengths else 0.0,
            "overflows": env.overflows(), "skipped": skipped, "epochs": epochs, "kl_stop": kl_stop, "lr": lr,
            **{k: float(np.mean(v)) if v else float("nan") for k, v in stats.items()},
        }
        for group, history in results.items():
            if history:
                h = np.array(history)
                record[f"win_{GROUP_NAMES[group]}"] = float((h > 0).mean())
                record[f"draw_{GROUP_NAMES[group]}"] = float((h == 0).mean())
        log.write(json.dumps(record) + "\n")
        log.flush()
        wins = "  ".join(f"{k[4:]} {v:.2f}" for k, v in record.items() if k.startswith("win_"))
        print(f"u{update:5d}  {decisions / 1e6:7.2f}M  {record['sps']:6.0f}/s  len {record['episode_length']:5.1f}  "
              f"pi {record['policy']:+.3f}  v {record['value']:.3f}  ent {record['entropy']:.2f}  "
              f"kl {record['kl']:.4f}  clip {record['clip']:.2f}  win[{wins}]", flush=True)

        if not all(torch.isfinite(p).all() for p in net.parameters()):
            raise RuntimeError(f"update {update} produced non-finite weights; latest.pt keeps the last good model")
        checkpoint = {"model": net.state_dict(), "optimizer": optimizer.state_dict(), "update": update,
                      "decisions": decisions, "args": vars(args), "layout": asdict(lay)}
        save(checkpoint, run_dir / "latest.pt")
        if args.save_every and update % args.save_every == 0:
            save(checkpoint, run_dir / f"update_{update:05d}.pt")
    log.close()
    env.close()


if __name__ == "__main__":
    main()
