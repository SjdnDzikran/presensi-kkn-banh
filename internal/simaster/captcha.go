package simaster

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"os"

	"github.com/getcharzp/go-ocr/ddddocr"
)

const (
	defaultOnnxLibPath  = "/app/lib/libonnxruntime.so"
	defaultModelPath    = "/app/ddddocr_weights/common.onnx"
	defaultDictPath     = "/app/ddddocr_weights/dict.txt"
)

type DdddocrSolver struct {
	engine *ddddocr.Engine
}

func NewDdddocrSolver(onnxLibPath, modelPath, dictPath string) (*DdddocrSolver, error) {
	cfg := ddddocr.Config{
		OnnxRuntimeLibPath: onnxLibPath,
		ModelPath:          modelPath,
		DictPath:           dictPath,
	}
	engine, err := ddddocr.NewEngine(cfg)
	if err != nil {
		return nil, fmt.Errorf("init ddddocr engine: %w", err)
	}
	slog.Info("ddddocr captcha solver initialized",
		"onnx_lib", onnxLibPath, "model", modelPath, "dict", dictPath)
	return &DdddocrSolver{engine: engine}, nil
}

func (s *DdddocrSolver) Solve(imgBytes []byte) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return "", fmt.Errorf("decode captcha image: %w", err)
	}
	return s.engine.Classification(img)
}

func (s *DdddocrSolver) Close() {
	if s.engine != nil {
		s.engine.Destroy()
	}
}

var Solver captchaSolver

func InitSolverFromEnv() error {
	libPath := os.Getenv("ONNXRUNTIME_LIB_PATH")
	if libPath == "" {
		libPath = defaultOnnxLibPath
	}
	modelPath := os.Getenv("DDDDOCR_MODEL_PATH")
	if modelPath == "" {
		modelPath = defaultModelPath
	}
	dictPath := os.Getenv("DDDDOCR_DICT_PATH")
	if dictPath == "" {
		dictPath = defaultDictPath
	}

	s, err := NewDdddocrSolver(libPath, modelPath, dictPath)
	if err != nil {
		return err
	}
	Solver = s
	return nil
}
