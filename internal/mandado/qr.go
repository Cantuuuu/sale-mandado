package mandado

import (
	"strings"

	"rsc.io/qr"
)

// qrRows draws the QR as rows of 1 (black) and 0, so the panel paints it with the data it already fetched.
func qrRows(link string) ([]string, error) {
	code, err := qr.Encode(link, qr.L)
	if err != nil {
		return nil, err
	}
	rows := make([]string, code.Size)
	for y := range code.Size {
		var row strings.Builder
		for x := range code.Size {
			if code.Black(x, y) {
				row.WriteByte('1')
			} else {
				row.WriteByte('0')
			}
		}
		rows[y] = row.String()
	}
	return rows, nil
}
