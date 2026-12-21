#!/usr/bin/env python3
"""Fail CI when Go, Python, or combined coverage drops below the recorded baseline.

Baseline recorded on main after #135 / PR #145:
- Coveralls combined: 86.28% (629 of 729 relevant lines)
- Coveralls Go: 83.305%
- Coveralls Python: 98.592%

The workflow enforces the same coverage reports uploaded to Coveralls:
- Go statement coverage from profile.cov
- Python line coverage from coverage-python.xml
- Combined coverage from those two reports together
"""

from __future__ import annotations

import argparse
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

# Current measured floors from the Coveralls input reports on main.
PYTHON_COVERED_FLOOR = 140
PYTHON_TOTAL_FLOOR = 142
GO_COVERED_FLOOR = 276
GO_TOTAL_FLOOR = 332
COMBINED_COVERED_FLOOR = 416
COMBINED_TOTAL_FLOOR = 474


def python_counts(path: Path) -> tuple[int, int]:
    root = ET.parse(path).getroot()
    return int(root.attrib["lines-covered"]), int(root.attrib["lines-valid"])


def go_counts(path: Path) -> tuple[int, int]:
    covered = 0
    total = 0
    for line in path.read_text().splitlines():
        if not line or line.startswith("mode:"):
            continue
        parts = line.split()
        statements = int(parts[-2])
        count = int(parts[-1])
        total += statements
        if count > 0:
            covered += statements
    return covered, total


def percent(covered: int, total: int) -> float:
    if total == 0:
        return 0.0
    return covered / total * 100


def check(label: str, covered: int, total: int, covered_floor: int, total_floor: int) -> bool:
    rate = percent(covered, total)
    floor = percent(covered_floor, total_floor)
    print(f"{label}: {covered}/{total} = {rate:.2f}% (floor {floor:.2f}%)")
    if rate + 1e-9 < floor:
        print(
            f"{label} coverage {rate:.2f}% is below the floor {floor:.2f}%",
            file=sys.stderr,
        )
        return False
    return True


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--python-report", type=Path)
    parser.add_argument("--go-report", type=Path)
    parser.add_argument(
        "--scope",
        choices=("python", "go", "combined"),
        required=True,
    )
    args = parser.parse_args()

    ok = True
    python_covered = python_total = 0
    go_covered = go_total = 0

    if args.scope in ("python", "combined"):
        if args.python_report is None:
            parser.error("--python-report is required for this scope")
        python_covered, python_total = python_counts(args.python_report)
        ok = check(
            "Python",
            python_covered,
            python_total,
            PYTHON_COVERED_FLOOR,
            PYTHON_TOTAL_FLOOR,
        ) and ok

    if args.scope in ("go", "combined"):
        if args.go_report is None:
            parser.error("--go-report is required for this scope")
        go_covered, go_total = go_counts(args.go_report)
        ok = check(
            "Go",
            go_covered,
            go_total,
            GO_COVERED_FLOOR,
            GO_TOTAL_FLOOR,
        ) and ok

    if args.scope == "combined":
        ok = check(
            "Combined",
            python_covered + go_covered,
            python_total + go_total,
            COMBINED_COVERED_FLOOR,
            COMBINED_TOTAL_FLOOR,
        ) and ok

    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
