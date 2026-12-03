#include <iostream>

#include "greeting.h"

int main() {
  std::cout << greeting("{{name}}") << '\n';
  return 0;
}
