CC ?= gcc

libgreet.a: greet.o
	ar rcs $@ greet.o

greet.o: greet.c
	cd . && $(CC) -O2 -I../include -c greet.c -o greet.o

clean:
	rm -f greet.o libgreet.a
