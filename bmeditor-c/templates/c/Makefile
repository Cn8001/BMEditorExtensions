CC ?= gcc
CFLAGS ?=
LDFLAGS ?=
SOURCES := $(shell find . -name '*.c' -not -path './build/*')
OUTPUT ?= build/{{name}}

$(OUTPUT): $(SOURCES)
	mkdir -p $(dir $@)
	$(CC) $(CFLAGS) -Iinclude -o $@ $(SOURCES) $(LDFLAGS)

.PHONY: all clean
all: $(OUTPUT)
clean:
	rm -f $(OUTPUT)
