package image

import (
	"context"
	"fmt"

	"github.com/Achno/gowall/internal/backends/video"
	imageio "github.com/Achno/gowall/internal/image_io"
)

func processVideo(ctx context.Context, processor ImageProcessor, op imageio.ImageIO, theme string) error {
	themeConv, ok := processor.(*ThemeConverter)
	if !ok {
		return fmt.Errorf("MP4 requires convert --theme or --mode mono")
	}
	input, output := op.ImageInput.String(), op.ImageOutput.String()
	if input == output {
		return fmt.Errorf("choose a different --output to avoid overwriting the input video")
	}

	themeConv.once.Do(func() {
		themeConv.clut, themeConv.err = themeConv.buildCLUT(theme)
	})
	if themeConv.err != nil {
		return themeConv.err
	}
	return video.Recolor(ctx, input, output, themeConv.clut)
}
