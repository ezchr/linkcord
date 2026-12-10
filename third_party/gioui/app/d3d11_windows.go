// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"fmt"
	"os"
	"unsafe"

	"gioui.org/gpu"
	"gioui.org/internal/d3d11"
)

type d3d11Context struct {
	win *window
	dev *d3d11.Device
	ctx *d3d11.DeviceContext

	swchain       *d3d11.IDXGISwapChain
	renderTarget  *d3d11.RenderTargetView
	width, height int
	// composed is the window, when its picture goes through
	// WindowComposition: its swap chain then has no window of its own and
	// is sized here.
	composed uintptr
}

// Composition shows a window's picture through DirectComposition, with
// pictures of its own under it (Linkcord's video layer).
type Composition interface {
	// NewSwapChain makes a swap chain of the Direct3D 11 device dev for the
	// window hwnd, w by h, R8G8B8A8_UNORM with premultiplied alpha, and
	// shows it in the window. It returns nil where it cannot: the window is
	// then drawn the usual way.
	NewSwapChain(hwnd uintptr, dev unsafe.Pointer, w, h int) unsafe.Pointer
	// Presenting is called before each picture of the window is
	// presented, for what is under it to change in step with it.
	Presenting(hwnd uintptr)
	// Closed is called when the window's swap chain is let go.
	Closed(hwnd uintptr)
}

// WindowComposition, set before windows are made, shows them through it.
var WindowComposition Composition

const debugDirectX = false

func init() {
	drivers = append(drivers, gpuAPI{
		priority: 1,
		initializer: func(w *window) (context, error) {
			hwnd, _, _ := w.HWND()
			var flags uint32
			if debugDirectX {
				flags |= d3d11.CREATE_DEVICE_DEBUG
			}
			dev, ctx, _, err := d3d11.CreateDevice(
				d3d11.DRIVER_TYPE_HARDWARE,
				flags,
			)
			if err != nil || os.Getenv("GIO_D3D11_WARP") == "1" {
				// Old machines without a Direct3D 11 capable driver, such as
				// many Windows 7 installs and virtual machines, can still
				// render with the WARP software rasterizer.
				if dev != nil {
					d3d11.IUnknownRelease(unsafe.Pointer(ctx), ctx.Vtbl.Release)
					d3d11.IUnknownRelease(unsafe.Pointer(dev), dev.Vtbl.Release)
				}
				var werr error
				dev, ctx, _, werr = d3d11.CreateDevice(d3d11.DRIVER_TYPE_WARP, flags)
				if werr != nil {
					if err == nil {
						err = werr
					}
					return nil, fmt.Errorf("NewContext: %v", err)
				}
			}
			if comp := WindowComposition; comp != nil {
				_, width, height := w.HWND()
				if sc := comp.NewSwapChain(uintptr(hwnd), unsafe.Pointer(dev), max(width, 1), max(height, 1)); sc != nil {
					return &d3d11Context{win: w, dev: dev, ctx: ctx, swchain: (*d3d11.IDXGISwapChain)(sc), composed: uintptr(hwnd)}, nil
				}
			}
			swchain, err := d3d11.CreateSwapChain(dev, hwnd)
			if err != nil {
				d3d11.IUnknownRelease(unsafe.Pointer(ctx), ctx.Vtbl.Release)
				d3d11.IUnknownRelease(unsafe.Pointer(dev), dev.Vtbl.Release)
				return nil, err
			}
			return &d3d11Context{win: w, dev: dev, ctx: ctx, swchain: swchain}, nil
		},
	})
}

func (c *d3d11Context) API() gpu.API {
	return gpu.Direct3D11{Device: unsafe.Pointer(c.dev)}
}

func (c *d3d11Context) RenderTarget() (gpu.RenderTarget, error) {
	return gpu.Direct3D11RenderTarget{
		RenderTarget: unsafe.Pointer(c.renderTarget),
	}, nil
}

func (c *d3d11Context) Present() error {
	if c.composed != 0 {
		WindowComposition.Presenting(c.composed)
	}
	return wrapErr(c.swchain.Present(1, 0))
}

// windowTag is the window, when what is drawn may leave holes for pictures
// under it, or 0.
func (c *d3d11Context) windowTag() uintptr { return c.composed }

func wrapErr(err error) error {
	if err, ok := err.(d3d11.ErrorCode); ok {
		switch err.Code {
		case d3d11.DXGI_STATUS_OCCLUDED:
			// Ignore
			return nil
		case d3d11.DXGI_ERROR_DEVICE_RESET, d3d11.DXGI_ERROR_DEVICE_REMOVED, d3d11.D3DDDIERR_DEVICEREMOVED:
			return gpu.ErrDeviceLost
		}
	}
	return err
}

func (c *d3d11Context) Refresh() error {
	var width, height int
	_, width, height = c.win.HWND()
	if c.renderTarget != nil && width == c.width && height == c.height {
		return nil
	}
	c.releaseFBO()
	// A swap chain of a composition has no window to take its size from.
	if err := c.swchain.ResizeBuffers(0, uint32(max(width, 1)), uint32(max(height, 1)), d3d11.DXGI_FORMAT_UNKNOWN, 0); err != nil {
		return wrapErr(err)
	}
	c.width = width
	c.height = height

	backBuffer, err := c.swchain.GetBuffer(0, &d3d11.IID_Texture2D)
	if err != nil {
		return err
	}
	texture := (*d3d11.Resource)(unsafe.Pointer(backBuffer))
	var renderTarget *d3d11.RenderTargetView
	if c.composed != 0 {
		// The swap chain is not sRGB itself: the view is.
		renderTarget, err = c.dev.CreateRenderTargetViewFormat(texture, d3d11.DXGI_FORMAT_R8G8B8A8_UNORM_SRGB)
	} else {
		renderTarget, err = c.dev.CreateRenderTargetView(texture)
	}
	d3d11.IUnknownRelease(unsafe.Pointer(backBuffer), backBuffer.Vtbl.Release)
	if err != nil {
		return err
	}
	c.renderTarget = renderTarget
	return nil
}

func (c *d3d11Context) Lock() error {
	c.ctx.OMSetRenderTargets(c.renderTarget, nil)
	return nil
}

func (c *d3d11Context) Unlock() {}

func (c *d3d11Context) Release() {
	c.releaseFBO()
	if c.swchain != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.swchain), c.swchain.Vtbl.Release)
	}
	if c.composed != 0 {
		WindowComposition.Closed(c.composed)
	}
	if c.ctx != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.ctx), c.ctx.Vtbl.Release)
	}
	if c.dev != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.dev), c.dev.Vtbl.Release)
	}
	*c = d3d11Context{}
	if debugDirectX {
		d3d11.ReportLiveObjects()
	}
}

func (c *d3d11Context) releaseFBO() {
	if c.renderTarget != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.renderTarget), c.renderTarget.Vtbl.Release)
		c.renderTarget = nil
	}
}
