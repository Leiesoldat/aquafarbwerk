cmake_minimum_required(VERSION 3.16)
project(aquapx-settings-qt LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

find_package(Qt6 6.2 REQUIRED COMPONENTS Widgets Network)

add_executable(aquapx-settings-qt main.cpp lighting.h widgets.h effects.h modepicker.h themes.h softsensors.h)
target_link_libraries(aquapx-settings-qt PRIVATE Qt6::Widgets Qt6::Network)

# The window's icon, built in (PNG sizes rendered from aquapx-settings.svg, so no SVG support
# is needed at run time).
set(ICON_SIZES 16 22 24 32 48 64 128 256)
set(ICON_FILES)
foreach(s ${ICON_SIZES})
  list(APPEND ICON_FILES icons/aquapx-settings-${s}.png)
endforeach()
qt_add_resources(aquapx-settings-qt "icons" PREFIX "/" FILES ${ICON_FILES})

install(TARGETS aquapx-settings-qt RUNTIME DESTINATION bin)

# Desktop integration (component "desktop"): the .desktop file and the icon, so the taskbar
# and the application menu show it; on Wayland the taskbar finds the icon through the
# .desktop file named after the window's app ID (aquapx-settings-qt). For a build exported
# from a distrobox, install only these to your home:
#   cmake --install build --component desktop --prefix ~/.local
install(FILES aquapx-settings-qt.desktop DESTINATION share/applications COMPONENT desktop)
install(FILES aquapx-settings.svg DESTINATION share/icons/hicolor/scalable/apps COMPONENT desktop)
foreach(s ${ICON_SIZES})
  install(FILES icons/aquapx-settings-${s}.png DESTINATION share/icons/hicolor/${s}x${s}/apps
          RENAME aquapx-settings.png COMPONENT desktop)
endforeach()
