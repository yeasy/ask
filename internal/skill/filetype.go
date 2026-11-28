package skill

import (
	"bytes"
)

// fileKind describes what a file's leading bytes look like.
type fileKind struct {
	name       string
	binary     bool // contains NUL bytes (and is not UTF-16 text)
	utf16      bool // UTF-16 text with a byte-order mark
	executable bool // native executable or bytecode
	media      bool // recognized non-executable binary format (image, font, archive, media)
	archive    bool
}

type magicSig struct {
	name    string
	offset  int
	sig     []byte
	exec    bool
	archive bool
}

var magicSigs = []magicSig{
	{name: "ELF executable", sig: []byte("\x7fELF"), exec: true},
	{name: "Mach-O executable", sig: []byte{0xFE, 0xED, 0xFA, 0xCE}, exec: true},
	{name: "Mach-O executable", sig: []byte{0xFE, 0xED, 0xFA, 0xCF}, exec: true},
	{name: "Mach-O executable", sig: []byte{0xCE, 0xFA, 0xED, 0xFE}, exec: true},
	{name: "Mach-O executable", sig: []byte{0xCF, 0xFA, 0xED, 0xFE}, exec: true},
	{name: "Mach-O universal binary or Java class", sig: []byte{0xCA, 0xFE, 0xBA, 0xBE}, exec: true},
	{name: "WebAssembly module", sig: []byte("\x00asm"), exec: true},
	{name: "PE/Windows executable", sig: []byte("MZ"), exec: true},

	{name: "PNG image", sig: []byte("\x89PNG\r\n\x1a\n")},
	{name: "JPEG image", sig: []byte{0xFF, 0xD8, 0xFF}},
	{name: "GIF image", sig: []byte("GIF8")},
	{name: "ICO image", sig: []byte{0x00, 0x00, 0x01, 0x00}},
	{name: "TIFF image", sig: []byte("II*\x00")},
	{name: "TIFF image", sig: []byte("MM\x00*")},
	{name: "PDF document", sig: []byte("%PDF")},
	{name: "ZIP archive", sig: []byte("PK\x03\x04"), archive: true},
	{name: "ZIP archive", sig: []byte("PK\x05\x06"), archive: true},
	{name: "gzip archive", sig: []byte{0x1F, 0x8B}, archive: true},
	{name: "bzip2 archive", sig: []byte("BZh"), archive: true},
	{name: "xz archive", sig: []byte{0xFD, '7', 'z', 'X', 'Z', 0x00}, archive: true},
	{name: "7z archive", sig: []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}, archive: true},
	{name: "RAR archive", sig: []byte("Rar!"), archive: true},
	{name: "zstd archive", sig: []byte{0x28, 0xB5, 0x2F, 0xFD}, archive: true},
	{name: "tar archive", offset: 257, sig: []byte("ustar"), archive: true},
	{name: "WOFF font", sig: []byte("wOFF")},
	{name: "WOFF2 font", sig: []byte("wOF2")},
	{name: "TrueType font", sig: []byte{0x00, 0x01, 0x00, 0x00}},
	{name: "TrueType font", sig: []byte("true")},
	{name: "OpenType font", sig: []byte("OTTO")},
	{name: "MP3 audio", sig: []byte("ID3")},
	{name: "MP4/QuickTime media", offset: 4, sig: []byte("ftyp")},
	{name: "RIFF media (WAV/AVI/WebP)", sig: []byte("RIFF")},
	{name: "Ogg media", sig: []byte("OggS")},
	{name: "FLAC audio", sig: []byte("fLaC")},
}

func hasSig(head []byte, offset int, sig []byte) bool {
	return len(head) >= offset+len(sig) && bytes.Equal(head[offset:offset+len(sig)], sig)
}

func sniffKind(head []byte) fileKind {
	if hasSig(head, 0, []byte{0xFF, 0xFE}) || hasSig(head, 0, []byte{0xFE, 0xFF}) {
		return fileKind{name: "UTF-16 text", utf16: true}
	}
	k := fileKind{name: "text"}
	if bytes.IndexByte(head, 0) >= 0 {
		k.binary = true
		k.name = "binary data"
	}
	if !k.binary {
		return k
	}
	for _, m := range magicSigs {
		if hasSig(head, m.offset, m.sig) {
			k.name = m.name
			k.executable = m.exec
			k.media = !m.exec
			k.archive = m.archive
			return k
		}
	}
	return k
}

