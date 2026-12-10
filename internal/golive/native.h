// The parts of a screen share that run as C: capturing the screen or a
// window with GDI, which Windows 7 has, scaling and converting what is
// captured, and encoding it to H264 with Cisco's OpenH264, loaded at run
// time.

#ifndef LINKCORD_GOLIVE_NATIVE_H
#define LINKCORD_GOLIVE_NATIVE_H

#include <stdint.h>

// lc_h264_load loads OpenH264 from path, once. It returns 0, or the error
// of Windows, or -1 when the library lacks the encoder.
int lc_h264_load(const uint16_t *path);

typedef struct lc_encoder lc_encoder;

// lc_h264_open makes an encoder of w by h pictures, fps a second, at about
// bitrate bits a second, with an IDR picture every idr pictures. On
// failure, it returns NULL and sets *err.
lc_encoder *lc_h264_open(int w, int h, int fps, int bitrate, int idr, int *err);

// lc_h264_encode encodes the I420 picture i420, of the encoder's size. It
// points *out to the access unit, in Annex B, valid until the next call, or
// sets *out_len to 0 when the encoder skips the picture. *idr reports an IDR
// picture. It returns 0 or the encoder's error.
int lc_h264_encode(lc_encoder *e, const uint8_t *i420, int64_t ts_ms, uint8_t **out, int *out_len, int *idr);

// lc_h264_force_idr makes the next picture an IDR picture.
void lc_h264_force_idr(lc_encoder *e);

// lc_h264_set_bitrate changes the bitrate.
void lc_h264_set_bitrate(lc_encoder *e, int bitrate);

void lc_h264_close(lc_encoder *e);

// lc_bgra_to_i420 scales the BGRA picture src, sw by sh with rows sstride
// bytes apart, to dw by dh, averaging the pixels each covers, and writes it
// to dst in I420 (BT.601, limited range). dw and dh must be even.
void lc_bgra_to_i420(const uint8_t *src, int sw, int sh, int sstride, uint8_t *dst, int dw, int dh);

// lc_bgra_to_yuv is lc_bgra_to_i420 for the destination rows y0 to y1 only
// (y0 even), so that threads can each take a band of one picture, and
// writing NV12 rather than I420 if nv12.
void lc_bgra_to_yuv(const uint8_t *src, int sw, int sh, int sstride, uint8_t *dst, int dw, int dh, int nv12, int y0, int y1);

// lc_simd, 1 by default, has conversions use SSE2; tests clear it.
extern int lc_simd;

typedef struct lc_hwenc lc_hwenc;

// lc_hwenc_open opens the graphics card's H264 encoder through Media
// Foundation, for w by h NV12 pictures, fps a second, at bitrate, with an
// IDR picture every idr pictures, and copies its name into name. It returns
// NULL where there is none. Every call on it must come from one thread.
lc_hwenc *lc_hwenc_open(int w, int h, int fps, int bitrate, int idr, uint16_t *name, int name_len);

// lc_hwenc_open_on is lc_hwenc_open with the encoder of the graphics card
// of device, an ID3D11Device, using its textures; NULL if that card has no
// encoder that takes them.
lc_hwenc *lc_hwenc_open_on(void *device, int w, int h, int fps, int bitrate, int idr, uint16_t *name, int name_len);

// lc_hwenc_encode_texture is lc_hwenc_encode for an NV12 ID3D11Texture2D of
// the encoder's device, rather than a picture in memory.
int lc_hwenc_encode_texture(lc_hwenc *e, void *texture, int64_t ts_ms, int force_idr, uint8_t **out, int *out_len, int64_t *out_ts_ms, int *idr);

// lc_hwenc_encode gives the encoder the NV12 picture nv12 and returns the
// oldest picture it encoded, if any, in *out (Annex B, valid until the next
// call), with its time and whether it is an IDR picture. A hardware encoder
// may hand a picture back one call later. It returns 0, or -1 on failure.
int lc_hwenc_encode(lc_hwenc *e, const uint8_t *nv12, int64_t ts_ms, int force_idr, uint8_t **out, int *out_len, int64_t *out_ts_ms, int *idr);

