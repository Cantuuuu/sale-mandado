package mandado

import "rsc.io/qr"

func encodeQR(link string) ([]byte, error) {
	code, err := qr.Encode(link, qr.L)
	if err != nil {
		return nil, err
	}
	return code.PNG(), nil
}
