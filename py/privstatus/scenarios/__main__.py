"""Build scenarios: uv run python -m privstatus.scenarios [ID ...] [--out DIR] [--seed N]."""

import argparse
from pathlib import Path

from privstatus.paths import BUILD_DIR, SCENARIOS_DIR
from privstatus.scenarios.build import build, load_scenario


def main() -> None:
    p = argparse.ArgumentParser(description="Build scenario YAMLs into repos, chats and tickets.")
    p.add_argument("ids", nargs="*", help="scenario ids (default: all in scenarios/)")
    p.add_argument("--out", default=str(BUILD_DIR), help="output folder (default: build/)")
    p.add_argument("--seed", type=int, default=0, help="seed for the generated chats")
    args = p.parse_args()

    paths = [SCENARIOS_DIR / f"{i}.yaml" for i in args.ids] or sorted(SCENARIOS_DIR.glob("*.yaml"))
    for path in paths:
        root = build(load_scenario(path), Path(args.out), args.seed, path.parent)
        print(f"built {path.stem} → {root}")


if __name__ == "__main__":
    main()
