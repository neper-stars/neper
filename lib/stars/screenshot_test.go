package stars

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testXWD returns a picture of 2 lines of 2 pixels, with some padding.
func testXWD(bitsPerPixel int, masks [3]uint32, pixels [4]uint32) []byte {
	const headerSize, colors, lineSize = 160, 1, 12
	var h [xwdFields]uint32
	h[xwdHeaderSize], h[xwdFileVersion], h[xwdColors] = headerSize, xwdVersion, colors
	h[xwdWidth], h[xwdHeight], h[xwdBytesPerLine] = 2, 2, lineSize
	h[xwdBitsPerPixel] = uint32(bitsPerPixel) //nolint:gosec // 16 or 32
	h[xwdRedMask], h[xwdGreenMask], h[xwdBlueMask] = masks[0], masks[1], masks[2]

	out := make([]byte, headerSize+colors*xwdColorSize+2*lineSize)
	for i, v := range h {
		binary.BigEndian.PutUint32(out[4*i:], v)
	}
	for i, p := range pixels {
		at := out[headerSize+colors*xwdColorSize+i/2*lineSize+i%2*bitsPerPixel/8:]
		if bitsPerPixel == 16 {
			binary.LittleEndian.PutUint16(at, uint16(p)) //nolint:gosec // 16 bits colors
		} else {
			binary.LittleEndian.PutUint32(at, p)
		}
	}
	return out
}

func TestXWDToPNG(t *testing.T) {
	for name, xwd := range map[string][]byte{
		"16 bits": testXWD(16, [3]uint32{0xF800, 0x07E0, 0x001F}, [4]uint32{0xF800, 0x07E0, 0x001F, 0xFFFF}),
		"32 bits": testXWD(32, [3]uint32{0xFF0000, 0xFF00, 0xFF}, [4]uint32{0xFF0000, 0xFF00, 0xFF, 0xFFFFFF}),
	} {
		t.Run(name, func(t *testing.T) {
			content, err := xwdToPNG(xwd)
			require.NoError(t, err)
			img, err := png.Decode(bytes.NewReader(content))
			require.NoError(t, err)
			require.Equal(t, 2, img.Bounds().Dx())
			require.Equal(t, 2, img.Bounds().Dy())
			for i, expected := range []color.RGBA{{0xFF, 0, 0, 0xFF}, {0, 0xFF, 0, 0xFF}, {0, 0, 0xFF, 0xFF}, {0xFF, 0xFF, 0xFF, 0xFF}} {
				assert.Equal(t, expected, color.RGBAModel.Convert(img.At(i%2, i/2)), "pixel %d", i)
			}

			_, err = xwdToPNG(xwd[:len(xwd)-1])
			assert.Error(t, err, "truncated file")
		})
	}
	_, err := xwdToPNG(nil)
	assert.Error(t, err)
}
