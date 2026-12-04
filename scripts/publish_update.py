#!/usr/bin/env python3
"""Compatibility entrypoint for the consolidated Stable source checkout."""
import runpy
import sys
from pathlib import Path
scripts = Path(__file__).resolve().parents[1] / "development/worker/scripts"
sys.path.insert(0, str(scripts))
runpy.run_path(str(scripts / "publish_update.py"), run_name="__main__")
