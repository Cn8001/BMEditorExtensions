# Changelog

## 0.1.0

- Completion with auto import, types, usages, rename, semantic colours and
  inlay hints from basedpyright; lint, quick fixes, import sorting and
  formatting from Ruff. Both install by themselves.
- Environments: find, pick, create, recreate and delete them, with a Python
  downloaded by uv when there is none.
- Packages with uv or pip: install, upgrade, uninstall, check for updates.
  A quick fix installs the package of an import that is missing.
  A uv project (uv.lock) without its .venv is offered uv sync.
- requirements.txt: install it, see what is missing, and create it from the
  environment or from the project's imports.
- Run configurations for files, modules, pytest, Django, Flask, FastAPI and
  shell commands, saved with the project; pyproject.toml scripts as tasks.
- Debugging with debugpy, with input() in the Debug Console, and attaching
  to a process or a port.
- pytest and unittest: a tree, links over each test, failures in Problems.
- Profiling: a flame graph, hot functions and lines, memory by line, and
  py-spy for a program that already runs.
- The Python in use at the right of the status bar: a click changes it (needs
  a BMEditor after 0.2.1).
- The panel opens in a window of its own, or docked at the bottom, where its
  tab is there only for projects with Python.
- uv.lock has the Python icon and TOML colours.
- Warnings do not ask for types by default, also in a project with a
  [tool.pyright] of its own; the level can be picked for each project.
- Three tabs for every day, Run, Packages and Tests, and the rest under More.
