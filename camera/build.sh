#!/bin/sh
# Builds the webcam that Windows loads, cmd/perch/perchcam.dll, with mingw. Only needed after a change in perchcam.c.
set -e
cd "$(dirname "$0")"
x86_64-w64-mingw32-gcc -std=c11 -O2 -Wall -Wextra -Wno-cast-function-type -shared -s -static-libgcc -Wl,--no-insert-timestamp -Wl,--dynamicbase -Wl,--nxcompat -Wl,--high-entropy-va \
  -o ../cmd/perch/perchcam.dll perchcam.c -lmfplat -lmfuuid -lole32 -luuid -ladvapi32
echo cmd/perch/perchcam.dll
