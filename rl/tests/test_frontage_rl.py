"""Run from rl/:  .venv\\Scripts\\python -m unittest discover -s tests"""

import json
import shutil
import tempfile
import unittest
from pathlib import Path

import numpy as np
import torch

from frontage_rl.env import ACTION_END, GREEDY_BOT, RANDOM_BOT, SELF_PLAY, VecEnv, layout, load_library
from frontage_rl.evaluate import record
from frontage_rl.matchups import leader_names, round_robin, scores
from frontage_rl.model import NEG_INF, PolicyNet
from frontage_rl.search import turn_lookahead
from frontage_rl.train import RUNS, compute_advantages, env_tensors, main


class EnvTest(unittest.TestCase):
    def test_rows_hold_legal_commands_and_episodes_finish(self):
        rng = np.random.default_rng(0)
        with VecEnv(6, seed=4, opponents=[SELF_PLAY, GREEDY_BOT, RANDOM_BOT] * 2) as env:
            env.reset()
            finished = 0
            for _ in range(1500):
                for i, count in enumerate(env.counts):
                    self.assertGreaterEqual(count, 1)
                    self.assertEqual(env.actions[i, count - 1, 0], ACTION_END)
                    self.assertTrue((env.actions[i, count:] == -1).all())
                    self.assertTrue(((env.actions[i, :count, 0] >= 0) & (env.actions[i, :count, 0] <= 4)).all())
                choices = (rng.random(env.envs) * env.counts).astype(np.int32)
                ending = rng.random(env.envs) < 0.15
                choices[ending] = env.counts[ending] - 1
                env.step(choices)
                finished += int(env.done.sum())
                self.assertTrue(((env.winners >= 0) == (env.done == 1)).all())
            self.assertGreater(finished, 0)
            described = env.describe(0)
            self.assertEqual(len(described["legal"]), env.counts[0])
            with self.assertRaises(RuntimeError):
                env.step(env.counts.copy())  # one past the last legal command

    def test_invalid_config_is_reported(self):
        with self.assertRaises(RuntimeError):
            VecEnv(0)
        with self.assertRaises(RuntimeError):
            VecEnv(1, mode="story")

    def test_duel_episodes_finish(self):
        rng = np.random.default_rng(1)
        with VecEnv(4, seed=2, mode="duel", opponents=[SELF_PLAY, GREEDY_BOT, RANDOM_BOT, SELF_PLAY]) as env:
            env.reset()
            self.assertEqual(env.describe(0)["state"]["state"]["battle"]["objective"], "duel")
            finished = 0
            for _ in range(3000):
                choices = (rng.random(env.envs) * env.counts).astype(np.int32)
                ending = rng.random(env.envs) < 0.15
                choices[ending] = env.counts[ending] - 1
                env.step(choices)
                finished += int(env.done.sum())
            self.assertGreater(finished, 0)

    def test_replays_list_every_command_of_a_finished_game(self):
        with VecEnv(2, seed=3, generation=None, opponents=[GREEDY_BOT, SELF_PLAY]) as env:
            env.reset()
            with self.assertRaises(RuntimeError):
                env.replay(0)  # not recording
        with tempfile.TemporaryDirectory() as out:
            net = PolicyNet(layout(load_library()), width=32, blocks=1).eval()
            net.mode = "duel"
            paths = record(net, "net", Path(out), 3, 5, torch.device("cpu"), True, "default", "greedy")
            index = json.loads((Path(out) / "index.json").read_text(encoding="utf-8"))
            self.assertEqual([entry["file"] for entry in index], [path.name for path in paths])
            for path, entry in zip(paths, index):
                lines = [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines()]
                self.assertEqual(lines[0], {"format": "frontage-replay", "version": 1})
                self.assertNotIn("command", lines[1])
                self.assertEqual(lines[1]["state"]["phase"], "leader_select")
                self.assertTrue(lines[2]["command"].startswith("leader "))
                # header, initial state, two leader picks, then every decision of both sides
                self.assertEqual(len(lines), entry["length"] + 4)
                self.assertEqual(sorted(entry["players"]), ["greedy", "net"])
                self.assertEqual(lines[-1]["state"]["battle"]["objective"], "duel")
                winner = lines[-1]["state"]["battle"]["winner"]
                self.assertTrue(winner == entry["winner"] or (entry["winner"] == 2 and winner == -1))

    def test_round_robin_plays_each_pairing_from_both_seats(self):
        names = leader_names("duel")
        self.assertEqual(len(names), len(set(names)))
        n = len(names)
        net = PolicyNet(layout(load_library()), width=32, blocks=1).eval()
        net.mode = "duel"
        counts = round_robin(net, n, 3, n * (n - 1), 7, torch.device("cpu"), True)
        played = counts.sum(-1)
        for a in range(n):
            for b in range(n):  # of 3 games, the lower index moves first in 2
                self.assertEqual(played[a, b], 0 if a == b else 2 if a < b else 1)
        score, games = scores(counts)
        others = ~np.eye(n, dtype=bool)
        np.testing.assert_allclose((score + score.T)[others], 1)
        self.assertTrue((games[others] == 3).all())


