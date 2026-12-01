//go:build windows

package win

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	procGetDisplayConfigBufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfig          = user32.NewProc("QueryDisplayConfig")
	procDisplayConfigGetDeviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
)

const (
	qdcOnlyActivePaths     = 0x2
	infoGetSourceName      = 1
	infoGetSDRWhiteLevel   = 11
	errInsufficientBuffer  = 122
	defaultSDRWhiteNits    = 80.0
	sdrWhiteLevelPerScRGB1 = 1000.0
)

type dcLUID struct {
	Low  uint32
	High int32
}

// DISPLAYCONFIG_PATH_INFO, 72 bytes.
type dcPath struct {
	SrcAdapter         dcLUID
	SrcID, SrcMode     uint32
	SrcFlags           uint32
	TgtAdapter         dcLUID
	TgtID, TgtMode     uint32
	Tech, Rot, Scaling uint32
	RefreshNum         uint32
	RefreshDen         uint32
	ScanLine           uint32
	Available          int32
	TgtFlags           uint32
	Flags              uint32
}

type dcHeader struct {
	Type, Size uint32
	Adapter    dcLUID
	ID         uint32
}

type dcSourceName struct {
	Header dcHeader
	GDI    [32]uint16
}

type dcSDRWhite struct {
	Header dcHeader
	Level  uint32
}

// SDRWhiteNits is the luminance Windows composes SDR white at on the
// display with this GDI name (`\\.\DISPLAY1`) while it is in HDR: the
// "SDR content brightness" slider, 80 nits at its lowest.
func SDRWhiteNits(gdiName string) (float64, error) {
	paths, err := activePaths()
	if err != nil {
		return defaultSDRWhiteNits, err
	}
	for i := range paths {
		p := &paths[i]
		n := new(dcSourceName)
		n.Header = dcHeader{Type: infoGetSourceName, Size: uint32(unsafe.Sizeof(*n)), Adapter: p.SrcAdapter, ID: p.SrcID}
		if dcGetDeviceInfo(&n.Header) != nil || syscall.UTF16ToString(n.GDI[:]) != gdiName {
			continue
		}
		w := new(dcSDRWhite)
		w.Header = dcHeader{Type: infoGetSDRWhiteLevel, Size: uint32(unsafe.Sizeof(*w)), Adapter: p.TgtAdapter, ID: p.TgtID}
		if err := dcGetDeviceInfo(&w.Header); err != nil {
			return defaultSDRWhiteNits, err
		}
		return SDRWhiteLevelNits(w.Level), nil
	}
	return defaultSDRWhiteNits, fmt.Errorf("win: no active display path for %s", gdiName)
}

// SDRWhiteLevelNits converts DISPLAYCONFIG_SDR_WHITE_LEVEL, where 1000
// is 80 nits, to nits.
func SDRWhiteLevelNits(level uint32) float64 {
	if level == 0 {
		return defaultSDRWhiteNits
	}
	return float64(level) / sdrWhiteLevelPerScRGB1 * defaultSDRWhiteNits
}

func activePaths() ([]dcPath, error) {
	for range 4 {
		var np, nm uint32
		if r, _, _ := syscall.SyscallN(procGetDisplayConfigBufferSizes.Addr(), qdcOnlyActivePaths,
			uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&nm))); r != 0 {
			return nil, fmt.Errorf("win: GetDisplayConfigBufferSizes: %w", syscall.Errno(r))
		}
		paths := make([]dcPath, np+1)
		modes := make([]byte, 64*(nm+1))
		np, nm = uint32(len(paths)), nm+1
		r, _, _ := syscall.SyscallN(procQueryDisplayConfig.Addr(), qdcOnlyActivePaths,
			uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths[0])),
			uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes[0])), 0)
		if r == errInsufficientBuffer {
			continue
		}
		if r != 0 {
			return nil, fmt.Errorf("win: QueryDisplayConfig: %w", syscall.Errno(r))
		}
		return paths[:np], nil
	}
	return nil, errors.New("win: QueryDisplayConfig: display layout kept changing")
}

func dcGetDeviceInfo(h *dcHeader) error {
	if r, _, _ := syscall.SyscallN(procDisplayConfigGetDeviceInfo.Addr(), uintptr(unsafe.Pointer(h))); r != 0 {
		return fmt.Errorf("win: DisplayConfigGetDeviceInfo(%d): %w", h.Type, syscall.Errno(r))
	}
	return nil
}
