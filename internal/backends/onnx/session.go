package onnx

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

type Device string

const (
	CPU  Device = "cpu"
	CUDA Device = "cuda"
)

type Session struct {
	model       Model
	device      Device
	outputCount int
	session     *ort.DynamicAdvancedSession
	cudaMu      sync.Mutex
}

func NewSession(model Model, device Device) (*Session, error) {
	switch device {
	case CPU:
		return NewSessionCpu(model)
	case CUDA:
		return NewSessionCuda(model)
	default:
		return nil, fmt.Errorf("unsupported ONNX device %q", device)
	}
}

func NewSessionCpu(model Model) (*Session, error) {
	if err := initRuntime(model, ensureRuntimeAvailable); err != nil {
		return nil, err
	}

	session, err := loadModel(model, CPU, nil)
	if err != nil {
		ort.DestroyEnvironment()
	}
	return session, err
}

func NewSessionCuda(model Model) (session *Session, err error) {
	if err := initRuntime(model, ensureCUDARuntimeAvailable); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			ort.DestroyEnvironment()
		}
	}()

	options, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("create ONNX session options: %w", err)
	}
	defer options.Destroy()

	// Inference errors are returned to the CLI. Avoid printing them twice.
	if err := options.SetLogSeverityLevel(ort.LoggingLevelFatal); err != nil {
		return nil, fmt.Errorf("set ONNX log level: %w", err)
	}
	cuda, err := ort.NewCUDAProviderOptions()
	if err != nil {
		return nil, fmt.Errorf("create CUDA provider options: %w", err)
	}
	defer cuda.Destroy()

	// BRIA uses some CPU operators even when CUDA handles inference.
	if err := options.AppendExecutionProviderCUDA(cuda); err != nil {
		return nil, fmt.Errorf("enable CUDA provider (check CUDA 13 and cuDNN 9 or use --device cpu): %w", err)
	}

	session, err = loadModel(model, CUDA, options)
	if err != nil && strings.Contains(err.Error(), "no CUDA-capable device") {
		return nil, fmt.Errorf("no CUDA-capable GPU detected, check the NVIDIA driver or use --device cpu")
	}
	return session, err
}

func initRuntime(model Model, ensureRuntime func() (string, error)) error {
	if model == nil {
		return fmt.Errorf("model is required")
	}
	path, err := ensureRuntime()
	if err != nil {
		return err
	}
	ort.SetSharedLibraryPath(path)
	if err := ort.InitializeEnvironment(); err != nil {
		return fmt.Errorf("initialize onnxruntime: %w", err)
	}
	return nil
}

func loadModel(model Model, device Device, options *ort.SessionOptions) (*Session, error) {
	modelPath, err := ensureModelAvailable(model)
	if err != nil {
		return nil, err
	}

	inputNames, outputNames := model.TensorNames()
	if len(inputNames) == 0 {
		return nil, fmt.Errorf("model %q has no inputs", model.Name())
	}
	if len(outputNames) == 0 {
		return nil, fmt.Errorf("model %q has no outputs", model.Name())
	}

	dynamicSession, err := ort.NewDynamicAdvancedSession(modelPath, inputNames, outputNames, options)
	if err != nil {
		return nil, fmt.Errorf("create ONNX session on %s: %w", device, err)
	}

	return &Session{
		model:       model,
		device:      device,
		outputCount: len(outputNames),
		session:     dynamicSession,
	}, nil
}

func (s *Session) Close() error {
	if s == nil || s.session == nil {
		return nil
	}

	err := s.session.Destroy()
	s.session = nil
	return errors.Join(err, ort.DestroyEnvironment())
}

func (s *Session) Predict(img image.Image) ([]image.Image, error) {
	if s == nil || s.session == nil || s.model == nil {
		return nil, fmt.Errorf("session is not initialized")
	}

	inputs, err := s.model.Normalize(img)
	if err != nil {
		return nil, fmt.Errorf("normalize image: %w", err)
	}
	defer destroyValues(inputs)

	outputs := make([]ort.Value, s.outputCount)
	if err := s.Run(inputs, outputs); err != nil {
		destroyValues(outputs)
		return nil, fmt.Errorf("run session: %w", err)
	}
	defer destroyValues(outputs)

	masks, err := s.model.Predict(img, outputs)
	if err != nil {
		return nil, fmt.Errorf("decode outputs: %w", err)
	}

	return masks, nil
}

func (s *Session) Run(inputs, outputs []ort.Value) error {
	if s == nil || s.session == nil {
		return fmt.Errorf("session is not initialized")
	}

	// Serialize CUDA inference while batch workers prepare and decode other images.
	if s.device == CUDA {
		s.cudaMu.Lock()
		defer s.cudaMu.Unlock()
	}

	err := s.session.Run(inputs, outputs)
	if err != nil && s.device == CUDA {
		if strings.Contains(err.Error(), "Failed to allocate memory") || strings.Contains(err.Error(), "out of memory") {
			return fmt.Errorf("not enough memory to run %s on CUDA, free GPU memory or use --device cpu", s.model.Name())
		}
	}
	return err
}
