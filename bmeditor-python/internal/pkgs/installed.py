# The packages of the environment that runs this, as JSON. Standard library
# only: a venv made by uv has no pip to ask.
import json
import re
import sys
from importlib import metadata


def norm(name):
    return re.sub(r"[-_.]+", "-", name).lower()


found = {}
for d in metadata.distributions():
    name = d.metadata["Name"]
    if not name or norm(name) in found:
        continue
    needs = []
    for r in d.requires or []:
        if "extra ==" in r or "extra==" in r:
            continue
        m = re.match(r"[A-Za-z0-9][A-Za-z0-9._-]*", r)
        if m:
            needs.append(norm(m.group()))
    url, editable = "", False
    try:
        info = json.loads(d.read_text("direct_url.json") or "{}")
        url = info.get("url", "")
        editable = bool(info.get("dir_info", {}).get("editable"))
        vcs = info.get("vcs_info")
        if vcs:
            url = "%s+%s@%s" % (vcs.get("vcs", "git"), url, vcs.get("commit_id", ""))
    except ValueError:
        pass
    found[norm(name)] = {
        "name": name,
        "version": d.version,
        "summary": d.metadata["Summary"] or "",
        "requires": sorted(set(needs)),
        "url": url,
        "editable": editable,
    }
needed = {n for p in found.values() for n in p["requires"]}
for key, p in found.items():
    p["top"] = key not in needed
json.dump(sorted(found.values(), key=lambda p: norm(p["name"])), sys.stdout)
