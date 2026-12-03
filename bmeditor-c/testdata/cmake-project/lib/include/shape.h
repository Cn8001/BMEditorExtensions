#pragma once

#ifdef __cplusplus
extern "C" {
#endif
double circle_area(double r);
#ifdef __cplusplus
}

namespace shapes {
struct Circle {
    double radius;
    double area() const;
};
}
#endif
