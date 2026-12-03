CC ?= gcc
CFLAGS = -std=c11 -Wall -g -Iinclude -DAPP_NAME=\"demo\"
OBJS = build/main.o build/util.o

build/demo: $(OBJS) lib/libgreet.a
	$(CC) -o $@ $(OBJS) lib/libgreet.a

build/%.o: src/%.c
	@mkdir -p build
	$(CC) $(CFLAGS) -c $< -o $@

lib/libgreet.a:
	$(MAKE) -C lib

.PHONY: clean
clean:
	rm -rf build
	$(MAKE) -C lib clean
