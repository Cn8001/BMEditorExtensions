#!/bin/sh
# What bmeditor-c's tests run besides Go, on CI's Ubuntu: clangd for the
# language server's end-to-end tests, CMake and Ninja for the CMake
# provider's, make and the compilers for builds, LLDB for its debug adapter's. A test skips without its
# tool, so a machine without them still passes.
set -eu
sudo apt-get update -qq
sudo apt-get install -y -qq --no-install-recommends clangd cmake ninja-build make gcc g++ lldb
clangd --version
