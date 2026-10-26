//go:build windows && (amd64 || arm64)

package video

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Decoding on the graphics card: the Source Reader is given a Direct3D 11
// device (through a DXGI device manager), so Windows decodes with the
// card's video decoder and its video processor converts and scales the
// pictures there; only the finished, small RGB32 picture is copied back.
// Without one, a 1080p or 4K video is decoded on the processor, which may
// not keep up. Every step can fail on some computer (no Direct3D 11, a
// virtual machine, a driver that won't): the decoder then works on the
// processor as before.

var (
	d3d11                         = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDevice         = d3d11.NewProc("D3D11CreateDevice")
	procMFCreateDXGIDeviceManager = mfplat.NewProc("MFCreateDXGIDeviceManager")
)

var (
	// MF_SOURCE_READER_D3D_MANAGER (mfreadwrite.h).
	mfReaderD3DManager = windows.GUID{Data1: 0xec822da2, Data2: 0xe1e9, Data3: 0x4b29, Data4: [8]byte{0xa0, 0xd8, 0x56, 0x3c, 0x71, 0x9f, 0x52, 0x69}}
	// MF_READWRITE_ENABLE_HARDWARE_TRANSFORMS (mfreadwrite.h).
	mfReadwriteHardwareTransforms = windows.GUID{Data1: 0xa634a91c, Data2: 0x822b, Data3: 0x41b9, Data4: [8]byte{0xa4, 0x94, 0x4d, 0xe4, 0x64, 0x36, 0x12, 0xb0}}
	// IID_ID3D10Multithread (d3d10.h).
	iidID3D10Multithread = windows.GUID{Data1: 0x9b7e4e00, Data2: 0x342c, Data3: 0x4106, Data4: [8]byte{0xa1, 0x9f, 0x4f, 0x27, 0x04, 0xf6, 0x89, 0xf0}}
)

const (
	d3dDriverTypeHardware   = 1     // D3D_DRIVER_TYPE_HARDWARE
	d3d11CreateVideoSupport = 0x800 // D3D11_CREATE_DEVICE_VIDEO_SUPPORT
	d3d11CreateBGRASupport  = 0x20  // D3D11_CREATE_DEVICE_BGRA_SUPPORT
	d3d11SDKVersion         = 7

	mSetUnknown = 27 // IMFAttributes: SetString 25, SetBlob 26, SetUnknown 27

	// ID3D10Multithread: Enter 3, Leave 4, SetMultithreadProtected 5.
	mSetMultithreadProtected = 5
	// IMFDXGIDeviceManager: CloseDeviceHandle 3, GetVideoService 4,
	// LockDevice 5, OpenDeviceHandle 6, ResetDevice 7.
	mResetDevice = 7
)

// mfGPU is a Direct3D 11 device and the DXGI device manager the Source
// Reader takes it through.
type mfGPU struct {
	dev mfCOM // ID3D11Device
	mgr mfCOM // IMFDXGIDeviceManager
}

func (g *mfGPU) release() {
	g.mgr.release()
	g.dev.release()
}

// newGPU makes a Direct3D 11 device with video support on the graphics
// card and a device manager holding it.
func newGPU() (*mfGPU, error) {
	for _, p := range []*windows.LazyProc{procD3D11CreateDevice, procMFCreateDXGIDeviceManager} {
		if p.Find() != nil {
			return nil, errors.New("no Direct3D 11 video on this Windows")
		}
	}
	g := &mfGPU{}
	var dp unsafe.Pointer
	hr, _, _ := procD3D11CreateDevice.Call(0, d3dDriverTypeHardware, 0, d3d11CreateVideoSupport|d3d11CreateBGRASupport,
		0, 0, d3d11SDKVersion, uintptr(unsafe.Pointer(&dp)), 0, 0)
	if int32(hr) < 0 || dp == nil {
		return nil, fmt.Errorf("no Direct3D 11 device with video (error 0x%08X)", uint32(hr))
	}
	g.dev = mfCOM{dp}
	// The decoder uses the device from threads of its own.
	var mp unsafe.Pointer
	if g.dev.call(mQueryInterface, uintptr(unsafe.Pointer(&iidID3D10Multithread)), uintptr(unsafe.Pointer(&mp))) >= 0 && mp != nil {
		mt := mfCOM{mp}
		mt.call(mSetMultithreadProtected, 1)
		mt.release()
	}
	var token uint32
	var gp unsafe.Pointer
	if hr, _, _ := procMFCreateDXGIDeviceManager.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&gp))); int32(hr) < 0 || gp == nil {
		g.release()
		return nil, fmt.Errorf("no DXGI device manager (error 0x%08X)", uint32(hr))
	}
	g.mgr = mfCOM{gp}
	if hr := g.mgr.call(mResetDevice, uintptr(g.dev.p), uintptr(token)); hr < 0 {
		g.release()
		return nil, fmt.Errorf("the DXGI device manager won't take the device (error 0x%08X)", uint32(hr))
	}
	return g, nil
}

// useGPU sets the reader attributes that make it decode on g.
func useGPU(attrs mfCOM, g *mfGPU) int32 {
	if hr := attrs.call(mSetUnknown, uintptr(unsafe.Pointer(&mfReaderD3DManager)), uintptr(g.mgr.p)); hr < 0 {
		return hr
	}
	return attrs.call(mSetUINT32, uintptr(unsafe.Pointer(&mfReadwriteHardwareTransforms)), 1)
}
