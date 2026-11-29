#!/usr/bin/env python3
"""Build a team's agent package and run its shared experiment CLI."""

import argparse
from pathlib import Path
import shutil
import os
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--strategy-dir", help="Go package containing the team's agent and adapter")
    source.add_argument("--agent-file", action="append", help="agent source file; repeat for multiple files. The shared adapter is staged automatically")
    parser.add_argument("args", nargs=argparse.REMAINDER, help="flags passed to the experiment runner; put -- before them")
    options = parser.parse_args()
    command_args = options.args[1:] if options.args[:1] == ["--"] else options.args
    staging = tempfile.TemporaryDirectory(prefix="build-", dir=ROOT / "experiments" / "agenttest") if options.agent_file else None
    try:
        if options.agent_file:
            stage = Path(staging.name)
            for index, source_path in enumerate(options.agent_file):
                source_file = Path(source_path).resolve()
                if not source_file.is_file():
                    raise SystemExit(f"agent source file not found: {source_path}")
                shutil.copyfile(source_file, stage / f"agent_{index}.go")
            shutil.copyfile(ROOT / "experiments" / "agenttest" / "strategy_main.go.tmpl", stage / "experiment_main.go")
            package = "./" + stage.relative_to(ROOT).as_posix()
        else:
            strategy = (ROOT / options.strategy_dir).resolve()
            try:
                package = "./" + strategy.relative_to(ROOT).as_posix()
            except ValueError as exc:
                raise SystemExit("strategy directory must be inside the repository") from exc
        with tempfile.TemporaryDirectory(prefix="agent-experiment-") as tmp:
            binary = Path(tmp) / "agent-experiment"
            env = os.environ.copy()
            env["GOCACHE"] = str(Path(tmp) / "gocache")
            subprocess.run(["go", "build", "-tags", "agent", "-o", str(binary), package], cwd=ROOT, env=env, check=True)
            return subprocess.run([str(binary), *command_args], cwd=ROOT, env=env).returncode
    finally:
        if staging:
            staging.cleanup()


if __name__ == "__main__":
    raise SystemExit(main())
