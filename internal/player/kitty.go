package player

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

const kittyPlaceholder = '\U0010EEEE'

// Official Kitty rowcolumn-diacritics.txt (first 128 combining marks).
var rowDiacritics = []rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1,
	0x05A8, 0x05A9, 0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611,
	0x0612, 0x0613, 0x0614, 0x0615, 0x0616, 0x0617, 0x0657, 0x0658,
	0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6, 0x06D7, 0x06D8,
	0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2,
	0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733,
	0x0735, 0x0736, 0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743,
	0x0745, 0x0747, 0x0749, 0x074A, 0x07EB, 0x07EC, 0x07ED, 0x07EE,
	0x07EF, 0x07F0, 0x07F1, 0x07F3, 0x0816, 0x0817, 0x0818, 0x0819,
	0x081B, 0x081C, 0x081D, 0x081E, 0x081F, 0x0820, 0x0821, 0x0822,
	0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A, 0x082B, 0x082C,
}

func supportsKittyGraphics(coverMode int) bool {
	if env := strings.ToLower(strings.TrimSpace(os.Getenv("VIBE_COVER_MODE"))); env != "" {
		switch env {
		case "kitty":
			return true
		case "blocks":
			return false
		}
	}
	switch coverMode {
	case 1:
		return true
	case 2:
		return false
	}
	if os.Getenv("TMUX") != "" {
		return false
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	term := strings.ToLower(os.Getenv("TERM"))
	if strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") {
		return true
	}
	prog := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	return prog == "wezterm" || prog == "ghostty" || prog == "kitty"
}

func kittyDeleteSeq(id uint32) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("\033_Ga=d,d=I,i=%d,q=2\033\\", id)
}

func kittyTransmitSeq(id uint32, pngData []byte, cols, rows int) string {
	if id == 0 || len(pngData) == 0 || cols <= 0 || rows <= 0 {
		return ""
	}
	enc := base64.StdEncoding.EncodeToString(pngData)
	const chunkSize = 4096
	var b strings.Builder
	for i := 0; i < len(enc); i += chunkSize {
		end := min(len(enc), i+chunkSize)
		more := 0
		if end < len(enc) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\033_Ga=T,f=100,i=%d,c=%d,r=%d,U=1,q=2,m=%d;%s\033\\", id, cols, rows, more, enc[i:end])
		} else {
			fmt.Fprintf(&b, "\033_Gm=%d;%s\033\\", more, enc[i:end])
		}
	}
	return b.String()
}

func kittyPlaceholderLines(id uint32, bg string, w, h, boxW, boxH int) []string {
	lines := make([]string, max(0, h))
	if id == 0 || w <= 0 || h <= 0 || boxW <= 0 || boxH <= 0 {
		return lines
	}
	boxH = min(boxH, len(rowDiacritics))
	padL := max(0, (w-boxW)/2)
	padT := max(0, (h-boxH)/2)
	fgID := fmt.Sprintf("\033[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
	tail := strings.Repeat(string(kittyPlaceholder), max(0, boxW-1))
	for y := 0; y < boxH; y++ {
		var b strings.Builder
		if padL > 0 {
			b.WriteString(bg)
			b.WriteString(strings.Repeat(" ", padL))
		}
		b.WriteString(fgID)
		b.WriteRune(kittyPlaceholder)
		b.WriteRune(rowDiacritics[y])
		b.WriteString(tail)
		b.WriteString("\033[39m")
		b.WriteString(bg)
		lines[padT+y] = b.String()
	}
	return lines
}
