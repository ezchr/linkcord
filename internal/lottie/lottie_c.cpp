// The C interface over rlottie's C++ one. rlottie's own C binding is not
// built: it holds a std::future per animation for drawing on another
// thread, which Linkcord does not do.
#include "lottie_c.h"

#include <string.h>
#include <string>

#include "rlottie.h"

struct lc_lottie {
    std::unique_ptr<rlottie::Animation> anim;
};

lc_lottie *lc_lottie_load(const char *json, size_t len)
{
    // No key and no cache: the model cache is not built, and the caller
    // keeps what it parsed for as long as it plays it.
    auto anim = rlottie::Animation::loadFromData(std::string(json, len), std::string(), std::string(), false);
    if (!anim) return nullptr;
    auto a = new lc_lottie;
    a->anim = std::move(anim);
    return a;
}

void lc_lottie_free(lc_lottie *a)
{
    delete a;
}

size_t lc_lottie_frames(const lc_lottie *a)
{
    return a->anim->totalFrame();
}

double lc_lottie_rate(const lc_lottie *a)
{
    return a->anim->frameRate();
}

void lc_lottie_size(const lc_lottie *a, size_t *w, size_t *h)
{
    a->anim->size(*w, *h);
}

void lc_lottie_render(lc_lottie *a, size_t frame, uint8_t *buf, size_t w, size_t h, size_t stride)
{
    // rlottie draws over what the buffer holds.
    for (size_t y = 0; y < h; y++) memset(buf + y * stride, 0, w * 4);
    rlottie::Surface s(reinterpret_cast<uint32_t *>(buf), w, h, stride);
    a->anim->renderSync(frame, s, true);
    // Its pixels are 32-bit words 0xAARRGGBB; Go's image.RGBA, which Gio
    // takes as it is, has the bytes R, G, B, A, premultiplied too.
    for (size_t y = 0; y < h; y++) {
        uint8_t *p = buf + y * stride;
        for (size_t x = 0; x < w; x++, p += 4) {
            uint32_t v;
            memcpy(&v, p, 4);
            p[0] = uint8_t(v >> 16);
            p[1] = uint8_t(v >> 8);
            p[2] = uint8_t(v);
            p[3] = uint8_t(v >> 24);
        }
    }
}
