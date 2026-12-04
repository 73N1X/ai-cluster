#!/usr/bin/env python3
"""Compatibility import for the canonical Worker release verifier."""
import runpy
import sys
from pathlib import Path
scripts = Path(__file__).resolve().parents[1] / "development/worker/scripts"
sys.path.insert(0, str(scripts))
verify_worker_build = runpy.run_path(str(scripts / "verify_worker_build.py"))["verify_worker_build"]
