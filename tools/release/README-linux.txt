Whatsblood @VERSION@ for Linux (x86-64)

An early demo. Everybody in it is made up; it does not connect to WhatsApp.

Start:  ./whatsblood
Keep libwgpu_native.so in the same folder.

It needs a desktop (Wayland or X11), a Vulkan driver, and these libraries, which most desktops have:
wayland-client, xcb, xcb-randr, xkbcommon, harfbuzz, freetype, fontconfig, dbus-1.
The processor has to be from about 2015 or newer (x86-64-v3).

LICENSE             Whatsblood, AGPL-3.0
LICENSE-wb_desktop  the library wb_desktop, MIT
licenses-blood      Blood with its standard library and window library, MIT, and what these contain
LICENSE-wgpu-native the graphics library, MIT

Source: https://github.com/ninjutsu-labs/whatsblood