void lc_hwenc_set_bitrate(lc_hwenc *e, int bitrate);
void lc_hwenc_close(lc_hwenc *e);

// lc_bgra_to_rgba is lc_bgra_to_i420 writing opaque RGBA instead.
void lc_bgra_to_rgba(const uint8_t *src, int sw, int sh, int sstride, uint8_t *dst, int dw, int dh);

typedef struct lc_capture lc_capture;

// lc_capture_open captures the window hwnd, or the area of the screen at
// x, y of w by h pixels if hwnd is 0, with the mouse pointer if cursor.
lc_capture *lc_capture_open(uintptr_t hwnd, int x, int y, int w, int h, int cursor);

// lc_capture_grab captures a picture and returns it in BGRA, top row first,
// valid until the next call, or NULL when there is nothing to capture, as
// for a window minimized or closed. *gone reports a window closed, and
// *changed whether the picture may differ from the last one returned: 0
// only when the screen and the pointer are known not to have changed.
const uint8_t *lc_capture_grab(lc_capture *c, int *w, int *h, int *stride, int *gone, int *changed);

// lc_capture_duplicates reports whether the screen is captured with DXGI's
// desktop duplication rather than GDI.
int lc_capture_duplicates(lc_capture *c);

// lc_capture_wait waits up to timeout milliseconds for the duplicated
// screen to change: 1 when it did, 0 when it did not, -1 when it cannot be
// waited for (GDI). lc_capture_time is when the picture of the last grab
// was made, in microseconds of the performance counter, 0 if not known.
int lc_capture_wait(lc_capture *c, int timeout);
int64_t lc_capture_time(lc_capture *c);

// lc_qpc_us is the performance counter now, in microseconds: the clock
// pictures captured are timed by.
int64_t lc_qpc_us(void);

// lc_capture_release ends the capture's duplication of the screen, which
// the next grab begins again. A program can duplicate a screen only once:
// the graphics card's capture cannot while this one holds it.
void lc_capture_release(lc_capture *c);

void lc_capture_close(lc_capture *c);

// lc_wgc captures a screen or a window with Windows.Graphics.Capture: wgc_windows.c.
typedef struct lc_wgc lc_wgc;
lc_wgc *lc_wgc_open(void *dev, void *monitor);
lc_wgc *lc_wgc_open_window(void *dev, uintptr_t hwnd);
int lc_wgc_next(lc_wgc *c, void **tex);
void lc_wgc_done(lc_wgc *c);
void lc_wgc_close(lc_wgc *c);
// lc_wgc_wait waits up to timeout milliseconds for a picture, as
// lc_capture_wait; lc_wgc_time is when the last one taken was made.
int lc_wgc_wait(lc_wgc *c, int timeout);
int64_t lc_wgc_time(lc_wgc *c);

// lc_dpi_aware has the calling thread see screens in their own pixels and
// returns what lc_dpi_restore takes to undo it.
void *lc_dpi_aware(void);
void lc_dpi_restore(void *old);

typedef struct lc_dupl lc_dupl;

// lc_dupl_open duplicates the screen whose top left is at x, y on the
// desktop, as Windows 8 and later can, which sees games in full screen.
lc_dupl *lc_dupl_open(int x, int y);

// lc_dupl_grab points *pix to the latest picture of the screen, in BGRA
// with rows *w*4 bytes apart, valid until the next call, and returns 1. It
// returns 0 when there is no picture yet, and -1 when the screen cannot be
// duplicated, as on Windows 7.
int lc_dupl_grab(lc_dupl *d, const uint8_t **pix, int *w, int *h);

// lc_dupl_seq counts the pictures lc_dupl_grab has had: the same number
// means the same picture.
int lc_dupl_seq(lc_dupl *d);

// lc_dupl_wait waits up to timeout milliseconds for the screen to change,
// as lc_capture_wait; lc_dupl_time is when the picture kept was made.
int lc_dupl_wait(lc_dupl *d, int timeout);
int64_t lc_dupl_time(lc_dupl *d);

void lc_dupl_close(lc_dupl *d);

