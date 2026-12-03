#include <cstdio>
#include "shape.h"

int main() {
    shapes::Circle c{2.0};
    std::printf("%.2f\n", c.area());
    return 0;
}
