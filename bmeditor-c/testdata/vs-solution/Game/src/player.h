#pragma once
#include <string>

struct Player {
  std::string name;
  int health = 100;
  void hurt(int amount);
};
