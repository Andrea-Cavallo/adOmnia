package nativeicon

import "testing"

func TestPaletteColorValidationCov(t *testing.T) {
	valid, err := paletteColor("#F3C600")
	if err != nil || valid.R != 0xF3 || valid.G != 0xC6 || valid.B != 0 || valid.A != 255 {
		t.Fatalf("valid color = %+v err=%v", valid, err)
	}
	for _, bad := range []string{"", "#FFF", "F3C600", "#F3C60G", "#FF11", "#1234567"} {
		if _, err := paletteColor(bad); err == nil {
			t.Errorf("paletteColor(%q) should fail", bad)
		}
	}
	for _, mode := range []string{"", "sepia", "DARK"} {
		if _, err := palettePNG(mode, "#F3C600", 16); err == nil {
			t.Errorf("palettePNG mode %q should fail", mode)
		}
	}
	// Sizes larger than the source artwork exercise area sampling upsampling.
	for _, size := range []int{1, 16, 32, 48} {
		data, err := palettePNG("light", "#112233", size)
		if err != nil || len(data) == 0 {
			t.Errorf("palettePNG size %d: err=%v len=%d", size, err, len(data))
		}
	}
}
