#!/bin/sh
# What bmeditor-python's end-to-end tests run besides Go: uv, which makes
# the environments and installs basedpyright, Ruff and debugpy for them. A
# test skips without it, so a machine without uv still passes.
set -eu
pipx install uv==0.13.1
uv --version
