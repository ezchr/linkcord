//go:build windows && !no_voice

// Capturing a screen or a window with Windows.Graphics.Capture, which Windows 10 2004 and
// later have. Unlike desktop duplication it is handed every picture the
// compositor makes, video played in full screen too. It is WinRT, used here
// through its vtables and loaded when needed, so that Linkcord starts on
// Windows that lack it, where desktop duplication goes on as before. It is
// used only where Windows lets it leave out its yellow frame (Windows 11):
// on Windows 10 the screen is duplicated, without one.

#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <d3d11.h>
#include <stdlib.h>

#include "native.h"

static const GUID lc_IID_ItemInterop = {0x3628e81b, 0x3cac, 0x4c60, {0xb7, 0xf4, 0x23, 0xce, 0x0e, 0x0c, 0x33, 0x56}};
static const GUID lc_IID_Item = {0x79c3f95b, 0x31f7, 0x4ec2, {0xa4, 0x64, 0x63, 0x2e, 0xf5, 0xd3, 0x07, 0x60}};
static const GUID lc_IID_PoolStatics2 = {0x589b103f, 0x6bbc, 0x5df5, {0xa9, 0x91, 0x02, 0xe2, 0x8b, 0x3b, 0x66, 0xd5}};
static const GUID lc_IID_Session2 = {0x2c39ae40, 0x7d2e, 0x5044, {0x80, 0x4e, 0x8b, 0x67, 0x99, 0xd4, 0xcf, 0x9e}};
static const GUID lc_IID_Session3 = {0xf2cdd966, 0x22ae, 0x5ea1, {0x95, 0x96, 0x3a, 0x28, 0x93, 0x44, 0xc3, 0xbe}};
static const GUID lc_IID_Access = {0xa9b3d012, 0x3df2, 0x4ee3, {0xb8, 0xd1, 0x86, 0x95, 0xf4, 0x57, 0xd3, 0xc1}};
static const GUID lc_IID_Closable = {0x30d5a829, 0x7fa4, 0x4026, {0x83, 0xbb, 0xd7, 0x5b, 0xae, 0x4e, 0xa9, 0x9e}};
static const GUID lc_IID_DXGIDevice = {0x54ec77fa, 0x1377, 0x44e6, {0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}};
static const GUID lc_IID_Texture = {0x6f15aaf2, 0xd208, 0x4e89, {0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}};
// What the handler of the pool's FrameArrived answers to: IUnknown,
// IAgileObject, and TypedEventHandler<Direct3D11CaptureFramePool, Object>.
static const GUID lc_IID_Unknown = {0x00000000, 0x0000, 0x0000, {0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const GUID lc_IID_Agile = {0x94ea2b94, 0xe9cc, 0x49e0, {0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90}};
static const GUID lc_IID_FrameArrived = {0x51a947f7, 0x79cf, 0x5a3e, {0xa3, 0xa5, 0x12, 0x89, 0xcf, 0xa6, 0xdf, 0xe8}};

typedef struct {
	int w, h;
} lc_size;

typedef void *lc_hstring;
typedef HRESULT(WINAPI *ro_init_fn)(int);
typedef HRESULT(WINAPI *ro_factory_fn)(lc_hstring, REFIID, void **);
typedef HRESULT(WINAPI *str_create_fn)(const WCHAR *, UINT32, lc_hstring *);
typedef HRESULT(WINAPI *str_delete_fn)(lc_hstring);
typedef HRESULT(WINAPI *d3d_device_fn)(void *, void **);

// A method of a COM object, by its place in the vtable: IInspectable's own
// six come before those of a WinRT interface, IUnknown's three before those
// of a classic one.
#define LC_VT(o, i) ((*(void ***)(o))[i])
#define LC_CALL(o, i, type, ...) (((type)LC_VT(o, i))((o), ##__VA_ARGS__))

typedef HRESULT(STDMETHODCALLTYPE *m_qi)(void *, REFIID, void **);
typedef ULONG(STDMETHODCALLTYPE *m_release)(void *);
typedef HRESULT(STDMETHODCALLTYPE *m_none)(void *);
typedef HRESULT(STDMETHODCALLTYPE *m_out)(void *, void **);
typedef HRESULT(STDMETHODCALLTYPE *m_size)(void *, lc_size *);
typedef HRESULT(STDMETHODCALLTYPE *m_flag)(void *, unsigned char);
typedef HRESULT(STDMETHODCALLTYPE *m_for_monitor)(void *, HMONITOR, REFIID, void **);
typedef HRESULT(STDMETHODCALLTYPE *m_for_window)(void *, HWND, REFIID, void **);
typedef HRESULT(STDMETHODCALLTYPE *m_pool_new)(void *, void *, int, int, lc_size, void **);
typedef HRESULT(STDMETHODCALLTYPE *m_pool_recreate)(void *, void *, int, int, lc_size);
typedef HRESULT(STDMETHODCALLTYPE *m_session_new)(void *, void *, void **);
typedef HRESULT(STDMETHODCALLTYPE *m_get_interface)(void *, REFIID, void **);
typedef HRESULT(STDMETHODCALLTYPE *m_time)(void *, int64_t *);
typedef HRESULT(STDMETHODCALLTYPE *m_add_handler)(void *, void *, int64_t *);
typedef HRESULT(STDMETHODCALLTYPE *m_remove_handler)(void *, int64_t);

#define LC_QI(o, iid, out) LC_CALL(o, 0, m_qi, iid, out)
#define LC_FREE(p) \
	do { \
		if (p) { \
			LC_CALL(p, 2, m_release); \
			(p) = NULL; \
		} \
	} while (0)

#define LC_BGRA 87 // DirectXPixelFormat.B8G8R8A8UIntNormalized
#define LC_BUFFERS 2

static ro_factory_fn ro_factory;
static str_create_fn str_create;
static str_delete_fn str_delete;
static d3d_device_fn d3d_device;

static int wgc_load(void) {
	static int loaded, ok;
	if (loaded) {
		return ok;
	}
	loaded = 1;
	HMODULE combase = LoadLibraryW(L"combase.dll");
	HMODULE d3d = LoadLibraryW(L"d3d11.dll");
	if (!combase || !d3d) {
		return 0;
	}
	ro_init_fn ro_init = (ro_init_fn)GetProcAddress(combase, "RoInitialize");
	ro_factory = (ro_factory_fn)GetProcAddress(combase, "RoGetActivationFactory");
	str_create = (str_create_fn)GetProcAddress(combase, "WindowsCreateString");
	str_delete = (str_delete_fn)GetProcAddress(combase, "WindowsDeleteString");
	d3d_device = (d3d_device_fn)GetProcAddress(d3d, "CreateDirect3D11DeviceFromDXGIDevice");
	if (!ro_init || !ro_factory || !str_create || !str_delete || !d3d_device) {
		return 0;
	}
	// This thread joins the multithreaded apartment and stays in it, which
	// keeps the apartment there for whichever thread captures next.
	ro_init(1);
	ok = 1;
	return 1;
}

static HRESULT factory(const WCHAR *name, UINT32 len, REFIID iid, void **out) {
	lc_hstring s = NULL;
	HRESULT hr = str_create(name, len, &s);
	if (SUCCEEDED(hr)) {
		hr = ro_factory(s, iid, out);
		str_delete(s);
	}
	return hr;
}

// lc_arrived is the handler of the pool's FrameArrived, which sets an
// event: the capture waits on it for the next picture rather than asking
// for one at a fixed rate, as Discord's does. The pool is free-threaded,
// and calls it on a thread of its own.
typedef struct lc_arrived lc_arrived;
typedef struct {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(lc_arrived *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(lc_arrived *);
	ULONG(STDMETHODCALLTYPE *Release)(lc_arrived *);
	HRESULT(STDMETHODCALLTYPE *Invoke)(lc_arrived *, void *, void *);
} lc_arrived_vtbl;
struct lc_arrived {
	const lc_arrived_vtbl *lpVtbl;
	LONG refs;
	HANDLE event;
};

static HRESULT STDMETHODCALLTYPE arrived_qi(lc_arrived *a, REFIID iid, void **out) {
	if (IsEqualGUID(iid, &lc_IID_Unknown) || IsEqualGUID(iid, &lc_IID_Agile) || IsEqualGUID(iid, &lc_IID_FrameArrived)) {
		InterlockedIncrement(&a->refs);
		*out = a;
		return S_OK;
	}
	*out = NULL;
	return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE arrived_addref(lc_arrived *a) {
	return (ULONG)InterlockedIncrement(&a->refs);
}

static ULONG STDMETHODCALLTYPE arrived_release(lc_arrived *a) {
	LONG n = InterlockedDecrement(&a->refs);
	if (n == 0) {
		CloseHandle(a->event);
		free(a);
	}
	return (ULONG)n;
}

static HRESULT STDMETHODCALLTYPE arrived_invoke(lc_arrived *a, void *pool, void *args) {
	(void)pool;
	(void)args;
	SetEvent(a->event);
	return S_OK;
}

static const lc_arrived_vtbl arrived_vtbl = {arrived_qi, arrived_addref, arrived_release, arrived_invoke};

struct lc_wgc {
	void *device, *item, *pool, *session;
	void *frame; // held while its texture is read
	lc_size size;
	// arrived is told of each picture, registered as token; NULL where it
	// could not be, and the capture is polled as before.
	lc_arrived *arrived;
	int64_t token;
	// time is when the last picture was made, in microseconds of the
	// performance counter.
	int64_t time;
};

// closed closes a WinRT object, which its last reference alone does not.
static void closed(void *o) {
	void *c = NULL;
	if (o && SUCCEEDED(LC_QI(o, &lc_IID_Closable, &c)) && c) {
		LC_CALL(c, 6, m_none);
		LC_FREE(c);
	}
}

void lc_wgc_close(lc_wgc *c) {
	if (!c) {
		return;
	}
	closed(c->frame);
	LC_FREE(c->frame);
	if (c->arrived) {
		LC_CALL(c->pool, 9, m_remove_handler, c->token);
		arrived_release(c->arrived);
		c->arrived = NULL;
	}
	closed(c->session);
	LC_FREE(c->session);
	closed(c->pool);
	LC_FREE(c->pool);
	LC_FREE(c->item);
	LC_FREE(c->device);
	free(c);
}

// wgc_open captures the window hwnd, or else the screen monitor.
static lc_wgc *wgc_open(void *dev, HWND hwnd, HMONITOR monitor) {
	if (GetEnvironmentVariableW(L"LINKCORD_NO_WGC", NULL, 0) != 0 || !wgc_load()) {
		return NULL;
	}
	lc_wgc *c = calloc(1, sizeof *c);
	void *dxgi = NULL, *interop = NULL, *statics = NULL, *s2 = NULL, *s3 = NULL;
	IUnknown *d = dev;
	int ok = 0;
	if (FAILED(d->lpVtbl->QueryInterface(d, &lc_IID_DXGIDevice, &dxgi)) || FAILED(d3d_device(dxgi, &c->device))) {
		goto done;
	}
	static const WCHAR item[] = L"Windows.Graphics.Capture.GraphicsCaptureItem";
	static const WCHAR pool[] = L"Windows.Graphics.Capture.Direct3D11CaptureFramePool";
	if (FAILED(factory(item, (UINT32)(sizeof item / sizeof item[0] - 1), &lc_IID_ItemInterop, &interop)) ||
	    FAILED(hwnd ? LC_CALL(interop, 3, m_for_window, hwnd, &lc_IID_Item, &c->item)
	                : LC_CALL(interop, 4, m_for_monitor, monitor, &lc_IID_Item, &c->item)) ||
	    FAILED(LC_CALL(c->item, 7, m_size, &c->size)) ||
	    FAILED(factory(pool, (UINT32)(sizeof pool / sizeof pool[0] - 1), &lc_IID_PoolStatics2, &statics)) ||
	    FAILED(LC_CALL(statics, 6, m_pool_new, c->device, LC_BGRA, LC_BUFFERS, c->size, &c->pool)) ||
	    FAILED(LC_CALL(c->pool, 10, m_session_new, c->item, &c->session))) {
		goto done;
	}
	// The pointer is drawn by the capturer, as for desktop duplication: a
	// Windows that cannot leave it out would show it twice.
	if (FAILED(LC_QI(c->session, &lc_IID_Session2, &s2)) || FAILED(LC_CALL(s2, 7, m_flag, 0))) {
		goto done;
	}
	// No yellow frame around the screen or window. Windows 11 lets it be left out
	// (IGraphicsCaptureSession3.IsBorderRequired); Windows 10 has no way to,
	// and draws it for as long as the stream lasts. There, as Discord does,
	// the screen is taken by desktop duplication, which shows nothing
	// (LINKCORD_WGC_BORDER keeps this capture with its frame).
	if (FAILED(LC_QI(c->session, &lc_IID_Session3, &s3)) || FAILED(LC_CALL(s3, 7, m_flag, 0))) {
		if (GetEnvironmentVariableW(L"LINKCORD_WGC_BORDER", NULL, 0) == 0) {
			goto done;
		}
	}
	// FrameArrived (IDirect3D11CaptureFramePool's eighth method), before
	// capturing starts, for the first picture to be told of too.
	lc_arrived *a = calloc(1, sizeof *a);
	if (a && (a->event = CreateEventW(NULL, FALSE, FALSE, NULL))) {
		a->lpVtbl = &arrived_vtbl;
		a->refs = 1;
		if (SUCCEEDED(LC_CALL(c->pool, 8, m_add_handler, a, &c->token))) {
			c->arrived = a;
		} else {
			arrived_release(a);
		}
	} else {
		free(a);
	}
	ok = SUCCEEDED(LC_CALL(c->session, 6, m_none));
done:
	LC_FREE(s3);
	LC_FREE(s2);
	LC_FREE(statics);
	LC_FREE(interop);
	LC_FREE(dxgi);
	if (!ok) {
		lc_wgc_close(c);
		return NULL;
	}
	return c;
}

lc_wgc *lc_wgc_open(void *dev, void *monitor) {
	return wgc_open(dev, NULL, (HMONITOR)monitor);
}

// lc_wgc_open_window captures the window hwnd, its frame included, wherever it
// is and whatever covers it. As for a screen, only where Windows leaves out
// the yellow frame (Windows 11).
lc_wgc *lc_wgc_open_window(void *dev, uintptr_t hwnd) {
	return wgc_open(dev, (HWND)hwnd, NULL);
}

// lc_wgc_next takes the newest picture, dropping older ones: 1 with its
// texture, to be released and followed by lc_wgc_done; 0 with none new; -1
// when capturing stopped.
int lc_wgc_next(lc_wgc *c, void **tex) {
	void *frame = NULL;
	for (;;) {
		void *f = NULL;
		if (FAILED(LC_CALL(c->pool, 7, m_out, &f))) {
			closed(frame);
			LC_FREE(frame);
			return -1;
		}
		if (!f) {
			break;
		}
		closed(frame);
		LC_FREE(frame);
		frame = f;
	}
	if (!frame) {
		return 0;
	}
	lc_size size;
	void *surface = NULL, *access = NULL;
	int r = -1;
	if (SUCCEEDED(LC_CALL(frame, 8, m_size, &size)) && (size.w != c->size.w || size.h != c->size.h)) {
		// The screen changed size: the pool follows, the next picture fits.
		c->size = size;
		r = SUCCEEDED(LC_CALL(c->pool, 6, m_pool_recreate, c->device, LC_BGRA, LC_BUFFERS, size)) ? 0 : -1;
	} else if (SUCCEEDED(LC_CALL(frame, 6, m_out, &surface)) && SUCCEEDED(LC_QI(surface, &lc_IID_Access, &access)) &&
	           SUCCEEDED(LC_CALL(access, 3, m_get_interface, &lc_IID_Texture, tex))) {
		// SystemRelativeTime: when the compositor made it, in 100 ns of
		// the performance counter.
		int64_t t = 0;
		c->time = SUCCEEDED(LC_CALL(frame, 7, m_time, &t)) && t > 0 ? t / 10 : lc_qpc_us();
		c->frame = frame;
		frame = NULL;
		r = 1;
	}
	LC_FREE(access);
	LC_FREE(surface);
	closed(frame);
	LC_FREE(frame);
	return r;
}

void lc_wgc_done(lc_wgc *c) {
	closed(c->frame);
	LC_FREE(c->frame);
}

int64_t lc_wgc_time(lc_wgc *c) {
	return c->time;
}

// lc_wgc_wait waits up to timeout milliseconds for a picture to arrive: 1
// when one did, 0 when none did, -1 when it cannot be waited for.
int lc_wgc_wait(lc_wgc *c, int timeout) {
	if (!c->arrived) {
		return -1;
	}
	return WaitForSingleObject(c->arrived->event, (DWORD)timeout) == WAIT_OBJECT_0 ? 1 : 0;
}
