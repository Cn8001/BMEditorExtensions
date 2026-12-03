add_library(shapes STATIC src/shape.cpp src/area.c include/shape.h)
target_include_directories(shapes PUBLIC include)
target_compile_definitions(shapes PUBLIC SHAPES_VERSION=2)
