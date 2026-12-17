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

const biRefNetLiteSize = 384

// BiRefNetLite uses the 384×384 ONNX export of https://huggingface.co/ZhengPeng7/BiRefNet_lite.
type BiRefNetLite struct{}

func (m *BiRefNetLite) Name() string {
	return "birefnet-lite"
}

func (m *BiRefNetLite) DownloadURL() string {
	return "https://github.com/Achno/birefnet-lite-onnx/releases/download/v1/birefnet-lite-384.onnx"
}

func (m *BiRefNetLite) SHA256() string {
	return "ce5dd7c713f4573b0a7a6ea7abb8aca6728eb585b5fe0f38a6f3ae0eee44f2ba"
}

func (m *BiRefNetLite) Download(opts onnx.DownloadOptions) error {
	return utils.DownloadUrl(http.DefaultClient, m.DownloadURL(), opts.DestPath)
}

func (m *BiRefNetLite) TensorNames() (inputs, outputs []string) {
	return []string{"image"}, []string{"alpha"}
}

func (m *BiRefNetLite) Normalize(img image.Image) ([]ort.Value, error) {
	params := ImageNetParams
	params.Size = biRefNetLiteSize
	return NormalizeImage(img, params)
}

func (m *BiRefNetLite) Predict(img image.Image, outputs []ort.Value) ([]image.Image, error) {
	alpha, shape, err := ExtractTensorData(outputs)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(shape, ort.Shape{1, 1, biRefNetLiteSize, biRefNetLiteSize}) {
		return nil, fmt.Errorf("unexpected BiRefNet Lite alpha shape %v", shape)
	}
	for _, value := range alpha {
		if !(value >= 0 && value <= 1) {
			return nil, fmt.Errorf("invalid alpha value %v from %s", value, m.Name())
		}
	}

	// The export already applies sigmoid. Preserve its absolute opacity values.
	mask := CreateGrayscaleMask(alpha, biRefNetLiteSize, biRefNetLiteSize)
	return []image.Image{ResizeMask(mask, img)}, nil
}