class LookaheadTest(unittest.TestCase):
    def test_fork_copies_games_without_changing_them(self):
        with VecEnv(2, seed=5, mode="duel") as env:
            env.reset()
            board = env.board.copy()
            choices = np.array([[0, -1], [env.counts[1] - 1, 0]])
            with env.fork(choices) as sandbox:
                self.assertEqual(sandbox.envs, 4)
                self.assertEqual((sandbox.done[1], sandbox.winners[1]), (1, -1))  # the empty row
                self.assertEqual(sandbox.done[0], 0)
                np.testing.assert_array_equal(env.board, board)
                self.assertNotEqual(sandbox.sides[2], env.sides[1])  # "end" passed the turn
                before = sandbox.board.copy()
                step = np.full(4, -1, np.int32)
                step[0] = sandbox.counts[0] - 1
                sandbox.step(step)
                np.testing.assert_array_equal(sandbox.board[2:], before[2:])  # rows given -1 stay
            children = env.expand(choices)
            self.assertEqual(children.sides[1], -1)
            np.testing.assert_array_equal(children.board[2], before[2])

    def test_lookahead_only_moves_candidate_logits(self):
        net = PolicyNet(layout(load_library()), width=32, blocks=1).eval()
        net.mode, net.shaping, net.shaping_scale = "duel", 0.3, 20.0
        with VecEnv(3, seed=6, mode="duel") as env, torch.no_grad():
            env.reset()
            logits, value = net(*env_tensors(env, torch.device("cpu")))
            improved = turn_lookahead(net, env, logits, value, k=3, temperature=0.1)
            moved = (improved != logits).sum(1)
            self.assertTrue((moved <= 2).all())
            for i, count in enumerate(env.counts):
                self.assertEqual(improved[i, count - 1], logits[i, count - 1])  # "end" keeps its score


class ModelTest(unittest.TestCase):
    def test_padding_commands_are_masked(self):
        with VecEnv(4, seed=1) as env:
            env.reset()
            net = PolicyNet(env.layout, width=32, blocks=2)
            logits, value = net(*env_tensors(env, torch.device("cpu")))
            self.assertEqual(value.shape, (4,))
            for i, count in enumerate(env.counts):
                self.assertTrue((logits[i, count:] <= NEG_INF / 2).all())
                self.assertTrue(torch.isfinite(logits[i, :count]).all())


class AdvantageTest(unittest.TestCase):
    def test_terminal_reward_reaches_both_players(self):
        # One game: P1, P1, P2, P1, P2, then P1 wins on the last step.
        sides = np.array([[0], [0], [1], [0], [1], [0]], np.int32)
        steps = len(sides)
        done = np.zeros((steps, 1), bool)
        done[-1] = True
        winners = np.full((steps, 1), -1, np.int32)
        winners[-1] = 0
        zeros = np.zeros((steps, 1), np.float32)
        adv = compute_advantages(np.ones((steps, 1), bool), sides, zeros, zeros, done, winners,
                                 np.array([0]), np.zeros(1), np.zeros(1), gamma=1.0, lam=1.0)
        np.testing.assert_allclose(adv[:, 0], [1, 1, -1, 1, -1, 1])

    def test_opponent_steps_are_skipped_and_cut_trajectories_bootstrap(self):
        sides = np.array([[0], [1], [0]], np.int32)
        valid = np.array([[True], [False], [True]])
        values = np.array([[0.5], [9.0], [0.25]], np.float32)
        zeros = np.zeros((3, 1), np.float32)
        no_end = np.zeros((3, 1), bool)
        # The final observation belongs to P2 with value 0.8, so P1's view is -0.8.
        adv = compute_advantages(valid, sides, zeros, values, no_end, np.full((3, 1), -1, np.int32),
                                 np.array([1]), np.zeros(1), np.array([0.8]), gamma=1.0, lam=1.0)
        np.testing.assert_allclose(adv[2, 0], -0.8 - 0.25, rtol=1e-6)
        np.testing.assert_allclose(adv[0, 0], 0.25 - 0.5 + adv[2, 0], rtol=1e-6)
        self.assertEqual(adv[1, 0], 0)


class TrainTest(unittest.TestCase):
    def test_a_few_updates_run_and_save(self):
        run = "unittest-smoke"
        try:
            main(["--run", run, "--envs", "8", "--steps", "8", "--total", "192", "--minibatch", "32",
                  "--width", "32", "--blocks", "1", "--snapshot-every", "1", "--mode", "duel", "--device", "cpu"])
            self.assertTrue((RUNS / run / "latest.pt").exists())
            self.assertEqual(len((RUNS / run / "log.jsonl").read_text().splitlines()), 3)
        finally:
            shutil.rmtree(RUNS / run, ignore_errors=True)

    def test_a_one_sample_remainder_does_not_break_the_update(self):
        # 8 self-play envs x 8 steps = 64 samples; slicing by 63 used to leave one sample whose std was NaN.
        run = "unittest-remainder"
        try:
            main(["--run", run, "--envs", "8", "--steps", "8", "--total", "128", "--minibatch", "63",
                  "--greedy-share", "0", "--random-share", "0", "--pool-share", "0",
                  "--width", "32", "--blocks", "1", "--device", "cpu"])
            for line in (RUNS / run / "log.jsonl").read_text().splitlines():
                record = json.loads(line)
                self.assertEqual(record["trained"], 64)
                self.assertTrue(np.isfinite(record["policy"]) and record["skipped"] == 0, record)
        finally:
            shutil.rmtree(RUNS / run, ignore_errors=True)


if __name__ == "__main__":
    unittest.main()
