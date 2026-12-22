# Runs a program and measures it: where its time goes (cpu, by looking at
# every thread's stack many times a second) or what holds its memory (mem,
# with tracemalloc). Standard library only, for any Python from 3.8.
#
#   bmprof.py cpu|mem OUT RATE -- program|module|code WHAT [ARGS...]
#
# The profile is written to OUT when the program ends, or as soon as
# OUT.stop exists: that ends it with what there is so far.
import json
import os
import sys
import threading
import time

ME = os.path.abspath(__file__)
STOP_EVERY = 0.1


def _own(filename):
    return filename == ME or filename.startswith("<frozen ") or os.path.basename(filename) == "runpy.py"


class Cpu:
    def __init__(self, rate):
        self.interval = 1.0 / rate
        self.rate = rate
        self.frames, self.index = [], {}
        self.nodes, self.children = [], {}
        self.lines = {}
        self.samples = 0
        self.threads = {}

    def frame(self, code):
        i = self.index.get(code)
        if i is None:
            i = self.index[code] = len(self.frames)
            self.frames.append([getattr(code, "co_qualname", code.co_name), code.co_filename, code.co_firstlineno])
        return i

    def node(self, parent, frame):
        n = self.children.get((parent, frame))
        if n is None:
            n = self.children[(parent, frame)] = len(self.nodes)
            self.nodes.append([parent, frame, 0])
        return n

    def sample(self, me, main):
        names = None
        for ident, top in list(sys._current_frames().items()):
            if ident == me:
                continue
            stack, f = [], top
            while f is not None:
                if not _own(f.f_code.co_filename):
                    stack.append((f.f_code, f.f_lineno))
                f = f.f_back
            if not stack:
                continue
            # A pool's worker or a timer that waits for work is no cost.
            if ident != main and os.path.basename(stack[0][0].co_filename) in ("threading.py", "thread.py", "queue.py", "selectors.py"):
                continue
            if ident not in self.threads:
                names = names or {t.ident: t.name for t in threading.enumerate()}
                self.threads[ident] = names.get(ident, "Thread")
            parent = -1
            for code, _ in reversed(stack[:400]):
                parent = self.node(parent, self.frame(code))
            self.nodes[parent][2] += 1
            self.samples += 1
            seen = set()
            for n, (code, line) in enumerate(stack):
                key = (self.frame(code), line)
                if key in seen:
                    continue
                seen.add(key)
                c = self.lines.setdefault(key, [0, 0])
                c[1] += 1
                if n == 0:
                    c[0] += 1

    def tick(self, me, main):
        self.sample(me, main)

    def result(self):
        return {
            "rate": self.rate,
            "samples": self.samples,
            "frames": self.frames,
            "nodes": self.nodes,
            "lines": [[f, line, own, total] for (f, line), (own, total) in self.lines.items()],
            "threads": len(self.threads),
        }


class Mem:
    interval = 0.02

    def __init__(self, _rate):
        import tracemalloc

        self.t = tracemalloc
        self.best, self.size = None, 0
        tracemalloc.start(1)

    def tick(self, _me, _main):
        # A snapshot costs time, so one is taken only as memory grows well
        # past the last: the last is then close to the peak.
        now, _ = self.t.get_traced_memory()
        if now > max(self.size * 1.15, 1 << 20):
            self.best = self.t.take_snapshot()
            self.size = now

    def result(self):
        now, peak = self.t.get_traced_memory()
        last = self.t.take_snapshot()
        self.t.stop()

        def by_line(snap):
            snap = snap.filter_traces([self.t.Filter(False, ME), self.t.Filter(False, self.t.__file__), self.t.Filter(False, "<frozen *")])
            return [[s.traceback[0].filename, s.traceback[0].lineno, s.size, s.count] for s in snap.statistics("lineno")[:400]]

        return {"peak": peak, "end": now, "atPeak": by_line(self.best if self.best and self.size > now else last), "atEnd": by_line(last)}


def main():
    mode, out, rate = sys.argv[1], sys.argv[2], int(sys.argv[3])
    how, what, args = sys.argv[5], sys.argv[6], sys.argv[7:]
    lock = threading.Lock()
    state = {"done": False}
    began = time.perf_counter()

    def finish(stopped):
        with lock:
            if state["done"]:
                return
            state["done"] = True
        seconds = time.perf_counter() - began
        r = profiler.result()
        r.update(kind=mode, seconds=seconds, stopped=stopped)
        with open(out + ".part", "w", encoding="utf-8") as f:
            json.dump(r, f)
        os.replace(out + ".part", out)

    def watch():
        me, main_id = threading.get_ident(), threading.main_thread().ident
        look = 0.0
        while not state["done"]:
            time.sleep(profiler.interval)
            with lock:
                if state["done"]:
                    return
                profiler.tick(me, main_id)
            look += profiler.interval
            if look >= STOP_EVERY:
                look = 0.0
                if os.path.exists(out + ".stop"):
                    finish(True)
                    sys.stdout.flush()
                    sys.stderr.flush()
                    os._exit(0)

    import runpy

    if how == "program":
        sys.argv = [what] + args
        sys.path[0] = os.path.dirname(os.path.abspath(what))
    elif how == "module":
        sys.argv = [what] + args
        sys.path[0] = os.getcwd()
    else:
        sys.argv = ["-c"] + args
        sys.path[0] = ""
        code = compile(what, "<string>", "exec")
    profiler = Mem(rate) if mode == "mem" else Cpu(rate)
    if mode == "cpu" and hasattr(sys, "setswitchinterval"):
        # The sampler asks for the interpreter this often at worst.
        sys.setswitchinterval(min(sys.getswitchinterval(), profiler.interval / 2))
    threading.Thread(target=watch, name="bmprof", daemon=True).start()
    try:
        if how == "program":
            runpy.run_path(what, run_name="__main__")
        elif how == "module":
            runpy.run_module(what, run_name="__main__", alter_sys=True)
        else:
            exec(code, {"__name__": "__main__", "__builtins__": __builtins__})
    finally:
        finish(False)


main()
