"""ctypes binding for build/frontage-rl.dll (see lib/rl and internal/rlenv)."""

from __future__ import annotations

import ctypes
import json
import os
from dataclasses import dataclass
from pathlib import Path

import numpy as np

SELF_PLAY, GREEDY_BOT, RANDOM_BOT = 0, 1, 2
ACTION_PLAY, ACTION_MOVE, ACTION_ATTACK, ACTION_SKILL, ACTION_END = range(5)
DRAW = 2
API_VERSION = 5

_BUFFERS = ("board", "global_", "hand", "actions", "counts", "sides", "potentials", "done", "winners", "lengths")


class _Batch(ctypes.Structure):
    _fields_ = [(name, ctypes.c_void_p) for name in _BUFFERS]


@dataclass(frozen=True)
class Layout:
    channels: int
    width: int
    global_size: int
    hand_slots: int
    card_size: int
    action_fields: int


def default_library_path() -> Path:
    override = os.environ.get("FRONTAGE_RL_DLL")
    if override:
        return Path(override)
    return Path(__file__).resolve().parents[2] / "build" / "frontage-rl.dll"


_library: ctypes.CDLL | None = None


def load_library(path: str | os.PathLike | None = None) -> ctypes.CDLL:
    global _library
    if _library is not None:
        return _library
    path = Path(path) if path else default_library_path()
    if not path.exists():
        raise FileNotFoundError(f"{path} がありません。tools/build-rl-env.ps1 でビルドしてください")
    lib = ctypes.CDLL(str(path))
    u64, i32p = ctypes.c_uint64, ctypes.POINTER(ctypes.c_int32)
    signatures = {
        "FrontageRLVersion": ([], ctypes.c_int),
        "FrontageRLLayout": ([i32p, ctypes.c_int], ctypes.c_int),
        "FrontageRLCreate": ([ctypes.c_char_p], u64),
        "FrontageRLMaxActions": ([u64], ctypes.c_int),
        "FrontageRLReset": ([u64, ctypes.POINTER(_Batch)], ctypes.c_int),
        "FrontageRLStep": ([u64, i32p, ctypes.POINTER(_Batch)], ctypes.c_int),
        "FrontageRLExpand": ([u64, ctypes.c_int, i32p, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p, i32p, i32p],
                             ctypes.c_int),
        "FrontageRLFork": ([u64, ctypes.c_int, i32p, ctypes.POINTER(_Batch)], u64),
        "FrontageRLSetOpponent": ([u64, ctypes.c_int, ctypes.c_int], ctypes.c_int),
        "FrontageRLOverflows": ([u64], ctypes.c_int64),
        "FrontageRLDescribe": ([u64, ctypes.c_int, ctypes.c_char_p, ctypes.c_int], ctypes.c_int),
        "FrontageRLReplay": ([u64, ctypes.c_int, ctypes.c_char_p, ctypes.c_int], ctypes.c_int),
        "FrontageRLError": ([u64, ctypes.c_char_p, ctypes.c_int], ctypes.c_int),
        "FrontageRLClose": ([u64], ctypes.c_int),
    }
    for name, (args, result) in signatures.items():
        function = getattr(lib, name)
        function.argtypes, function.restype = args, result
    if lib.FrontageRLVersion() != API_VERSION:
        raise RuntimeError(f"frontage-rl API {lib.FrontageRLVersion()} is not the expected {API_VERSION}")
    _library = lib
    return lib


def layout(library: ctypes.CDLL | None = None) -> Layout:
    lib = library or load_library()
    values = (ctypes.c_int32 * 8)()
    if lib.FrontageRLLayout(values, len(values)) != 6:
        raise RuntimeError("unexpected layout")
    return Layout(*values[:6])


def default_generation() -> dict:
    """Mirror of maingame.DefaultCardGeneration."""
    return {"DeckSize": 0, "ImplementedShare": 0.4, "OffCurveShare": 0.3, "UnstableDeckShare": 0.1}


