cmake_minimum_required(VERSION 3.16)
project(aquapx-settings-qt LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

find_package(Qt6 6.2 REQUIRED COMPONENTS Widgets Network)

add_executable(aquapx-settings-qt main.cpp lighting.h widgets.h effects.h modepicker.h themes.h)
target_link_libraries(aquapx-settings-qt PRIVATE Qt6::Widgets Qt6::Network)

install(TARGETS aquapx-settings-qt RUNTIME DESTINATION bin)