func sigCheck(sigs ...[]byte) func([]byte) bool {
	return func(head []byte) bool {
		for _, s := range sigs {
			if hasSig(head, 0, s) {
				return true
			}
		}
		return false
	}
}

var (
	zipSig  = sigCheck([]byte("PK\x03\x04"), []byte("PK\x05\x06"))
	riffSig = sigCheck([]byte("RIFF"))
	ftypSig = func(h []byte) bool { return hasSig(h, 4, []byte("ftyp")) }
	tarSig  = func(h []byte) bool { return hasSig(h, 257, []byte("ustar")) }
	gzSig   = sigCheck([]byte{0x1F, 0x8B})
)

// extMagic maps extensions to a check that the content matches the type.
var extMagic = map[string]func([]byte) bool{
	".png":   sigCheck([]byte("\x89PNG\r\n\x1a\n")),
	".jpg":   sigCheck([]byte{0xFF, 0xD8, 0xFF}),
	".jpeg":  sigCheck([]byte{0xFF, 0xD8, 0xFF}),
	".gif":   sigCheck([]byte("GIF8")),
	".webp":  riffSig,
	".bmp":   sigCheck([]byte("BM")),
	".ico":   sigCheck([]byte{0x00, 0x00, 0x01, 0x00}, []byte{0x00, 0x00, 0x02, 0x00}),
	".tif":   sigCheck([]byte("II*\x00"), []byte("MM\x00*")),
	".tiff":  sigCheck([]byte("II*\x00"), []byte("MM\x00*")),
	".pdf":   sigCheck([]byte("%PDF")),
	".zip":   zipSig,
	".jar":   zipSig,
	".docx":  zipSig,
	".xlsx":  zipSig,
	".pptx":  zipSig,
	".odt":   zipSig,
	".ods":   zipSig,
	".odp":   zipSig,
	".gz":    gzSig,
	".tgz":   gzSig,
	".bz2":   sigCheck([]byte("BZh")),
	".xz":    sigCheck([]byte{0xFD, '7', 'z', 'X', 'Z', 0x00}),
	".7z":    sigCheck([]byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}),
	".rar":   sigCheck([]byte("Rar!")),
	".zst":   sigCheck([]byte{0x28, 0xB5, 0x2F, 0xFD}),
	".tar":   tarSig,
	".woff":  sigCheck([]byte("wOFF")),
	".woff2": sigCheck([]byte("wOF2")),
	".ttf":   sigCheck([]byte{0x00, 0x01, 0x00, 0x00}, []byte("true")),
	".otf":   sigCheck([]byte("OTTO"), []byte{0x00, 0x01, 0x00, 0x00}),
	".mp3": func(h []byte) bool {
		return hasSig(h, 0, []byte("ID3")) || (len(h) > 1 && h[0] == 0xFF && h[1]&0xE0 == 0xE0)
	},
	".mp4":   ftypSig,
	".m4a":   ftypSig,
	".mov":   ftypSig,
	".wav":   riffSig,
	".avi":   riffSig,
	".ogg":   sigCheck([]byte("OggS")),
	".flac":  sigCheck([]byte("fLaC")),
	".wasm":  sigCheck([]byte("\x00asm")),
	".class": sigCheck([]byte{0xCA, 0xFE, 0xBA, 0xBE}),
	".exe":   sigCheck([]byte("MZ")),
	".dll":   sigCheck([]byte("MZ")),
}

// dataExts are extensions of non-executable data/document types. An
// executable with one of these extensions is disguised.
var dataExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".ico": true,
	".svg": true, ".webp": true, ".tif": true, ".tiff": true,
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".txt": true, ".md": true, ".json": true, ".csv": true, ".yaml": true, ".yml": true,
	".xml": true, ".html": true, ".htm": true, ".css": true, ".toml": true, ".ini": true,
	".ttf": true, ".otf": true, ".woff": true, ".woff2": true,
	".mp3": true, ".mp4": true, ".wav": true, ".avi": true, ".mov": true, ".ogg": true, ".flac": true,
}

// suspiciousExts are compiled/executable file types that cannot be reviewed as source.
var suspiciousExts = map[string]bool{
	".exe": true, ".bin": true, ".dll": true, ".so": true, ".dylib": true,
	".class": true, ".jar": true, ".pyc": true, ".pyo": true,
	".scr": true, ".msi": true, ".elf": true, ".o": true, ".a": true,
}

// archiveExts are archive extensions whose contents are not scanned.
var archiveExts = map[string]bool{
	".zip": true, ".tar": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
	".7z": true, ".rar": true, ".zst": true,
}
