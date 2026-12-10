//go:build windows && !no_voice

// The video layer: watched streams shown on screen by the graphics card
// without the window being drawn again for each picture.
//
// A window's picture goes through DirectComposition: Gio draws into a swap
// chain made here, shown as the top visual of the window, and leaves a hole
// where a stream is. Under it, each stream has a swap chain of the
// decoder's own Direct3D 11 device, which the decoder presents every
// picture into, placed in the window where the hole is. A new picture then
// costs a copy on the graphics card and a present, not a layout and a
// drawing of the whole window. Where DirectComposition is missing (Windows
// 7), nothing here is used and the window is drawn as before.

#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <d3d11.h>
#include <dxgi1_2.h>
#include <dcomp.h>
#include <new>

extern "C" {
#include "native.h"
}

namespace {

template <class T> void release(T *&p) {
	if (p) {
		p->Release();
		p = nullptr;
	}
}

typedef HRESULT(WINAPI *dcomp_create_fn)(IDXGIDevice *, REFIID, void **);

SRWLOCK load_lock = SRWLOCK_INIT;
int load_state; // 0 not tried, 1 loaded, -1 missing
dcomp_create_fn dcomp_create;

bool load_dcomp() {
	AcquireSRWLockExclusive(&load_lock);
	if (load_state == 0) {
		load_state = -1;
		if (HMODULE m = LoadLibraryW(L"dcomp.dll")) {
			dcomp_create = (dcomp_create_fn)GetProcAddress(m, "DCompositionCreateDevice");
			if (dcomp_create) {
				load_state = 1;
			}
		}
	}
	bool ok = load_state == 1;
	ReleaseSRWLockExclusive(&load_lock);
	return ok;
}

// factory_of is the DXGI factory of the device dev's adapter.
IDXGIFactory2 *factory_of(ID3D11Device *dev, IDXGIDevice **dxgi_out) {
	IDXGIDevice *dxgi = nullptr;
	IDXGIAdapter *adapter = nullptr;
	IDXGIFactory2 *f = nullptr;
	if (SUCCEEDED(dev->QueryInterface(__uuidof(IDXGIDevice), (void **)&dxgi)) && SUCCEEDED(dxgi->GetAdapter(&adapter))) {
		adapter->GetParent(__uuidof(IDXGIFactory2), (void **)&f);
	}
	release(adapter);
	if (dxgi_out && f) {
		*dxgi_out = dxgi;
	} else {
		release(dxgi);
	}
	return f;
}

// composition_swap_chain makes a flip-model swap chain of dev for
// DirectComposition, w by h.
IDXGISwapChain1 *composition_swap_chain(ID3D11Device *dev, IDXGIFactory2 *f, int w, int h, DXGI_FORMAT format, DXGI_ALPHA_MODE alpha) {
	DXGI_SWAP_CHAIN_DESC1 d = {};
	d.Width = (UINT)(w > 0 ? w : 1);
	d.Height = (UINT)(h > 0 ? h : 1);
	d.Format = format;
	d.SampleDesc.Count = 1;
	d.BufferUsage = DXGI_USAGE_RENDER_TARGET_OUTPUT;
	d.BufferCount = 2;
	d.Scaling = DXGI_SCALING_STRETCH;
	d.SwapEffect = DXGI_SWAP_EFFECT_FLIP_SEQUENTIAL;
	d.AlphaMode = alpha;
	IDXGISwapChain1 *sc = nullptr;
	if (FAILED(f->CreateSwapChainForComposition(dev, &d, nullptr, &sc))) {
		return nullptr;
	}
	return sc;
}

} // namespace

// lc_vsurf is a stream's swap chain, on the device of the decoder that
// presents into it, which a window's composition shows.
struct lc_vsurf {
	SRWLOCK lock = SRWLOCK_INIT;
	ID3D11Device *dev = nullptr; // held while sc is
	IDXGISwapChain1 *sc = nullptr;
	int w = 0, h = 0, rgba = 0;
	// gen counts the swap chains made; shown is how many pictures the
	// current one has been presented.
	int gen = 0;
	long long shown = 0;
};

namespace {

// A stream in a window: a visual clipped to the part shown, holding one
// scaled to the place of the stream, whose content is its swap chain.
struct placed {
	lc_vsurf *v;
	IDCompositionVisual *clip, *video;
	int gen; // of the swap chain shown
};

} // namespace

