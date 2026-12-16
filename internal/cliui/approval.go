package cliui

// ApprovalSignal uses MBSW colors only for the marker. The glyph and the
// accompanying sentence keep their meaning in monochrome terminals.
func (t Terminal) ApprovalSignal(kind string) string {
	glyph, dark, light := "i", uint32(0xa59dfb), uint32(0x8075fa)
	switch kind {
	case "next":
		glyph = "›"
	case "prompt":
		glyph = "?"
	case "waiting":
		glyph = "…"
	case "warning":
		glyph, dark, light = "!", 0xffb900, 0xffb900
	case "destructive":
		glyph, dark, light = "!", 0xff6467, 0xfb2c36
	case "failed":
		glyph, dark, light = "✗", 0xff6467, 0xfb2c36
	case "done":
		glyph, dark, light = "✓", 0x7bf1a8, 0x00a63e
	case "cancelled":
		glyph, dark, light = "–", 0xcad5e2, 0x62748e
	}
	if t.Background == "light" {
		dark = light
	}
	return t.wrap("1;38;"+t.rgb(dark), glyph)
}
