package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"strings"

	"github.com/makiuchi-d/gozxing/qrcode/decoder"
	"github.com/makiuchi-d/gozxing/qrcode/encoder"
)

// writeQRVectors prints test data for libs/wb_qr: text lengths with the size, mask and squares of
// the code that gozxing draws, one code for every version. The text is the alphabet over and over.
func writeQRVectors(w io.Writer) error {
	fmt.Fprint(w, `/// QR codes drawn by gozxing. Made by `+"`go run . -print qr`"+` in tools/fakeserver. Do not edit.
namespace wb_qr

/// Length of the text, width of the code, mask, and the SHA-256 of its squares, row by row as 0 and 1.
priv const QR_VECTORS: [(u64, u64, u64, str); 40] = [
`)
	for version := 1; version <= 40; version++ {
		v, err := decoder.Version_GetVersionForNumber(version)
		if err != nil {
			return err
		}
		// As much text as fits, less a few bytes that differ from version to version.
		room := v.GetTotalCodewords() - v.GetECBlocksForLevel(decoder.ErrorCorrectionLevel_M).GetTotalECCodewords()
		n := room - 3 - version%3
		code, err := encoder.Encoder_encode(alphabet(n), decoder.ErrorCorrectionLevel_M, nil)
		if err != nil {
			return err
		}
		squares := code.GetMatrix()
		if squares.GetWidth() != 17+4*version {
			return fmt.Errorf("%d bytes: version %v, not %d", n, code.GetVersion(), version)
		}
		var text strings.Builder
		for y := range squares.GetHeight() {
			for x := range squares.GetWidth() {
				fmt.Fprint(&text, squares.Get(x, y))
			}
		}
		fmt.Fprintf(w, "    (%d, %d, %d, \"%x\"),\n", n, squares.GetWidth(), code.GetMaskPattern(), sha256.Sum256([]byte(text.String())))
	}
	_, err := fmt.Fprint(w, "]\n")
	return err
}

func alphabet(n int) string {
	return strings.Repeat("abcdefghijklmnopqrstuvwxyz", n/26+1)[:n]
}
