package skill

import (
	"bytes"
	"encoding/binary"
)

// appendedDataOffset returns the offset at which data appended to a
// well-formed image or ZIP container begins, or -1 when the container ends
// where its format says it ends (or the format is not understood). Trailing
// padding made only of NUL bytes or whitespace is not reported.
func appendedDataOffset(name string, data []byte) int {
	var end int
	switch name {
	case "PNG image":
		end = pngEnd(data)
	case "JPEG image":
		end = jpegEnd(data)
	case "GIF image":
		end = gifEnd(data)
	case "ZIP archive":
		end = zipEnd(data)
	default:
		return -1
	}
	if end < 0 || end >= len(data) {
		return -1
	}
	if len(bytes.Trim(data[end:], "\x00 \t\r\n")) == 0 {
		return -1
	}
	return end
}

// pngEnd walks PNG chunks up to and including IEND.
func pngEnd(data []byte) int {
	const sigLen = 8
	off := sigLen
	for off+12 <= len(data) {
		n := int(binary.BigEndian.Uint32(data[off : off+4]))
		if n > len(data) {
			return -1
		}
		typ := string(data[off+4 : off+8])
		next := off + 12 + n
		if next > len(data) {
			return -1
		}
		if typ == "IEND" {
			return next
		}
		off = next
	}
	return -1
}

// jpegEnd returns the offset after the last End-Of-Image marker. Embedded
// thumbnails also contain EOI markers, so the last one is used.
func jpegEnd(data []byte) int {
	i := bytes.LastIndex(data, []byte{0xFF, 0xD9})
	if i < 0 {
		return -1
	}
	return i + 2
}

// gifEnd walks GIF blocks up to the trailer (0x3B).
func gifEnd(data []byte) int {
	if len(data) < 13 {
		return -1
	}
	off := 13
	if data[10]&0x80 != 0 { // global color table
		off += 3 << (int(data[10]&0x07) + 1)
	}
	skipSubBlocks := func(o int) int {
		for o < len(data) {
			n := int(data[o])
			o++
			if n == 0 {
				return o
			}
			o += n
		}
		return -1
	}
	for off < len(data) {
		switch data[off] {
		case 0x3B:
			return off + 1
		case 0x21: // extension: label + sub-blocks
			if off+2 > len(data) {
				return -1
			}
			off = skipSubBlocks(off + 2)
		case 0x2C: // image descriptor
			if off+10 > len(data) {
				return -1
			}
			flags := data[off+9]
			off += 10
			if flags&0x80 != 0 {
				off += 3 << (int(flags&0x07) + 1)
			}
			off = skipSubBlocks(off + 1) // LZW minimum code size, then data
		default:
			return -1
		}
		if off < 0 {
			return -1
		}
	}
	return -1
}

// zipEnd returns the offset after the end-of-central-directory record
// (including its comment).
func zipEnd(data []byte) int {
	i := bytes.LastIndex(data, []byte("PK\x05\x06"))
	if i < 0 || i+22 > len(data) {
		return -1
	}
	commentLen := int(binary.LittleEndian.Uint16(data[i+20 : i+22]))
	end := i + 22 + commentLen
	if end > len(data) {
		return -1
	}
	return end
}
