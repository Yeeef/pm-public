#!/usr/bin/env python3
"""A stand-in for `agy -p` in tests: appends its arguments, stdin, working directory and any leaked ANTIGRAVITY_*
environment variables to $FAKE_AGY_LOG as one JSON line, then answers $FAKE_AGY_OUTPUT when it is set, else
"Summary <n>." (n counting its calls), or, when $FAKE_AGY_FAIL is set, fails with that text on stderr."""

import json
import os
import sys
from pathlib import Path

log = os.environ["FAKE_AGY_LOG"]
env = {k: v for k, v in os.environ.items() if k.startswith("ANTIGRAVITY_")}
with open(log, "a") as f:
    f.write(json.dumps({"args": sys.argv[1:], "stdin": sys.stdin.read(), "cwd": os.getcwd(), "env": env}) + "\n")
if os.environ.get("FAKE_AGY_FAIL"):
    print(os.environ["FAKE_AGY_FAIL"], file=sys.stderr)
    sys.exit(1)
print(os.environ.get("FAKE_AGY_OUTPUT") or f"Summary {len(Path(log).read_text().splitlines())}.")
