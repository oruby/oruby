package vips

import "testing"

// TestDecodeBadPNGCRC: a PNG with a wrong chunk CRC loads, as libvips loads
// it without fail_on (the Rails test application's image_processing_test.rb fixture).
func TestDecodeBadPNGCRC(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15c4\x00\x00\x00\nIDATx\x9cc\x00\x01\x00\x00\x05\x00\x01\r\n-\xb4\x00\x00\x00\x00IEND\xaeB`\x82")
	img, err := decodeGoImage(png, "x.png")
	if err != nil {
		t.Fatal(err)
	}
	if b := img.img.Bounds(); b.Dx() != 1 || b.Dy() != 1 {
		t.Fatalf("bounds %v", b)
	}
	if _, err := decodeGoImage(png[:20], "x.png"); err == nil {
		t.Fatal("truncated PNG decoded")
	}
}
