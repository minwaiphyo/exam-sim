package extraction

import (
	"fmt"
	"strings"
)

const RegionMarker = "\x00examsim-region:"

func (d Document) DraftPages() []string {
	pages := make([]string, len(d.Pages))
	for i, p := range d.Pages {
		var out strings.Builder
		vis := 0
		for _, line := range p.Lines {
			for vis < len(p.Visuals) && p.Visuals[vis].Box.Top < line.Box.Top {
				fmt.Fprintf(&out, "%s%d:%d\n", RegionMarker, p.Number, vis)
				vis++
			}
			if inVisual(line.Box, p.Visuals) {
				continue
			}
			for j, t := range line.Tokens {
				if j > 0 {
					out.WriteByte(' ')
				}
				out.WriteString(strings.ReplaceAll(ligatures.Replace(t.Text), "\x00", ""))
			}
			out.WriteByte('\n')
		}
		for ; vis < len(p.Visuals); vis++ {
			fmt.Fprintf(&out, "%s%d:%d\n", RegionMarker, p.Number, vis)
		}
		pages[i] = cleanPageBreaks(out.String())
	}
	return pages
}
