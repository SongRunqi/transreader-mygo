#!/usr/bin/env python3
"""Build the icons the app ships, from the chosen pair in ref/.

For the hand-drawn vector alternative, run vector.py instead.
"""
import os, runpy
runpy.run_path(os.path.join(os.path.dirname(os.path.abspath(__file__)), "ref", "install.py"), run_name="__main__")
