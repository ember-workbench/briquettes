package dashboard

import (
	"encoding/xml"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCanonicalArtworkIsSelfContained(t *testing.T) {
	source, err := assets.ReadFile("static/favicon.svg")
	require.NoError(t, err)
	decoder := xml.NewDecoder(strings.NewReader(string(source)))
	elements := map[string]bool{"svg": true, "title": true, "rect": true, "circle": true}
	attributes := map[string]bool{"xmlns": true, "viewBox": true, "width": true, "height": true, "fill": true, "cx": true, "cy": true, "r": true}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		switch node := token.(type) {
		case xml.StartElement:
			require.True(t, elements[node.Name.Local], "unexpected SVG element: %s", node.Name.Local)
			for _, attr := range node.Attr {
				require.True(t, attributes[attr.Name.Local], "unexpected SVG attribute: %s", attr.Name.Local)
				require.NotContains(t, attr.Value, "url(")
			}
		case xml.Directive, xml.ProcInst:
			t.Fatal("SVG must not load external resources")
		}
	}
}

func TestMaskableCropPreviewsRetainMoon(t *testing.T) {
	originalFile, err := os.Open("static/icons/maskable-512.png")
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(originalFile.Close) // Best-effort cleanup.
	original, err := png.Decode(originalFile)
	require.NoError(t, err)
	for _, name := range []string{"preview-circle.png", "preview-rounded-square.png"} {
		t.Run(name, func(t *testing.T) {
			file, err := os.Open("artwork/" + name)
			require.NoError(t, err)
			defer func(close func() error) { _ = close() }(file.Close) // Best-effort cleanup.
			preview, err := png.Decode(file)
			require.NoError(t, err)
			require.Equal(t, original.Bounds(), preview.Bounds())
			moonPixels := 0
			for y := 0; y < 512; y++ {
				for x := 0; x < 512; x++ {
					r, g, b, _ := original.At(x, y).RGBA()
					if r == 0x0d0d && g == 0x1010 && b == 0x1616 {
						continue
					}
					moonPixels++
					pr, pg, pb, pa := preview.At(x, y).RGBA()
					require.Equal(t, [4]uint32{r, g, b, 65535}, [4]uint32{pr, pg, pb, pa}, "moon pixel must survive crop at %d,%d", x, y)
				}
			}
			require.Greater(t, moonPixels, 10000, "preview must contain recognizable artwork")
		})
	}
}