class Children:
    """Buffers for VecEnv.expand, reused between calls."""

    def __init__(self, rows: int, k: int, lay: Layout):
        self.k = k
        self.board = np.zeros((rows, lay.channels, lay.width, lay.width), np.float32)
        self.global_ = np.zeros((rows, lay.global_size), np.float32)
        self.hand = np.zeros((rows, lay.hand_slots, lay.card_size), np.float32)
        self.sides = np.full(rows, -1, np.int32)
        self.winners = np.full(rows, -1, np.int32)


class VecEnv:
    """A batch of CTF battles stepped in parallel by Go.

    Observations are written in place into the arrays below; copy anything you
    keep before the next step. Each row is encoded from the side that must act
    (``sides``). When ``done`` is set, ``winners`` and ``lengths`` describe the
    episode that just ended and the row already holds the next episode.
    With ``record``, ``replay(i)`` returns row i's last finished game.
    ``leaders[i]`` fixes row i's (P1, P2) leader indexes, and so their starter decks.
    ``starter[i]`` deals row i the starter decks even when ``generation`` is set.
    """

    def __init__(self, envs: int, seed: int = 0, generation: dict | None | str = "default", mode: str = "ctf",
                 opponents: list[int] | None = None, max_actions: int = 256, max_decisions: int = 3000,
                 workers: int = 0, record: bool = False, leaders: list[tuple[int, int]] | None = None,
                 starter: list[bool] | None = None,
                 library: str | os.PathLike | None = None):
        self.lib = load_library(library)
        self.layout = layout(self.lib)
        if generation == "default":
            generation = default_generation()
        config = {"envs": envs, "seed": seed, "mode": mode, "generation": generation, "opponents": opponents or [],
                  "max_actions": max_actions, "max_decisions": max_decisions, "workers": workers,
                  "record": record, "leaders": [list(pair) for pair in leaders or []],
                  "starter": [bool(s) for s in starter or []]}
        self.handle = self.lib.FrontageRLCreate(json.dumps(config).encode())
        if not self.handle:
            raise RuntimeError(self._error(0))
        self._allocate(envs, self.lib.FrontageRLMaxActions(self.handle))

    def _allocate(self, envs: int, max_actions: int) -> None:
        self.envs = envs
        self.max_actions = max_actions
        lay = self.layout
        self.board = np.zeros((envs, lay.channels, lay.width, lay.width), np.float32)
        self.global_ = np.zeros((envs, lay.global_size), np.float32)
        self.hand = np.zeros((envs, lay.hand_slots, lay.card_size), np.float32)
        self.actions = np.zeros((envs, self.max_actions, lay.action_fields), np.int32)
        self.counts = np.zeros(envs, np.int32)
        self.sides = np.zeros(envs, np.int32)
        self.potentials = np.zeros(envs, np.float32)
        self.done = np.zeros(envs, np.uint8)
        self.winners = np.full(envs, -1, np.int32)
        self.lengths = np.zeros(envs, np.int32)
        self._batch = _Batch(*(getattr(self, name).ctypes.data for name in _BUFFERS))
        self._children: Children | None = None

    def _error(self, handle: int) -> str:
        buffer = ctypes.create_string_buffer(4096)
        self.lib.FrontageRLError(handle, buffer, len(buffer))
        return buffer.value.decode("utf-8", "replace")

    def _check(self, status: int) -> None:
        if status != 0:
            raise RuntimeError(self._error(self.handle))

    def reset(self) -> "VecEnv":
        self._check(self.lib.FrontageRLReset(self.handle, ctypes.byref(self._batch)))
        return self

    def step(self, choices: np.ndarray) -> "VecEnv":
        choices = np.ascontiguousarray(choices, dtype=np.int32)
        if choices.shape != (self.envs,):
            raise ValueError(f"expected {self.envs} choices, got {choices.shape}")
        pointer = choices.ctypes.data_as(ctypes.POINTER(ctypes.c_int32))
        self._check(self.lib.FrontageRLStep(self.handle, pointer, ctypes.byref(self._batch)))
        return self

    def expand(self, choices: np.ndarray) -> "Children":
        """Observe the positions one command away, without changing the environments.

        choices is (envs, k) legal command indexes, -1 for an unused slot. The
        result holds envs*k child observations in row order i*k+j from the side
        that acts next (children.sides, -1 when the game ended or the slot is
        unused) and children.winners (-1 while the game goes on, 2 for a draw).
        Built-in opponents do not move, so a child after "end" is the
        position the other side starts its turn from.
        """
        choices = np.ascontiguousarray(choices, dtype=np.int32)
        if choices.ndim != 2 or choices.shape[0] != self.envs:
            raise ValueError(f"expected ({self.envs}, k) choices, got {choices.shape}")
        k = choices.shape[1]
        if self._children is None or self._children.k != k:
            self._children = Children(self.envs * k, k, self.layout)
        c = self._children
        i32p = ctypes.POINTER(ctypes.c_int32)
        self._check(self.lib.FrontageRLExpand(
            self.handle, k, choices.ctypes.data_as(i32p), c.board.ctypes.data, c.global_.ctypes.data,
            c.hand.ctypes.data, c.sides.ctypes.data_as(i32p), c.winners.ctypes.data_as(i32p)))
        return c

    def fork(self, choices: np.ndarray) -> "VecEnv":
        """A sandbox of copied games for lookahead; this batch does not change.

        choices is (envs, k) legal command indexes, -1 for an empty row. Row
        i*k+j of the sandbox is env i's game after its j-th choice. Step the
        sandbox like any VecEnv, with -1 to leave a row as it is; a finished
        row keeps done set and its winner (-1 for an empty row) and takes no
        more commands. No opponent moves and no new game is dealt. Close it
        when done.
        """
        choices = np.ascontiguousarray(choices, dtype=np.int32)
        if choices.ndim != 2 or choices.shape[0] != self.envs:
            raise ValueError(f"expected ({self.envs}, k) choices, got {choices.shape}")
        sandbox = VecEnv.__new__(VecEnv)
        sandbox.lib, sandbox.layout, sandbox.handle, sandbox._children = self.lib, self.layout, 0, None
        sandbox._allocate(choices.size, self.max_actions)
        handle = self.lib.FrontageRLFork(self.handle, choices.shape[1],
                                         choices.ctypes.data_as(ctypes.POINTER(ctypes.c_int32)),
                                         ctypes.byref(sandbox._batch))
        if not handle:
            raise RuntimeError(self._error(self.handle))
        sandbox.handle = handle
        return sandbox

    def set_opponent(self, env: int, opponent: int) -> None:
        """Takes effect when the env's current episode ends."""
        self._check(self.lib.FrontageRLSetOpponent(self.handle, env, opponent))

    def overflows(self) -> int:
        return self.lib.FrontageRLOverflows(self.handle)

    def describe(self, env: int) -> dict:
        """The current game state and legal commands of one row."""
        return json.loads(self._text(self.lib.FrontageRLDescribe, env))

    def replay(self, env: int) -> str:
        """The last finished game of one row as frontage-replay JSON Lines.

        It is the format of ``frontage -record`` and ``FrontageGetGameReplay``:
        ``go run ./cmd/frontage -replay FILE`` and the frontend play it back.
        """
        return self._text(self.lib.FrontageRLReplay, env)

    def _text(self, function, env: int) -> str:
        size = 1 << 16
        while True:
            buffer = ctypes.create_string_buffer(size)
            needed = function(self.handle, env, buffer, size)
            if needed < 0:
                raise RuntimeError(self._error(self.handle))
            if needed < size:
                return buffer.value.decode("utf-8")
            size = needed + 1

    def close(self) -> None:
        if self.handle:
            self.lib.FrontageRLClose(self.handle)
            self.handle = 0

    def __enter__(self) -> "VecEnv":
        return self

    def __exit__(self, *_) -> None:
        self.close()

    def __del__(self) -> None:
        try:
            self.close()
        except Exception:
            pass
