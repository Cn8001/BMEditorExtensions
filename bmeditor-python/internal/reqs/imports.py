# What a project imports that is neither its own nor the standard library's,
# and which package each name comes from where the environment knows.
# Arguments: the project's folder.
import ast
import json
import os
import re
import sys
from importlib import metadata

root = os.path.abspath(sys.argv[1])
skip = {"node_modules", "__pycache__", "site-packages", "build", "dist"}

files, local = [], set()
for base, dirs, names in os.walk(root):
    dirs[:] = [
        d
        for d in dirs
        if d not in skip and not d.startswith(".") and not d.endswith(".egg-info")
        and not os.path.exists(os.path.join(base, d, "pyvenv.cfg"))
    ]
    py = [n for n in names if n.endswith((".py", ".pyw"))]
    # Any module or package folder of the project may be imported by its
    # bare name, from beside it or with its parent on the path.
    local.update(n.rsplit(".", 1)[0] for n in py)
    if py and base != root:
        for part in os.path.relpath(base, root).split(os.sep):
            local.add(part)
    files += [os.path.join(base, n) for n in py]

imports, broken = {}, []
for path in files:
    rel = os.path.relpath(path, root)
    try:
        with open(path, "rb") as f:
            tree = ast.parse(f.read())
    except (SyntaxError, ValueError, OSError):
        broken.append(rel)
        continue
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            found = [a.name for a in node.names]
        elif isinstance(node, ast.ImportFrom) and not node.level and node.module:
            found = [node.module]
        else:
            continue
        for name in found:
            imports.setdefault(name.split(".")[0], "%s:%d" % (rel, node.lineno))

std = set(getattr(sys, "stdlib_module_names", ())) | set(sys.builtin_module_names)
if not hasattr(sys, "stdlib_module_names"):  # Python 3.9 and older
    lib = os.path.dirname(os.__file__)
    for d in (lib, os.path.join(lib, "lib-dynload")):
        if os.path.isdir(d):
            std.update(re.split(r"\.", n)[0] for n in os.listdir(d) if n != "site-packages")
std.add("__future__")

owners = {}
for d in metadata.distributions():
    name = d.metadata["Name"]
    if not name:
        continue
    tops = (d.read_text("top_level.txt") or "").split()
    if not tops:
        tops = {str(f).split("/")[0].split(".")[0] for f in d.files or [] if str(f).endswith((".py", ".so", ".pyd", ".pyi"))}
    for t in tops:
        owners.setdefault(t, {"name": name, "version": d.version})

json.dump(
    {
        "imports": [
            {"name": n, "at": at, "package": owners.get(n)}
            for n, at in sorted(imports.items())
            if n not in std and n not in local
        ],
        "broken": broken,
    },
    sys.stdout,
)
