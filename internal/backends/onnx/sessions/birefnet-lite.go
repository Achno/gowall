package sessions

import (
	"fmt"
	"image"
	"net/http"
	"slices"

	"github.com/Achno/gowall/internal/backends/onnx"
	"github.com/Achno/gowall/utils"
	ort "github.com/yalue/onnxruntime_go"
)

// ONNX exports of https://huggingface.co/ZhengPeng7/BiRefNet_lite.
const biRefNetLiteRelease = "https://github.com/Achno/birefnet-lite-onnx/releases/download/v1/"

type BiRefNetLite struct {
	name   string
	size   int
	file   string
	sha256 string
}

var (
	BiRefNetLite384 = &BiRefNetLite{
		name:   "birefnet-lite",
		size:   384,
		file:   "birefnet-lite-384.onnx",
		sha256: "ce5dd7c713f4573b0a7a6ea7abb8aca6728eb585b5fe0f38a6f3ae0eee44f2ba",
	}
	BiRefNetLite1024 = &BiRefNetLite{
		name:   "birefnet-lite-1024",
		size:   1024,
		file:   "birefnet-lite-1024-fp16.onnx",
		sha256: "945ef7bcca23823f823ca00a22c1c08fedd9391bff8620658dfe292dfcea0a22",
	}
)

func (m *BiRefNetLite) Name() string {
	return m.name
}

func (m *BiRefNetLite) DownloadURL() string {
	return biRefNetLiteRelease + m.file
}

func (m *BiRefNetLite) SHA256() string {
	return m.sha256
}

func (m *BiRefNetLite) Download(opts onnx.DownloadOptions) error {
	return utils.DownloadUrl(http.DefaultClient, m.DownloadURL(), opts.DestPath)
}

func (m *BiRefNetLite) TensorNames() (inputs, outputs []string) {
	return []string{"image"}, []string{"alpha"}
}

func (m *BiRefNetLite) Normalize(img image.Image) ([]ort.Value, error) {
	params := ImageNetParams
	params.Size = m.size
	return NormalizeImage(img, params)
}

func (m *BiRefNetLite) Predict(img image.Image, outputs []ort.Value) ([]image.Image, error) {
	alpha, shape, err := ExtractTensorData(outputs)
	if err != nil {
		return nil, err
	}
	size := int64(m.size)
	if !slices.Equal(shape, ort.Shape{1, 1, size, size}) {
		return nil, fmt.Errorf("unexpected BiRefNet Lite alpha shape %v", shape)
	}
	for _, value := range alpha {
		// FP16 inference can produce NaN even when the session succeeds.
		if !(value >= 0 && value <= 1) {
			return nil, fmt.Errorf("invalid alpha value %v from %s", value, m.name)
		}
	}

	// The export already applies sigmoid. Preserve its absolute opacity values.
	mask := CreateGrayscaleMask(alpha, size, size)
	return []image.Image{ResizeMask(mask, img)}, nil
}
