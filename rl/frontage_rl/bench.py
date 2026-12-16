"""Throughput of the environment bridge and of policy inference.

    .venv\\Scripts\\python -m frontage_rl.bench
"""

from __future__ import annotations

import argparse
import time

import numpy as np
import torch

from .env import GREEDY_BOT, VecEnv
from .model import PolicyNet
from .train import env_tensors


def measure(env: VecEnv, pick, seconds: float) -> tuple[float, float]:
    env.reset()
    decisions = episodes = 0
    start = time.perf_counter()
    while time.perf_counter() - start < seconds:
        env.step(pick(env))
        decisions += env.envs
        episodes += int(env.done.sum())
    elapsed = time.perf_counter() - start
    return decisions / elapsed, episodes / elapsed


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--envs", type=int, nargs="+", default=[64, 256, 1024])
    p.add_argument("--seconds", type=float, default=4)
    p.add_argument("--device", default="cuda" if torch.cuda.is_available() else "cpu")
    args = p.parse_args(argv)
    rng = np.random.default_rng(0)

    def random_pick(env: VecEnv) -> np.ndarray:
        return (rng.random(env.envs) * env.counts).astype(np.int32)

    device = torch.device(args.device)
    torch.backends.cudnn.allow_tf32 = True
    torch.backends.cuda.matmul.allow_tf32 = True
    for envs in args.envs:
        with VecEnv(envs, seed=1) as env:
            net = PolicyNet(env.layout).to(device).to(memory_format=torch.channels_last).eval()

            def policy_pick(env: VecEnv) -> np.ndarray:
                # Same precision as the training rollout.
                with torch.no_grad(), torch.autocast("cuda", torch.bfloat16, enabled=device.type == "cuda"):
                    logits = net(*env_tensors(env, device))[0].float()
                    return torch.distributions.Categorical(logits=logits).sample().cpu().numpy()

            raw = measure(env, random_pick, args.seconds)
            inferred = measure(env, policy_pick, args.seconds)
        print(f"envs {envs:5d}  env only {raw[0]:8.0f} decisions/s ({raw[1]:5.0f} games/s)  "
              f"env+policy[{device.type}] {inferred[0]:8.0f} decisions/s", flush=True)
    with VecEnv(256, seed=1, opponents=[GREEDY_BOT] * 256) as env:
        raw = measure(env, random_pick, args.seconds)
    print(f"envs   256  vs greedy bot {raw[0]:8.0f} learner decisions/s ({raw[1]:5.0f} games/s)")


if __name__ == "__main__":
    main()
