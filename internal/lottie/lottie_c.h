// The C interface the Go package calls, over rlottie's C++ one.
#ifndef LINKCORD_LOTTIE_C_H
#define LINKCORD_LOTTIE_C_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct lc_lottie lc_lottie;

// lc_lottie_load parses the JSON of an animation, len bytes, and returns
// NULL if it is not one rlottie can play.
lc_lottie *lc_lottie_load(const char *json, size_t len);
void lc_lottie_free(lc_lottie *a);
size_t lc_lottie_frames(const lc_lottie *a);
double lc_lottie_rate(const lc_lottie *a);
void lc_lottie_size(const lc_lottie *a, size_t *w, size_t *h);
// lc_lottie_render draws frame into buf, w by h pixels of premultiplied
// RGBA bytes, stride bytes a row, cleared first; the animation is fit
// inside, keeping its proportions. stride is a multiple of 4.
void lc_lottie_render(lc_lottie *a, size_t frame, uint8_t *buf, size_t w, size_t h, size_t stride);

#ifdef __cplusplus
}
#endif

#endif
