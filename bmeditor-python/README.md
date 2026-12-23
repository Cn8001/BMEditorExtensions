# Python

Python for [BMEditor](https://github.com/Cn8001/BMEditor-Releases) 0.2.0 or
later. Nothing has to be installed first: the extension brings its language
server, formatter, debugger and, where there is none, uv and Python itself.
What it brings stays in its own data folder, never in your environments.

## Start

Open a folder with Python in it, or make a new **Python**
project (uv, pytest). The first Python file
opened installs the language server, about 300 MB; Output shows how it goes.

| Keys | |
|---|---|
| F5, Ctrl+F5 | Run, debug the selected configuration (the other way round before BMEditor 0.2.2) |
| Ctrl+Shift+F10 | Run this file |
| F10 | Start and stop on the first line |
| Shift+Alt+F | Format with Ruff |

The **Python** panel has three tabs for every day: **Run**,
**Packages** and **Tests**. **More** has the rest, each with a line that says
what it is for: run options, Python versions, slow code, memory, attaching.
The **Python** button in the top bar opens it in a window of its own;
**Keep at the bottom** puts it in the bottom panel for good, and
**Open in a window** takes it out again. Where there is more than one thing to
run, the arrow beside Debug and the list in Run pick it.

## Warnings

**Warnings** in Settings is Basic by default, which does not ask for types.
A project can have a level of its own: in the **Python** panel under **More**,
or in its Project Settings. A `typeCheckingMode` in its pyproject.toml or
pyrightconfig.json comes before Settings, and the panel's pick before all.

## Environments and packages

The status bar shows the Python in use, at the right; a click changes it. That
needs a BMEditor after 0.2.1; before, use **More**, **Python versions**.

The interpreter is the one picked there, else the project's
`.venv` or `venv`, else the active environment, else the first on PATH.
Environments made by uv, pyenv, conda and Poetry are found too. Packages are
never installed into the system's Python: the extension offers a `.venv`.

**Package manager** in Settings is Auto by default:

| Project | Used |
|---|---|
| has `uv.lock` or `[tool.uv]` | `uv add`, `uv remove`, `uv sync`, `uv lock` |
| other, uv is installed | `uv pip` |
| other, no uv | `pip` |

Conda, Poetry and Pipenv environments can be used, but their lock files are
not changed: packages go in with pip.

On an import that is not installed, the quick fix **Install** adds its package.
Where the package's name is not known, it asks for it.

**Create requirements.txt**, in Packages under **Options**, writes the environment's top-level packages, all
of them (freeze), or what the project imports. Imports whose package is not
known are named, not guessed. A file that is there is never replaced without
asking.

## Run options

The open file, and the Django, Flask and FastAPI apps found in the project,
can be run at once. Configurations add arguments, environment, a `.env` file,
the working folder and Python's own options. They are saved in
`.bmeditor-python.json`, which can be committed. `[project.scripts]` in
pyproject.toml are listed as well. `input()` reads the line under the output.

## Debugging

Breakpoints with conditions, hit counts and log messages, exceptions, and
stepping through your own code only (a setting). `input()` reads what is
typed in the Debug Console. Servers are debugged and profiled without their
reloader, because the editor follows one process; child processes run
without the debugger.

To attach, start the program with `python -m debugpy --listen 5678 app.py`
and use **More**, **Connect to a debugger**. Attaching to a process that was not started
so is in **More** under **Programs already running**; on Linux it needs gdb and
the right to look into the process.

## Tests

pytest where it is installed, else unittest. Each test has links to run and
debug it in the editor, and failures go to Problems.

## Profiling

- **Find slow code** samples every thread many times a second: a flame graph, functions
  and lines, with the cost beside each line in the editor. C code that does
  not let go of Python's lock delays the samples.
- **Find memory use** shows the lines that hold the most, near the peak and at the end.
- **Programs already running** records a program that already runs, with py-spy. Linux
  allows that only for root by default, and macOS always; the extension then
  gives the command to run in a terminal, and **Open** shows its file.

Stop keeps what was measured so far.

## Developing

```
npm install
make test   # needs uv for the end-to-end tests, which skip without it
bmx dev     # build for this system and install it in BMEditor, then reload the window
bmx check   # install it from a clean clone, as BMEditor does from git
bmx pack    # python-<version>.zip, for every system, to publish
```
