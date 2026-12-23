package stars

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/bits"
	"os"
	"path/filepath"
)

// xvfbScreenFile is the file where Xvfb keeps the content of its first screen,
// in the directory given with -fbdir. It has the format of an xwd dump.
const xvfbScreenFile = "Xvfb_screen0"

// Position of the fields we need in the header of a xwd file. The header is an
// array of big endian uint32.
const (
	xwdHeaderSize = iota
	xwdFileVersion
	xwdPixmapFormat
	xwdPixmapDepth
	xwdWidth
	xwdHeight
	xwdXOffset
	xwdByteOrder // of the pixels: 0 is little endian
	xwdBitmapUnit
	xwdBitmapBitOrder
	xwdBitmapPad
	xwdBitsPerPixel
	xwdBytesPerLine
	xwdVisualClass
	xwdRedMask
	xwdGreenMask
	xwdBlueMask
	xwdBitsPerRGB
	xwdColormapEntries
	xwdColors
	xwdFields // number of fields above
)

const (
	xwdVersion   = 7
	xwdColorSize = 12 // size of an entry of the color map, which follows the header
	xwdMaxSide   = 1 << 14
)

// Screenshot returns a PNG picture of the virtual screen, where stars! shows its
// error messages.
func (r *Runner) Screenshot() ([]byte, error) {
	if r.screenDir == "" {
		return nil, errors.New("no virtual screen")
	}
	content, err := os.ReadFile(filepath.Join(r.screenDir, xvfbScreenFile))
	if err != nil {
		return nil, err
	}
	return xwdToPNG(content)
}

// xwdToPNG converts a true color xwd dump with 16 or 32 bits per pixel.
func xwdToPNG(content []byte) ([]byte, error) {
	if len(content) < 4*xwdFields {
		return nil, errors.New("xwd: file too short")
	}
	var h [xwdFields]int
	for i := range h {
		h[i] = int(binary.BigEndian.Uint32(content[4*i:]))
	}
	width, height, lineSize, pixelSize := h[xwdWidth], h[xwdHeight], h[xwdBytesPerLine], h[xwdBitsPerPixel]/8
	if h[xwdFileVersion] != xwdVersion || (pixelSize != 2 && pixelSize != 4) ||
		width < 1 || width > xwdMaxSide || height < 1 || height > xwdMaxSide || lineSize < width*pixelSize {
		return nil, fmt.Errorf("xwd: unsupported format: %v", h)
	}
	start := h[xwdHeaderSize] + h[xwdColors]*xwdColorSize
	if len(content) < start+height*lineSize {
		return nil, errors.New("xwd: truncated pixels")
	}
	pixels := content[start:]

	var order binary.ByteOrder = binary.LittleEndian
	if h[xwdByteOrder] != 0 {
		order = binary.BigEndian
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			p := pixels[y*lineSize+x*pixelSize:]
			var value uint32
			if pixelSize == 2 {
				value = uint32(order.Uint16(p))
			} else {
				value = order.Uint32(p)
			}
			img.SetRGBA(x, y, color.RGBA{
				R: colorComponent(value, uint32(h[xwdRedMask])),   //nolint:gosec // read from a uint32
				G: colorComponent(value, uint32(h[xwdGreenMask])), //nolint:gosec // read from a uint32
				B: colorComponent(value, uint32(h[xwdBlueMask])),  //nolint:gosec // read from a uint32
				A: 0xFF,
			})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// colorComponent extracts the bits of mask from a pixel and scales them to 0-255.
func colorComponent(pixel, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	shift := bits.TrailingZeros32(mask)
	return uint8(uint64((pixel&mask)>>shift) * 0xFF / uint64(mask>>shift)) //nolint:gosec // at most 0xFF
}
