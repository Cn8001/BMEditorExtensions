# Tells the editor about tests as they are found and run: a pytest plugin
# (-p bmtests), and a unittest runner when run as a program
# (bmtests.py collect|run [ids]). Events are JSON lines to the address in
# BMEDITOR_TESTS, "port:token": the program's own output stays its own.
#
# A test's id is path::Class::name, with the full path of its file.
import json
import os
import socket
import sys
import time

_sock = None


def _connect():
    global _sock
    port, _, token = os.environ.pop("BMEDITOR_TESTS", "").partition(":")
    if port:
        _sock = socket.create_connection(("127.0.0.1", int(port)), 10)
        _sock.settimeout(None)
        _sock.sendall((token + "\n").encode())


def send(**event):
    if _sock:
        try:
            _sock.sendall((json.dumps(event) + "\n").encode())
        except OSError:
            pass


def _failure(text, path):
    # The deepest line of the traceback in the test's own file.
    import re

    line = 0
    for m in re.finditer(r'(?:File "([^"]+)", line (\d+))|(?:^([^\s:][^:\n]*\.py):(\d+): )', text, re.M):
        name, n = (m.group(1), m.group(2)) if m.group(1) else (m.group(3), m.group(4))
        if os.path.basename(name) == os.path.basename(path):
            line = int(n)
    return line


# pytest

def _id(item):
    path = str(getattr(item, "path", None) or item.fspath)
    return path + "::" + item.nodeid.split("::", 1)[-1]




def pytest_collection_finish(session):
    tests = []
    for item in session.items:
        path, line, _ = item.reportinfo()
        own = str(getattr(item, "path", None) or item.fspath)
        tests.append({"id": _id(item), "file": own, "line": (line or 0) + 1 if str(path) == own else 1})
    send(event="tests", tests=tests)


def pytest_collectreport(report):
    if report.failed:
        send(event="broken", id=report.nodeid, text=str(report.longrepr))


_items = {}


def pytest_runtest_protocol(item, nextitem):
    _items[item.nodeid] = item
    send(event="start", id=_id(item))


def pytest_runtest_logreport(report):
    if report.when != "call" and report.outcome == "passed":
        return
    item = _items.get(report.nodeid)
    if item is None:
        return
    outcome = report.outcome
    if hasattr(report, "wasxfail"):
        outcome = "skipped" if report.skipped else "passed"
    text = "" if outcome == "passed" else str(report.longrepr or "")
    message, line = "", 0
    if outcome == "failed":
        crash = getattr(report.longrepr, "reprcrash", None)
        message = crash.message if crash else text.strip().rsplit("\n", 1)[-1]
        own = str(getattr(item, "path", None) or item.fspath)
        line = crash.lineno if crash and os.path.abspath(str(crash.path)) == own else _failure(text, own)
        if report.when != "call":
            message = report.when + ": " + message
    elif outcome == "skipped" and isinstance(report.longrepr, tuple):
        message = str(report.longrepr[2])
    send(event="result", id=_id(item), outcome=outcome, seconds=report.duration, message=message, text=text, line=line)


# unittest

def _main():
    import inspect
    import traceback
    import unittest

    root = os.getcwd()
    sys.path.insert(0, root)

    def each(suite):
        for t in suite:
            if isinstance(t, unittest.TestSuite):
                yield from each(t)
            else:
                yield t

    def place(test):
        try:
            cls = type(test)
            path = os.path.abspath(inspect.getsourcefile(cls))
            fn = inspect.unwrap(getattr(cls, test._testMethodName))
            return path, cls.__name__ + "::" + test._testMethodName, fn.__code__.co_firstlineno
        except Exception:
            return "", test.id(), 1

    class Result(unittest.TextTestResult):
        def startTest(self, test):
            super().startTest(test)
            self.began = time.perf_counter()
            self.subs = []
            path, name, _ = place(test)
            self.at = path + "::" + name, path
            send(event="start", id=self.at[0])

        def tell(self, outcome, err=None, message=""):
            text = "".join(traceback.format_exception(*err)) if err else ""
            if err:
                message = traceback.format_exception_only(err[0], err[1])[-1].strip()
            send(event="result", id=self.at[0], outcome=outcome, seconds=time.perf_counter() - self.began, message=message, text=text, line=_failure(text, self.at[1]) if err else 0)

        def addSuccess(self, test):
            super().addSuccess(test)
            self.tell("passed")

        def addFailure(self, test, err):
            super().addFailure(test, err)
            self.tell("failed", err)

        def addError(self, test, err):
            super().addError(test, err)
            if hasattr(self, "at"):
                self.tell("failed", err)

        def addSkip(self, test, reason):
            super().addSkip(test, reason)
            if hasattr(self, "at"):
                self.tell("skipped", message=reason)

        def addSubTest(self, test, subtest, err):
            super().addSubTest(test, subtest, err)
            if err:
                self.tell("failed", err)

        def addExpectedFailure(self, test, err):
            super().addExpectedFailure(test, err)
            self.tell("passed")

        def addUnexpectedSuccess(self, test):
            super().addUnexpectedSuccess(test)
            self.tell("failed", message="passed, but was expected to fail")

    start = root
    for d in ("tests", "test"):
        if os.path.isdir(d) and not any(n.startswith("test") and n.endswith(".py") for n in os.listdir(root)):
            start = os.path.join(root, d)
            break
    top = root if start == root or os.path.exists(os.path.join(start, "__init__.py")) else start
    found, broken = [], []
    seen = set()
    for pattern in ("test*.py", "*_test.py"):
        for t in each(unittest.TestLoader().discover(start, pattern, top)):
            if type(t).__name__ == "_FailedTest":
                broken.append(t)
                continue
            path, name, line = place(t)
            if (path, name) not in seen:
                seen.add((path, name))
                found.append((path + "::" + name, path, line, t))
    for t in broken:
        send(event="broken", id=t.id().rsplit(".", 1)[-1], text=str(getattr(t, "_exception", "")))
    want = sys.argv[2:]
    if want:
        found = [f for f in found if any(f[0] == w or f[0].startswith(w + "::") for w in want)]
    send(event="tests", tests=[{"id": i, "file": p, "line": n} for i, p, n, _ in found])
    if sys.argv[1] == "collect":
        return 0
    suite = unittest.TestSuite([f[3] for f in found] + ([] if want else broken))
    ok = unittest.TextTestRunner(resultclass=Result, verbosity=2).run(suite).wasSuccessful()
    return 0 if ok else 1


if __name__ == "__main__":
    _connect()
    sys.exit(_main())
else:
    _connect()
