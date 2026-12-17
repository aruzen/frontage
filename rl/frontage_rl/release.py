"""Freeze a checkpoint as a release model that other code can load without the training run.

    .venv\\Scripts\\python -m frontage_rl.release runs\\duel-v2-cont\\latest.pt --name duel

It writes models/<name>.pt (weights, network size, observation layout, and
where they came from, without the optimizer), the same weights as
models/<name>.safetensors for the Go implementation, models/<name>.samples.json
(reference observations with the logits and value the network gives them, to
check another implementation of the forward pass or of the observation), and
adds the model to models/manifest.json.
"""

from __future__ import annotations

import argparse
import dataclasses
import hashlib
import json
import subprocess
from datetime import date
from pathlib import Path

import numpy as np
import torch

from .env import API_VERSION, GREEDY_BOT, VecEnv, default_generation, layout, load_library
from .evaluate import load_policy
from .train import env_tensors

ROOT = Path(__file__).resolve().parents[2]
MODELS = ROOT / "rl" / "models"
OBSERVE = ROOT / "internal" / "maingame" / "observe.go"


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def write_safetensors(path: Path, tensors: dict[str, torch.Tensor], metadata: dict[str, str]) -> None:
    """The safetensors layout (an 8-byte little-endian header size, a JSON header, raw
    little-endian float32 data), written by hand so the package is not needed.
    Go reads it in internal/policy."""
    header: dict = {"__metadata__": metadata}
    blobs, offset = [], 0
    for name, tensor in tensors.items():
        data = tensor.detach().cpu().float().contiguous().numpy().astype("<f4").tobytes()
        header[name] = {"dtype": "F32", "shape": list(tensor.shape), "data_offsets": [offset, offset + len(data)]}
        blobs.append(data)
        offset += len(data)
    encoded = json.dumps(header, separators=(",", ":")).encode()
    encoded += b" " * (-len(encoded) % 8)
    with path.open("wb") as out:
        out.write(len(encoded).to_bytes(8, "little"))
        out.write(encoded)
        for blob in blobs:
            out.write(blob)


def git_commit() -> str | None:
    try:
        return subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, capture_output=True, text=True,
                              check=True).stdout.strip()
    except (OSError, subprocess.CalledProcessError):
        return None


def samples(net, count: int, seed: int, every: int) -> dict:
    """Observations from one game of the network against the greedy bot, every few decisions.

    config is the environment the game ran in and choices every command index
    the network picked, so the Go test internal/rlenv can replay the game and
    check that today's observation code still writes the same numbers.
    """
    config = {"envs": 1, "seed": seed, "mode": net.mode, "generation": default_generation(),
              "opponents": [GREEDY_BOT]}
    found: list[dict] = []
    choices: list[int] = []
    with VecEnv(1, seed=seed, mode=net.mode, opponents=[GREEDY_BOT]) as env, torch.no_grad():
        env.reset()
        while len(found) < count:
            logits, value = net(*env_tensors(env, torch.device("cpu")))
            n = int(env.counts[0])
            if len(choices) % every == 0:
                found.append({
                    "step": len(choices),
                    "legal": env.describe(0)["legal"],
                    "board": env.board[0].tolist(),
                    "global": env.global_[0].tolist(),
                    "hand": env.hand[0].tolist(),
                    "actions": env.actions[0, :n].tolist(),
                    "logits": logits[0, :n].tolist(),
                    "value": float(value[0]),
                })
            choice = int(logits.argmax(-1)[0])
            if len(found) < count:
                choices.append(choice)
                env.step(np.array([choice]))
                if env.done[0]:
                    raise RuntimeError("the sample game ended early; use fewer samples or a smaller interval")
    return {"config": config, "choices": choices, "samples": found}


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("checkpoint")
    p.add_argument("--name", required=True, help="file name in models/, e.g. duel or ctf")
    p.add_argument("--out", type=Path, default=MODELS)
    p.add_argument("--samples", type=int, default=4)
    p.add_argument("--seed", type=int, default=777)
    args = p.parse_args(argv)

    source = Path(args.checkpoint)
    state = torch.load(source, map_location="cpu", weights_only=False)
    current = dataclasses.asdict(layout(load_library()))
    if state["layout"] != current:
        p.error(f"the checkpoint was trained on layout {state['layout']}, the DLL now observes {current}")
    net = load_policy(str(source), torch.device("cpu")).float()

    args.out.mkdir(parents=True, exist_ok=True)
    model_path = args.out / f"{args.name}.pt"
    torch.save({
        "model": {k: v.float() for k, v in net.state_dict().items()},
        "args": {"mode": net.mode, "width": state["args"]["width"], "blocks": state["args"]["blocks"],
                 "shaping": net.shaping, "shaping_scale": net.shaping_scale},
        "layout": state["layout"],
    }, model_path)
    weights_path = args.out / f"{args.name}.safetensors"
    write_safetensors(weights_path, net.state_dict(), {
        "mode": net.mode, "width": str(state["args"]["width"]), "blocks": str(state["args"]["blocks"]),
        "layout": json.dumps(state["layout"]), "shaping": str(net.shaping), "shaping_scale": str(net.shaping_scale)})
    reloaded = load_policy(str(model_path), torch.device("cpu"))
    sample_path = args.out / f"{args.name}.samples.json"
    found = samples(reloaded, args.samples, args.seed, every=7)
    sample_path.write_text(json.dumps({"mode": net.mode, "layout": state["layout"], **found}), encoding="utf-8")

    manifest_path = args.out / "manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8")) if manifest_path.exists() else {}
    manifest[args.name] = {
        "file": model_path.name,
        "sha256": sha256(model_path),
        "weights": weights_path.name,
        "weights_sha256": sha256(weights_path),
        "samples": sample_path.name,
        "mode": net.mode,
        "released": date.today().isoformat(),
        "source": str(source.resolve().relative_to(ROOT)).replace("\\", "/"),
        "run": state["args"]["run"],
        "update": state["update"],
        "decisions": state["decisions"],
        "width": state["args"]["width"],
        "blocks": state["args"]["blocks"],
        "layout": state["layout"],
        "rl_api_version": API_VERSION,
        "git_commit": git_commit(),
        "observe_go_sha256": sha256(OBSERVE),
    }
    manifest_path.write_text(json.dumps(manifest, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"{model_path}  {model_path.stat().st_size / 1e6:.1f} MB  {net.mode}  update {state['update']}")
    print(f"{weights_path}  {weights_path.stat().st_size / 1e6:.1f} MB")
    print(f"{sample_path}  {len(found['samples'])} samples")
    print(manifest_path)


if __name__ == "__main__":
    main()