// lc_comp is a window's composition: Gio's swap chain on top, the streams
// under it.
struct lc_comp {
	IDCompositionDevice *dev = nullptr;
	IDCompositionTarget *target = nullptr;
	IDCompositionVisual *root = nullptr, *videos = nullptr, *gio = nullptr;
	placed *list = nullptr;
	int n = 0, cap = 0;
};

extern "C" {

lc_vsurf *lc_vsurf_new(void) { return new (std::nothrow) lc_vsurf; }

void lc_vsurf_free(lc_vsurf *v) {
	if (!v) {
		return;
	}
	release(v->sc);
	release(v->dev);
	delete v;
}

int lc_vsurf_present(lc_vsurf *v, void *devp, void *ctxp, void *srcp, int w, int h, int rgba) {
	ID3D11Device *dev = (ID3D11Device *)devp;
	ID3D11DeviceContext *ctx = (ID3D11DeviceContext *)ctxp;
	ID3D11Texture2D *src = (ID3D11Texture2D *)srcp;
	AcquireSRWLockExclusive(&v->lock);
	int made = 0;
	if (!v->sc || v->dev != dev || v->w != w || v->h != h || v->rgba != rgba) {
		release(v->sc);
		release(v->dev);
		IDXGIFactory2 *f = factory_of(dev, nullptr);
		if (f) {
			v->sc = composition_swap_chain(dev, f, w, h, rgba ? DXGI_FORMAT_R8G8B8A8_UNORM : DXGI_FORMAT_B8G8R8A8_UNORM, DXGI_ALPHA_MODE_IGNORE);
			f->Release();
		}
		if (!v->sc) {
			ReleaseSRWLockExclusive(&v->lock);
			return -1;
		}
		dev->AddRef();
		v->dev = dev;
		v->w = w;
		v->h = h;
		v->rgba = rgba;
		v->gen++;
		v->shown = 0;
		made = 1;
	}
	ID3D11Texture2D *back = nullptr;
	int ret = -1;
	if (SUCCEEDED(v->sc->GetBuffer(0, __uuidof(ID3D11Texture2D), (void **)&back))) {
		ctx->CopyResource(back, src);
		back->Release();
		// On the next vertical blank, each picture shown whole for at least
		// one refresh, as Chromium shows Discord's; never waits: with the
		// screen's queue full, the picture is left out and the next one
		// shows instead. The pictures come paced (watch_pacer.go).
		HRESULT hr = v->sc->Present(1, DXGI_PRESENT_DO_NOT_WAIT);
		if (hr == DXGI_ERROR_WAS_STILL_DRAWING) {
			ret = made;
		} else if (SUCCEEDED(hr)) {
			v->shown++;
			ret = made;
		}
	}
	ReleaseSRWLockExclusive(&v->lock);
	return ret;
}

void lc_vsurf_state(lc_vsurf *v, int *gen, long long *shown, int *w, int *h) {
	AcquireSRWLockShared(&v->lock);
	*gen = v->gen;
	*shown = v->shown;
	*w = v->w;
	*h = v->h;
	ReleaseSRWLockShared(&v->lock);
}

lc_comp *lc_comp_open(uintptr_t hwnd, void *devp, int w, int h, void **swapchain) {
	*swapchain = nullptr;
	if (!load_dcomp()) {
		return nullptr;
	}
	ID3D11Device *dev = (ID3D11Device *)devp;
	lc_comp *c = new (std::nothrow) lc_comp;
	if (!c) {
		return nullptr;
	}
	IDXGIDevice *dxgi = nullptr;
	IDXGIFactory2 *f = factory_of(dev, &dxgi);
	IDXGISwapChain1 *sc = nullptr;
	bool ok = f && dxgi &&
	          // Gio draws in sRGB through a view of its own; the swap chain of
	          // a composition is not sRGB itself.
	          (sc = composition_swap_chain(dev, f, w, h, DXGI_FORMAT_R8G8B8A8_UNORM, DXGI_ALPHA_MODE_PREMULTIPLIED)) &&
	          // The device is only needed for surfaces of DirectComposition's
	          // own, which are not used: without it where it is refused.
	          (SUCCEEDED(dcomp_create(dxgi, __uuidof(IDCompositionDevice), (void **)&c->dev)) ||
	           SUCCEEDED(dcomp_create(nullptr, __uuidof(IDCompositionDevice), (void **)&c->dev))) &&
	          SUCCEEDED(c->dev->CreateTargetForHwnd((HWND)hwnd, TRUE, &c->target)) &&
	          SUCCEEDED(c->dev->CreateVisual(&c->root)) && SUCCEEDED(c->dev->CreateVisual(&c->videos)) &&
	          SUCCEEDED(c->dev->CreateVisual(&c->gio)) && SUCCEEDED(c->gio->SetContent(sc)) &&
	          SUCCEEDED(c->root->AddVisual(c->videos, FALSE, nullptr)) && SUCCEEDED(c->root->AddVisual(c->gio, TRUE, c->videos)) &&
	          SUCCEEDED(c->target->SetRoot(c->root)) && SUCCEEDED(c->dev->Commit());
	release(f);
	release(dxgi);
	if (!ok) {
		release(sc);
		lc_comp_close(c);
		return nullptr;
	}
	*swapchain = sc;
	return c;
}

static void unplace(lc_comp *c, int i) {
	placed *p = &c->list[i];
	c->videos->RemoveVisual(p->clip);
	p->clip->RemoveVisual(p->video);
	release(p->video);
	release(p->clip);
	c->list[i] = c->list[--c->n];
}

void lc_comp_close(lc_comp *c) {
	if (!c) {
		return;
	}
	while (c->n > 0) {
		unplace(c, c->n - 1);
	}
	free(c->list);
	if (c->target) {
		c->target->SetRoot(nullptr);
	}
	if (c->dev) {
		c->dev->Commit();
	}
	release(c->gio);
	release(c->videos);
	release(c->root);
	release(c->target);
	release(c->dev);
	delete c;
}

int lc_comp_commit(lc_comp *c) { return SUCCEEDED(c->dev->Commit()) ? 0 : -1; }

int lc_comp_place(lc_comp *c, lc_vsurf *v, float x0, float y0, float x1, float y1, int cx0, int cy0, int cx1, int cy1) {
	int i = 0;
	while (i < c->n && c->list[i].v != v) {
		i++;
	}
	if (i == c->n) {
		if (c->n == c->cap) {
			int cap = c->cap ? c->cap * 2 : 4;
			placed *l = (placed *)realloc(c->list, sizeof(placed) * cap);
			if (!l) {
				return -1;
			}
			c->list = l;
			c->cap = cap;
		}
		placed p = {v, nullptr, nullptr, 0};
		if (FAILED(c->dev->CreateVisual(&p.clip)) || FAILED(c->dev->CreateVisual(&p.video)) ||
		    FAILED(p.clip->AddVisual(p.video, FALSE, nullptr)) || FAILED(c->videos->AddVisual(p.clip, TRUE, nullptr))) {
			release(p.video);
			release(p.clip);
			return -1;
		}
		p.video->SetBitmapInterpolationMode(DCOMPOSITION_BITMAP_INTERPOLATION_MODE_LINEAR);
		// Edges in whole pixels, as the hole is: soft ones would let what
		// is behind the window show through at them.
		p.video->SetBorderMode(DCOMPOSITION_BORDER_MODE_HARD);
		p.clip->SetBorderMode(DCOMPOSITION_BORDER_MODE_HARD);
		c->list[c->n++] = p;
	}
	placed *p = &c->list[i];
	AcquireSRWLockShared(&v->lock);
	int gen = v->gen, w = v->w, h = v->h;
	if (p->gen != gen && v->sc) {
		p->video->SetContent(v->sc);
		p->gen = gen;
	}
	ReleaseSRWLockShared(&v->lock);
	if (w <= 0 || h <= 0) {
		return 0;
	}
	// The picture, w by h, stretched over the place of the stream.
	D2D_MATRIX_3X2_F m = {};
	m._11 = (x1 - x0) / (float)w;
	m._22 = (y1 - y0) / (float)h;
	m._31 = x0;
	m._32 = y0;
	p->video->SetTransform(m);
	D2D_RECT_F r = {(float)cx0, (float)cy0, (float)cx1, (float)cy1};
	p->clip->SetClip(r);
	return p->gen == gen ? 1 : 0;
}

void lc_comp_remove(lc_comp *c, lc_vsurf *v) {
	for (int i = 0; i < c->n; i++) {
		if (c->list[i].v == v) {
			unplace(c, i);
			return;
		}
	}
}

} // extern "C"
