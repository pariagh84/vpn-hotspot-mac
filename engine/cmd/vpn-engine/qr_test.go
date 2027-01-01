package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/skip2/go-qrcode"
)

// The path must paint the same squares as the code.
func TestQR(t *testing.T) {
	const text = "ss://Y2hhY2hhMjA@172.20.10.2:8388#Mac"
	got := drawQR(text)
	q, _ := qrcode.New(text, qrcode.Medium)
	q.DisableBorder = true
	want := q.Bitmap()
	painted := make([][]bool, got.Size)
	for i := range painted {
		painted[i] = make([]bool, got.Size)
	}
	for _, part := range strings.Split(strings.Trim(got.Path, "Mz"), "zM") {
		var x, y, w, back int
		if _, err := fmt.Sscanf(part, "%d %dh%dv1h-%d", &x, &y, &w, &back); err != nil || w != back {
			t.Fatal(part, err)
		}
		for i := x; i < x+w; i++ {
			painted[y][i] = true
		}
	}
	if fmt.Sprint(want) != fmt.Sprint(painted) {
		t.Fatal("the path differs from the code")
	}
	if drawQR(strings.Repeat("x", 5000)) != nil {
		t.Fatal("a text that does not fit must give no code")
	}
}
