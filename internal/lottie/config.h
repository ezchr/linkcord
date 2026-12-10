/* rlottie's build options, which its CMake build writes to config.h.
 * Linkcord renders on one thread at a time and keeps no parsed animations
 * in rlottie, so the thread pool, the model cache and the image loader
 * plugin (a separate DLL) are left out: pictures inside an animation are
 * decoded by the stb_image built in. Logging is off. */
#ifndef LINKCORD_RLOTTIE_CONFIG_H
#define LINKCORD_RLOTTIE_CONFIG_H
#endif
