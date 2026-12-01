//go:build windows

package win

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	d3dcompiler    = syscall.NewLazyDLL("d3dcompiler_47.dll")
	procD3DCompile = d3dcompiler.NewProc("D3DCompile")
)

const (
	d3dCompileOptimizationLevel3 = 1 << 15
	blobGetBufferPointer         = 3
	blobGetBufferSize            = 4
)

// CompileHLSL compiles one cs_5_0 entry point of src to bytecode with
// d3dcompiler_47, which ships with Windows. name labels errors.
func CompileHLSL(name, src, entry string) ([]byte, error) {
	if err := procD3DCompile.Find(); err != nil {
		return nil, fmt.Errorf("win: d3dcompiler_47.dll: %w", err)
	}
	srcB := []byte(src)
	nameB := append([]byte(name), 0)
	entryB := append([]byte(entry), 0)
	target := append([]byte("cs_5_0"), 0)
	var code, errs *Object
	r := d3dCompile(uintptr(unsafe.Pointer(&srcB[0])), uintptr(len(srcB)), uintptr(unsafe.Pointer(&nameB[0])),
		uintptr(unsafe.Pointer(&entryB[0])), uintptr(unsafe.Pointer(&target[0])),
		uintptr(unsafe.Pointer(&code)), uintptr(unsafe.Pointer(&errs)))
	if errs != nil {
		msg := string(blobBytes(errs))
		errs.Release()
		if err := hr(r); err != nil {
			if code != nil {
				code.Release()
			}
			return nil, fmt.Errorf("win: D3DCompile %s %s: %w: %s", name, entry, err, msg)
		}
	}
	if err := hr(r); err != nil {
		return nil, fmt.Errorf("win: D3DCompile %s %s: %w", name, entry, err)
	}
	out := append([]byte(nil), blobBytes(code)...)
	code.Release()
	return out, nil
}

//go:uintptrescapes
func d3dCompile(src, n, name, entry, target, code, errs uintptr) uintptr {
	r, _, _ := procD3DCompile.Call(src, n, name, 0, 0, entry, target, d3dCompileOptimizationLevel3, 0, code, errs)
	return r
}

func blobBytes(blob *Object) []byte {
	p := blob.call0(blobGetBufferPointer)
	n := blob.call0(blobGetBufferSize)
	return unsafe.Slice((*byte)(Ptr(p)), n)
}