// lc_gpucap captures a screen, or a window that shows uncovered on one, and
// converts it to NV12 on the graphics card, as Windows 8 and later can: the
// picture never reaches the processor. lc_gpucap_open returns NULL where
// Direct3D 11 is missing.
typedef struct lc_gpucap lc_gpucap;
lc_gpucap *lc_gpucap_open(uintptr_t hwnd, int x, int y, int cursor);

// lc_gpucap_grab takes the latest picture, w by h. It returns 1 with one
// (*changed 0 when it is the same as the last), 0 with none for now, -2
// when this picture must be captured by the processor instead (a window
// covered or across screens), and -1 when the graphics card cannot capture
// at all, as on Windows 7. *gone reports a window closed.
int lc_gpucap_grab(lc_gpucap *g, int *w, int *h, int *changed, int *gone);

// lc_gpucap_convert scales the last picture grabbed to an ow by oh NV12
// texture and sets *slot to it: the textures are used in turn, eight of
// them. It returns 0, or -1 when the graphics card cannot convert.
int lc_gpucap_convert(lc_gpucap *g, int ow, int oh, int *slot);

// lc_gpucap_device is the ID3D11Device of the textures, which changes when
// lc_gpucap_gen does; lc_gpucap_texture the ID3D11Texture2D of a slot. Both
// come with a reference of their own, which lc_com_release lets go of.
void *lc_gpucap_device(lc_gpucap *g);
int lc_gpucap_gen(lc_gpucap *g);
int lc_gpucap_wgc(lc_gpucap *g);

// lc_gpucap_wait waits up to timeout milliseconds for a new picture, as
// lc_capture_wait; lc_gpucap_time is when the picture of the last grab was
// made, 0 when it is not a new one or not known.
int lc_gpucap_wait(lc_gpucap *g, int timeout);
int64_t lc_gpucap_time(lc_gpucap *g);
void *lc_gpucap_texture(lc_gpucap *g, int slot);

// lc_gpucap_preview scales the last picture to w by h RGBA into rgba.
int lc_gpucap_preview(lc_gpucap *g, uint8_t *rgba, int w, int h);
void lc_gpucap_close(lc_gpucap *g);
// lc_texture_read_nv12 reads a w by h NV12 texture back into dst, for tests.
int lc_texture_read_nv12(void *texture, uint8_t *dst, int w, int h);

void lc_com_addref(void *p);
void lc_com_release(void *p);

// lc_window_uncovered reports whether the window shows uncovered on the
// screen over its client area at sx, sy, w by h.
int lc_window_uncovered(uintptr_t hwnd, int sx, int sy, int w, int h);

// lc_mt_protect has a Direct3D 11 device take calls from several threads.
void lc_mt_protect(void *device);

// lc_source is a screen or a window that can be shared.
typedef struct {
	uintptr_t hwnd;
	int x, y, w, h;
	int primary;
	uint16_t title[256];
} lc_source;

// lc_list_monitors and lc_list_windows fill out with up to max screens or
// windows worth sharing and return how many. lc_list_windows leaves out
// the window self.
int lc_list_monitors(lc_source *out, int max);
int lc_list_windows(lc_source *out, int max, uintptr_t self);

// lc_ploop is the sound of some processes, captured as Windows 10 2004 and
// later allow: that of the process tree of pid if include, or else of all
// but it.
typedef struct lc_ploop lc_ploop;

// lc_ploop_open starts capturing. It returns NULL and sets *err, -1 where
// Windows cannot. It must be used from one thread only.
lc_ploop *lc_ploop_open(uint32_t pid, int include, int *err);

// lc_ploop_read copies up to max frames of 48 kHz stereo 16-bit PCM
// captured into dst and returns how many, or -1 once the capture failed.
int lc_ploop_read(lc_ploop *c, int16_t *dst, int max);

void lc_ploop_close(lc_ploop *c);

// lc_audio_pids fills out with up to max processes playing sound now, on any
// speakers, and returns how many.
int lc_audio_pids(uint32_t *out, int max);

