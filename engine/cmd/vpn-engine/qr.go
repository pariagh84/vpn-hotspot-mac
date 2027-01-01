package main

import (
	"fmt"
	"strings"

	"github.com/skip2/go-qrcode"
)

// QR is a code to scan, as an SVG path on a grid of Size by Size.
type QR struct {
	Size int    `json:"size"`
	Path string `json:"path"`
}

func drawQR(text string) *QR {
	q, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return nil // too long for a code
	}
	q.DisableBorder = true
	bits := q.Bitmap()
	var p strings.Builder
	for y, row := range bits {
		for x := 0; x < len(row); x++ {
			if !row[x] {
				continue
			}
			from := x
			for x < len(row) && row[x] {
				x++
			}
			fmt.Fprintf(&p, "M%d %dh%dv1h-%dz", from, y, x-from, x-from)
		}
	}
	return &QR{len(bits), p.String()}
}
