#include "player.h"
#include "core.h"
#include <json.hpp>

#if 0
int never_compiled() { return 0; }
#endif

int main() {
  Player obj{"hero"};
  obj.hurt(core::damage());
  return obj.health > 0 ? json::version() - 3 : 1;
}
