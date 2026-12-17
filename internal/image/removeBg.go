package image

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"

	bgremoval "github.com/Achno/gowall/internal/backends/bgRemoval"
	"github.com/Achno/gowall/internal/backends/onnx"
	"github.com/Achno/gowall/internal/backends/onnx/sessions"
	types "github.com/Achno/gowall/internal/types"
)

// BackgroundProcessor implements the ImageProcessor interface.
type BackgroundProcessor struct {
	strategy      bgremoval.BgRemovalStrategy
	backgroundClr color.Color
}

func NewBackgroundProcessor(strategy bgremoval.BgRemovalStrategy, backgroundClr color.Color) *BackgroundProcessor {
	return &BackgroundProcessor{
		strategy:      strategy,
		backgroundClr: backgroundClr,
	}
}

func (p *BackgroundProcessor) Process(img image.Image, theme string, format string) (image.Image, types.ImageMetadata, error) {
	if p.strategy == nil {
		p.strategy = bgremoval.NewKMeansStrategy(bgremoval.DefaultKMeansOptions())
	}

	newImg, err := p.strategy.Remove(img)
	if err != nil {
		return nil, types.ImageMetadata{}, fmt.Errorf("while removing background: %w", err)
	}

	if p.backgroundClr != nil {
		bounds := newImg.Bounds()
		dst := image.NewNRGBA(bounds)
		draw.Draw(dst, bounds, &image.Uniform{C: p.backgroundClr}, image.Point{}, draw.Src)
		draw.Draw(dst, bounds, newImg, bounds.Min, draw.Over)
		newImg = dst
	}

	return newImg, types.ImageMetadata{}, nil
}

var bgModels = []onnx.Model{
	&sessions.U2Net{},
	sessions.BiRefNetLite384,
	sessions.BiRefNetLite1024,
	&sessions.BriaRmBg{},
}

func GetBgStrategyNames() []string {
	strategies := []string{"kmeans"}
	for _, model := range bgModels {
		strategies = append(strategies, model.Name())
	}

	slices.Sort(strategies)

	return strategies
}

func IsValidBgStrategy(name string) bool {
	return slices.Contains(GetBgStrategyNames(), name)
}

func GetBgStrategy(method string, device onnx.Device, kmeans bgremoval.KMeansOptions) (bgremoval.BgRemovalStrategy, func() error, error) {
	if method == "kmeans" {
		return bgremoval.NewKMeansStrategy(kmeans), nil, nil
	}

	for _, model := range bgModels {
		if model.Name() != method {
			continue
		}
		strategy, err := bgremoval.NewONNXStrategy(model, device)
		if err != nil {
			return nil, nil, fmt.Errorf("initializing %s: %w", method, err)
		}
		return strategy, strategy.Close, nil
	}
	return nil, nil, fmt.Errorf("invalid background removal method %q", method)
}
