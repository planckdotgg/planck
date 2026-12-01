//go:build windows

package win

import (
	"fmt"
	"unsafe"
)

// Direct3D 11 compute bindings. Setup calls may allocate; the per-frame
// ones (CS*, Dispatch, UpdateSubresource) take heap pointers and use the
// fixed-arity calls.

const (
	D3D11_BIND_CONSTANT_BUFFER  = 0x4
	D3D11_BIND_UNORDERED_ACCESS = 0x80

	// D3D11_FORMAT_SUPPORT_TYPED_UNORDERED_ACCESS_VIEW
	FormatSupportTypedUAV = 0x400000

	viewDimTexture2D = 4

	devCreateBuffer              = 3
	devCreateShaderResourceView  = 7
	devCreateUnorderedAccessView = 8
	devCreateComputeShader       = 18
	devCheckFormatSupport        = 29

	ctxDispatch                  = 41
	ctxUpdateSubresource         = 48
	ctxCSSetShaderResources      = 67
	ctxCSSetUnorderedAccessViews = 68
	ctxCSSetShader               = 69
	ctxCSSetConstantBuffers      = 71
)

type bufferDesc struct {
	ByteWidth, Usage, BindFlags, CPUAccessFlags, MiscFlags, StructureByteStride uint32
}

type viewDesc struct {
	Format, ViewDimension uint32
	U                     [4]uint32
}

// CheckFormatSupport returns the D3D11_FORMAT_SUPPORT flags of format.
func (d Device) CheckFormatSupport(format uint32) uint32 {
	var s uint32
	if hr(d.call2(devCheckFormatSupport, uintptr(format), uintptr(unsafe.Pointer(&s)))) != nil {
		return 0
	}
	return s
}

// CreateComputeShader makes a compute shader from CompileHLSL's bytecode.
func (d Device) CreateComputeShader(code []byte) (*Object, error) {
	var cs *Object
	if err := hr(d.call4(devCreateComputeShader, uintptr(unsafe.Pointer(&code[0])), uintptr(len(code)), 0, uintptr(unsafe.Pointer(&cs)))); err != nil {
		return nil, fmt.Errorf("win: CreateComputeShader: %w", err)
	}
	return cs, nil
}

// CreateConstantBuffer makes a default-usage constant buffer of size
// bytes (a multiple of 16), updated with UpdateSubresource.
func (d Device) CreateConstantBuffer(size int) (*Object, error) {
	desc := bufferDesc{ByteWidth: uint32(size), Usage: D3D11_USAGE_DEFAULT, BindFlags: D3D11_BIND_CONSTANT_BUFFER}
	var b *Object
	if err := hr(d.call3(devCreateBuffer, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&b)))); err != nil {
		return nil, fmt.Errorf("win: CreateBuffer: %w", err)
	}
	return b, nil
}

// CreateTexture2DSRV views mip 0 of a 2D texture as format.
func (d Device) CreateTexture2DSRV(tex *Object, format uint32) (*Object, error) {
	desc := viewDesc{Format: format, ViewDimension: viewDimTexture2D, U: [4]uint32{0, 1}}
	var v *Object
	if err := hr(d.call3(devCreateShaderResourceView, uintptr(unsafe.Pointer(tex)), uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&v)))); err != nil {
		return nil, fmt.Errorf("win: CreateShaderResourceView: %w", err)
	}
	return v, nil
}

// CreateTexture2DUAV views mip 0 of a 2D texture as a typed UAV of format.
func (d Device) CreateTexture2DUAV(tex *Object, format uint32) (*Object, error) {
	desc := viewDesc{Format: format, ViewDimension: viewDimTexture2D}
	var v *Object
	if err := hr(d.call3(devCreateUnorderedAccessView, uintptr(unsafe.Pointer(tex)), uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&v)))); err != nil {
		return nil, fmt.Errorf("win: CreateUnorderedAccessView: %w", err)
	}
	return v, nil
}

// CSBinding holds what one compute dispatch binds, on the heap, so binding
// it does not allocate.
type CSBinding struct {
	Shader  *Object
	SRV     [1]*Object
	UAV     [1]*Object
	CB      [1]*Object
	counts  [1]uint32
	nullSRV [1]*Object
	nullUAV [1]*Object
}

// UpdateSubresource copies src (a heap pointer) into a buffer.
func (c Context) UpdateSubresource(dst *Object, src unsafe.Pointer) {
	c.call6(ctxUpdateSubresource, uintptr(unsafe.Pointer(dst)), 0, 0, uintptr(src), 0, 0)
}

// Dispatch binds b, runs x*y*1 thread groups and unbinds the views so the
// output can feed an encoder and the input be released.
func (c Context) Dispatch(b *CSBinding, x, y int) {
	c.call3(ctxCSSetShader, uintptr(unsafe.Pointer(b.Shader)), 0, 0)
	c.call3(ctxCSSetConstantBuffers, 0, 1, uintptr(unsafe.Pointer(&b.CB[0])))
	c.call3(ctxCSSetShaderResources, 0, 1, uintptr(unsafe.Pointer(&b.SRV[0])))
	c.call4(ctxCSSetUnorderedAccessViews, 0, 1, uintptr(unsafe.Pointer(&b.UAV[0])), uintptr(unsafe.Pointer(&b.counts[0])))
	c.call3(ctxDispatch, uintptr(max(x, 1)), uintptr(max(y, 1)), 1)
	c.call3(ctxCSSetShaderResources, 0, 1, uintptr(unsafe.Pointer(&b.nullSRV[0])))
	c.call4(ctxCSSetUnorderedAccessViews, 0, 1, uintptr(unsafe.Pointer(&b.nullUAV[0])), uintptr(unsafe.Pointer(&b.counts[0])))
}
