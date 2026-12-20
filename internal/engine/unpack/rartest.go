package unpack

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"time"
)

// WriteStoredRAR writes a RAR 4.x archive with the given files stored without compression.
// It exists for tests (no rar binary is needed); arrgo never creates archives otherwise.
func WriteStoredRAR(path string, files map[string][]byte) error {
	var b bytes.Buffer
	b.Write([]byte{0x52, 0x61, 0x72, 0x21, 0x1a, 0x07, 0x00}) // marker
	header := func(body []byte) {
		crc := crc32.ChecksumIEEE(body)
		binary.Write(&b, binary.LittleEndian, uint16(crc&0xffff))
		b.Write(body)
	}
	// Main archive header: type 0x73, flags 0, size 13, reserved 6 bytes.
	main := new(bytes.Buffer)
	main.WriteByte(0x73)
	binary.Write(main, binary.LittleEndian, uint16(0))
	binary.Write(main, binary.LittleEndian, uint16(13))
	main.Write(make([]byte, 6))
	header(main.Bytes())
	dosTime := dosDateTime(time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC))
	for name, data := range files {
		h := new(bytes.Buffer)
		h.WriteByte(0x74)                                    // file header
		binary.Write(h, binary.LittleEndian, uint16(0x8000)) // LONG_BLOCK: data follows
		binary.Write(h, binary.LittleEndian, uint16(32+len(name)))
		binary.Write(h, binary.LittleEndian, uint32(len(data))) // packed size
		binary.Write(h, binary.LittleEndian, uint32(len(data))) // unpacked size
		h.WriteByte(3)                                          // host OS: unix
		binary.Write(h, binary.LittleEndian, crc32.ChecksumIEEE(data))
		binary.Write(h, binary.LittleEndian, dosTime)
		h.WriteByte(29)   // version needed: 2.9
		h.WriteByte(0x30) // method: store
		binary.Write(h, binary.LittleEndian, uint16(len(name)))
		binary.Write(h, binary.LittleEndian, uint32(0o100644)) // unix mode
		h.WriteString(name)
		header(h.Bytes())
		b.Write(data)
	}
	end := new(bytes.Buffer)
	end.WriteByte(0x7b)
	binary.Write(end, binary.LittleEndian, uint16(0x4000))
	binary.Write(end, binary.LittleEndian, uint16(7))
	header(end.Bytes())
	return os.WriteFile(path, b.Bytes(), 0o644)
}

func dosDateTime(t time.Time) uint32 {
	date := uint32(t.Year()-1980)<<9 | uint32(t.Month())<<5 | uint32(t.Day())
	tm := uint32(t.Hour())<<11 | uint32(t.Minute())<<5 | uint32(t.Second()/2)
	return date<<16 | tm
}