// lc_hwdec decodes a watched stream with Media Foundation's H264 decoder
// on the graphics card through Direct3D 11: mfdec_windows.c.
typedef struct lc_hwdec lc_hwdec;

// lc_hwdec_open makes a decoder of a w by h stream, or returns NULL where
// the graphics card cannot decode this way, as on Windows 7.
lc_hwdec *lc_hwdec_open(int w, int h);

// lc_hwdec_decode decodes the access unit au, in Annex B, and writes the
// picture it gives, if any, scaled to ow by oh RGBA, into rgba, setting
// *got. It returns 0, or -1 when the decoder failed.
int lc_hwdec_decode(lc_hwdec *d, const uint8_t *au, int len, uint8_t *rgba, int ow, int oh, int *got);

// lc_hwdec_size reports the size of the pictures shown, 0 before known.
void lc_hwdec_size(lc_hwdec *d, int *w, int *h);

void lc_hwdec_close(lc_hwdec *d);

// lc_hwtex is a texture of a decoder's device shared with the GUI's, by a
// legacy shared handle, with a keyed mutex: pictures go into it and are
// drawn from it without being read back.
typedef struct lc_hwtex lc_hwtex;

// lc_hwtex_new makes a w by h RGBA shared texture on d's device, or
// returns NULL.
lc_hwtex *lc_hwtex_new(lc_hwdec *d, int w, int h);
uintptr_t lc_hwtex_handle(lc_hwtex *t);
void lc_hwtex_free(lc_hwtex *t);

// lc_hwdec_decode_tex is lc_hwdec_decode with the picture going into out,
// at its size. Where the graphics card cannot give RGBA,
// lc_hwdec_no_shared then reports 1 and nothing is written.
int lc_hwdec_decode_tex(lc_hwdec *d, const uint8_t *au, int len, lc_hwtex *out, int *got);
int lc_hwdec_no_shared(lc_hwdec *d);

typedef struct lc_vsurf lc_vsurf;

// lc_hwdec_decode_present is lc_hwdec_decode_tex with the picture also,
// or only (out NULL), presented into v at ow by oh: vlayer_windows.cpp. It
// sets *made when v's swap chain was made anew, which the window it is
// placed in must show.
int lc_hwdec_decode_present(lc_hwdec *d, const uint8_t *au, int len, lc_hwtex *out, lc_vsurf *v, int ow, int oh, int *got, int *made);

// The video layer (vlayer_windows.cpp): a window's picture shown through
// DirectComposition, with the streams watched under it, each presented by
// its decoder without the window being drawn again.
typedef struct lc_comp lc_comp;

lc_vsurf *lc_vsurf_new(void);
void lc_vsurf_free(lc_vsurf *v);
// lc_vsurf_present copies src, a w by h texture of the device dev, into
// v's swap chain, made again on dev at that size when it differs, and
// presents it. It returns 1 when the swap chain is new, 0, or -1.
int lc_vsurf_present(lc_vsurf *v, void *dev, void *ctx, void *src, int w, int h, int rgba);
// lc_vsurf_state reports v's swap chain: how many were made, how many
// pictures the last one was presented, and its size.
void lc_vsurf_state(lc_vsurf *v, int *gen, long long *shown, int *w, int *h);

// lc_comp_open shows the window hwnd through DirectComposition, with
// *swapchain, a w by h swap chain of the Direct3D 11 device dev, on top: the
// window draws into it. It returns NULL where that cannot be, as on
// Windows 7.
lc_comp *lc_comp_open(uintptr_t hwnd, void *dev, int w, int h, void **swapchain);
void lc_comp_close(lc_comp *c);
int lc_comp_commit(lc_comp *c);
// lc_comp_place shows v under the window's picture, stretched from x0,y0 to
// x1,y1 and clipped to cx0,cy0-cx1,cy1, in pixels of the window. It returns
// 1 once its current swap chain shows, 0 before, -1 when it cannot.
int lc_comp_place(lc_comp *c, lc_vsurf *v, float x0, float y0, float x1, float y1, int cx0, int cy0, int cx1, int cy1);
void lc_comp_remove(lc_comp *c, lc_vsurf *v);

#endif
