#include <stdio.h>
#include "util.h"

int main(void) {
  int answer = twice(21);
  printf("%s %s %d\n", APP_NAME, greet(), answer);
  return answer == 42 ? 0 : 1;
}
