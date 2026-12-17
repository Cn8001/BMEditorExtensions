# Loaded into GDB's DAP server (gdb -i dap) by `c-host gdb`.
#
# GDB counts a pretty-printed value's children by reading them all, for every
# variable it shows. A std::vector that is not constructed yet holds garbage,
# with a length in the trillions, and GDB hangs on it, growing until memory
# runs out; a real vector of millions takes seconds. Here a value's children
# are read when the editor asks for them, as many as it asks for (or GDB's own
# "print elements" when it names no range), and no count is given, which DAP
# allows. Printers that count cheaply (num_children) keep GDB's own code.
#
# GDB also fails a variables request whose range runs past the last child
# ("list index out of range"), where DAP answers the children there are: the
# editor asks a page of 100, and a scope of 4 locals showed none. A counted
# range is cut at the count here, for scopes and registers too.

import itertools

import gdb

try:
    from gdb.dap import varref
except ImportError:  # a GDB without the DAP server
    varref = None


def _clamp(Base):
    stock_fetch = Base.fetch_children

    def fetch_children(self, start, count):
        total = self.child_count()
        if total is not None:
            if not count or start + count > total:
                count = total - start
            if count <= 0:  # 0 is "all" to GDB, from start to past the end
                return
        yield from stock_fetch(self, start, count)

    Base.fetch_children = fetch_children


def _install(Ref):
    stock_count = Ref.child_count
    stock_fetch = Ref.fetch_children

    def counts_by_reading(self):
        return self.has_children() and not (
            isinstance(self.printer, gdb.ValuePrinter)
            and hasattr(self.printer, "num_children")
        )

    def child_count(self):
        if counts_by_reading(self):
            return None
        return stock_count(self)

    def fetch_children(self, start, count):
        if not counts_by_reading(self):
            yield from stock_fetch(self, start, count)
            return
        if self.children is None:  # reset_children clears it on a new value
            self.children = []
            self._bm_pending = iter(self.printer.children())
        if not count:
            count = gdb.parameter("print elements")  # None is unlimited
        end = start + count if count else None
        need = None if end is None else max(0, end - len(self.children))
        for name, value in itertools.islice(self._bm_pending, need):
            if not isinstance(value, gdb.Value):
                value = gdb.Value(value)
            name = self._compute_name(name)
            child = Ref(name, value)
            self.children.append(child)
            self.by_name[name] = child
        yield from self.children[start:end]

    Ref.child_count = child_count
    Ref.fetch_children = fetch_children


if varref is not None and all(
    hasattr(varref.BaseReference, n) for n in ("child_count", "fetch_children")
):
    _clamp(varref.BaseReference)  # before _install, which calls it

_NEEDS = ("child_count", "fetch_children", "has_children", "_compute_name")
if varref is not None and all(
    hasattr(varref.VariableReference, n) for n in _NEEDS
):
    _install(varref.VariableReference)
