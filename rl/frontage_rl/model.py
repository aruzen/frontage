"""Policy-value network that scores each legal command.

The board goes through a residual CNN, the hand through a shared card MLP
(a DeepSets encoder), and every legal command is scored from the CNN features
at its source and target cells, the embedding of the card it plays, and its
kind. Nothing depends on card identities, so new cards need no new weights.
"""

from __future__ import annotations

import torch
from torch import nn
from torch.nn import functional as F

from .env import Layout

NEG_INF = -1e9


class ResBlock(nn.Module):
    def __init__(self, width: int):
        super().__init__()
        self.conv1 = nn.Conv2d(width, width, 3, padding=1)
        self.conv2 = nn.Conv2d(width, width, 3, padding=1)
        nn.init.zeros_(self.conv2.weight)
        nn.init.zeros_(self.conv2.bias)

    def forward(self, x: torch.Tensor) -> torch.Tensor:
        return F.relu(x + self.conv2(F.relu(self.conv1(x))))


def mlp(*sizes: int) -> nn.Sequential:
    layers: list[nn.Module] = []
    for i in range(len(sizes) - 1):
        layers.append(nn.Linear(sizes[i], sizes[i + 1]))
        if i < len(sizes) - 2:
            layers.append(nn.ReLU())
    return nn.Sequential(*layers)


class PolicyNet(nn.Module):
    def __init__(self, layout: Layout, width: int = 128, blocks: int = 4):
        super().__init__()
        self.layout = layout
        self.width = width
        self.cells = layout.width * layout.width
        self.global_in = mlp(layout.global_size, width, width)
        self.card_in = mlp(layout.card_size, width, width)
        self.stem = nn.Conv2d(layout.channels, width, 3, padding=1)
        self.context = nn.Linear(3 * width, width)
        self.blocks = nn.ModuleList(ResBlock(width) for _ in range(blocks))
        self.summary = mlp(4 * width, width, width)
        self.value_head = mlp(width, width, 1)
        self.kind = nn.Embedding(5, width)
        self.skill_slot = nn.Embedding(4, width)
        self.null_cell = nn.Parameter(torch.zeros(width))
        self.null_card = nn.Parameter(torch.zeros(width))
        # The first action layer is linear in each part, so the parts are
        # projected once per cell and card and only then gathered per command.
        self.source_in = nn.Linear(width, width, bias=False)
        self.target_in = nn.Linear(width, width, bias=False)
        self.card_proj = nn.Linear(width, width, bias=False)
        self.action_context = nn.Linear(width, width)
        self.action_out = mlp(width, width, 1)

    def trunk(self, board: torch.Tensor, global_: torch.Tensor, hand: torch.Tensor):
        """Shared features: per-cell features (B, cells, W), card embeddings, the summary, and the value."""
        g = self.global_in(global_)
        cards = self.card_in(hand)
        present = (hand[..., 0] > 0.5).unsqueeze(-1)
        held = present.sum(1).clamp(min=1)
        hand_mean = (cards * present).sum(1) / held
        hand_max = cards.masked_fill(~present, NEG_INF).max(1).values
        hand_max = torch.where(present.any(1), hand_max, torch.zeros_like(hand_max))

        x = self.stem(board) + self.context(torch.cat([g, hand_mean, hand_max], -1))[:, :, None, None]
        x = F.relu(x)
        for block in self.blocks:
            x = block(x)
        cells = x.flatten(2).transpose(1, 2)  # (B, cells, W)
        summary = self.summary(torch.cat([cells.mean(1), cells.max(1).values, g, hand_mean], -1))
        return cells, cards, summary, self.value_head(summary).squeeze(-1)

    def value(self, board: torch.Tensor, global_: torch.Tensor, hand: torch.Tensor) -> torch.Tensor:
        """The value alone, for positions whose commands are not needed (lookahead children)."""
        return self.trunk(board, global_, hand)[3]

    def forward(self, board: torch.Tensor, global_: torch.Tensor, hand: torch.Tensor,
                actions: torch.Tensor, counts: torch.Tensor) -> tuple[torch.Tensor, torch.Tensor]:
        """Returns masked logits (B, A) and values (B,).

        actions is (B, A, 5) with kind, hand slot, source cell, target cell, and
        skill slot; padding rows are ignored through counts.
        """
        batch, width = board.shape[0], self.width
        cells, cards, summary, value = self.trunk(board, global_, hand)

        actions = actions.long()
        cells = torch.cat([cells, self.null_cell.expand(batch, 1, width)], 1)
        cards = torch.cat([cards, self.null_card.expand(batch, 1, width)], 1)

        def gather(table: torch.Tensor, index: torch.Tensor, null: int) -> torch.Tensor:
            index = torch.where(index < 0, torch.full_like(index, null), index)
            return torch.gather(table, 1, index.unsqueeze(-1).expand(-1, -1, width))

        hidden = (gather(self.source_in(cells), actions[..., 2], self.cells)
                  + gather(self.target_in(cells), actions[..., 3], self.cells)
                  + gather(self.card_proj(cards), actions[..., 1], self.layout.hand_slots)
                  + self.kind(actions[..., 0].clamp(0, 4)) + self.skill_slot((actions[..., 4] + 1).clamp(0, 3)))
        hidden = F.relu(hidden + self.action_context(summary).unsqueeze(1))
        logits = self.action_out(hidden).squeeze(-1)
        legal = torch.arange(actions.shape[1], device=actions.device)[None, :] < counts[:, None]
        return logits.masked_fill(~legal, NEG_INF), value
