package conversation

import "errors"

type ErrorLayer string

const (
	ErrorLayerApplication ErrorLayer = "application"
	ErrorLayerModel       ErrorLayer = "model"
	ErrorLayerPersistence ErrorLayer = "mysql"
	ErrorLayerTransport   ErrorLayer = "sse"
	ErrorLayerRAG         ErrorLayer = "rag"
)

type layerError struct {
	layer ErrorLayer
	err   error
}

func (e *layerError) Error() string { return e.err.Error() }
func (e *layerError) Unwrap() error { return e.err }

func withLayer(layer ErrorLayer, err error) error {
	if err == nil {
		return nil
	}
	return &layerError{layer: layer, err: err}
}

// ErrorLayerOf classifies an internal failure for structured logging. The
// detailed error still remains private and is not part of the HTTP contract.
func ErrorLayerOf(err error) ErrorLayer {
	var layered *layerError
	if errors.As(err, &layered) {
		return layered.layer
	}
	if errors.Is(err, ErrRAGUnavailable) {
		return ErrorLayerRAG
	}
	return ErrorLayerApplication
}
