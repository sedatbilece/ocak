package tools

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"unicode/utf16"
)

// Windows tools often write UTF-16 (Windows PowerShell 5.1's > and >>) or
// UTF-8 with a byte order mark. The file tools decode those so they are not
// mistaken for binary files, and write files back in their own encoding.

type textEncoding int

const (
	encUTF8 textEncoding = iota
	encUTF8BOM
	encUTF16LE
	encUTF16BE
)

var (
	bomUTF8    = []byte{0xEF, 0xBB, 0xBF}
	bomUTF16LE = []byte{0xFF, 0xFE}
	bomUTF16BE = []byte{0xFE, 0xFF}
)

// decodeText returns the text of a file's bytes and the encoding it used.
// A byte order mark is removed from the text.
func decodeText(b []byte) (string, textEncoding) {
	switch {
	case bytes.HasPrefix(b, bomUTF8):
		return string(b[3:]), encUTF8BOM
	case bytes.HasPrefix(b, bomUTF16LE):
		return decodeUTF16(b[2:], binary.LittleEndian), encUTF16LE
	case bytes.HasPrefix(b, bomUTF16BE):
		return decodeUTF16(b[2:], binary.BigEndian), encUTF16BE
	}
	if enc, ok := sniffUTF16(b); ok {
		if enc == encUTF16LE {
			return decodeUTF16(b, binary.LittleEndian), enc
		}
		return decodeUTF16(b, binary.BigEndian), enc
	}
	return string(b), encUTF8
}

// sniffUTF16 recognizes UTF-16 without a byte order mark: mostly-ASCII text
// has a zero in every other byte.
func sniffUTF16(b []byte) (textEncoding, bool) {
	n := len(b)
	if n < 4 || n%2 != 0 {
		return 0, false
	}
	if n > 4000 {
		n = 4000
	}
	evenZero, oddZero := 0, 0
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			if i%2 == 0 {
				evenZero++
			} else {
				oddZero++
			}
		}
	}
	half := n / 2
	switch {
	case oddZero*10 >= half*7 && evenZero*20 < half:
		return encUTF16LE, true
	case evenZero*10 >= half*7 && oddZero*20 < half:
		return encUTF16BE, true
	}
	return 0, false
}

func decodeUTF16(b []byte, order binary.ByteOrder) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// encodeText encodes text in the given encoding, with its byte order mark.
func encodeText(s string, enc textEncoding) []byte {
	switch enc {
	case encUTF8BOM:
		return append(append([]byte(nil), bomUTF8...), s...)
	case encUTF16LE, encUTF16BE:
		var order binary.AppendByteOrder = binary.LittleEndian
		out := append([]byte(nil), bomUTF16LE...)
		if enc == encUTF16BE {
			order, out = binary.BigEndian, append([]byte(nil), bomUTF16BE...)
		}
		for _, v := range utf16.Encode([]rune(s)) {
			out = order.AppendUint16(out, v)
		}
		return out
	}
	return []byte(s)
}

// readText reads a text file. ok is false for binary files.
func readText(p string) (text string, enc textEncoding, ok bool, err error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return "", 0, false, err
	}
	text, enc = decodeText(data)
	return text, enc, !strings.ContainsRune(text, 0), nil
}
