package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"openice/internal/protosig"
)

// ProtoSignature identifies a unary RPC and the exact descriptor it was built against.
type ProtoSignature struct {
	Method string `json:"method"`
	SHA256 string `json:"sha256"`
}

func Signature(method protoreflect.MethodDescriptor) ProtoSignature {
	return ProtoSignature{Method: string(method.FullName()), SHA256: protosig.Digest(method)}
}

func verifyProto(key string, expected *ProtoSignature, registered map[string]ProtoSignature) error {
	actual, typed := registered[key]
	if expected == nil && !typed || expected != nil && typed && *expected == actual {
		return nil
	}
	return fmt.Errorf("%s: Protobuf declaration and typed SDK registration differ", key)
}

func checkMessages(method protoreflect.MethodDescriptor, in, out proto.Message) error {
	if method == nil || method.IsStreamingClient() || method.IsStreamingServer() {
		return errors.New("expected a unary Protobuf method")
	}
	if in == nil || out == nil || in.ProtoReflect().Descriptor() != method.Input() || out.ProtoReflect().Descriptor() != method.Output() {
		return fmt.Errorf("message types must match %s", method.FullName())
	}
	return nil
}

func typedHandler[I, O proto.Message](method protoreflect.MethodDescriptor, fn func(context.Context, I) (O, error)) (Handler, error) {
	inputType := reflect.TypeFor[I]()
	outputType := reflect.TypeFor[O]()
	if fn == nil || inputType.Kind() != reflect.Pointer || outputType.Kind() != reflect.Pointer {
		return nil, errors.New("expected a typed handler with generated Protobuf message pointers")
	}
	in := reflect.New(inputType.Elem()).Interface().(I)
	out := reflect.New(outputType.Elem()).Interface().(O)
	if err := checkMessages(method, in, out); err != nil {
		return nil, err
	}
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		req := in.ProtoReflect().New().Interface().(I)
		if err := protojson.Unmarshal(raw, req); err != nil {
			return nil, fmt.Errorf("invalid Protobuf request: %w", err)
		}
		res, err := fn(ctx, req)
		if err != nil {
			return nil, err
		}
		if !res.ProtoReflect().IsValid() {
			return nil, errors.New("Protobuf handler returned a nil response")
		}
		data, err := protojson.Marshal(res)
		return json.RawMessage(data), err
	}, nil
}

// RegisterProtoFunc binds a unary function to its generated message types.
func RegisterProtoFunc[I, O proto.Message](a *App, name string, method protoreflect.MethodDescriptor, fn func(context.Context, I) (O, error)) error {
	handler, err := typedHandler(method, fn)
	if err != nil {
		return err
	}
	signature := Signature(method)
	return a.registerFunc(name, handler, &signature)
}

// HandleProto binds a JSON POST body to the generated request and response.
func HandleProto[I, O proto.Message](a *App, path string, method protoreflect.MethodDescriptor, fn func(context.Context, I) (O, error)) error {
	handler, err := typedHandler(method, fn)
	if err != nil {
		return err
	}
	signature := Signature(method)
	return a.handle(http.MethodPost, path, func(c *gin.Context) {
		contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if contentType != "application/json" {
			c.Status(http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
		if err != nil {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		if err := protosig.CheckJSON(method.Input(), body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid Protobuf request"})
			return
		}
		reply, err := handler(c.Request.Context(), body)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Protobuf handler failed"})
			return
		}
		c.Data(http.StatusOK, "application/json", reply.(json.RawMessage))
	}, &signature)
}

// CallProto encodes and decodes a function call using its Protobuf message types.
func (a *App) CallProto(ctx context.Context, pkg, name string, method protoreflect.MethodDescriptor, in, out proto.Message) error {
	if err := checkMessages(method, in, out); err != nil {
		return err
	}
	if !in.ProtoReflect().IsValid() || !out.ProtoReflect().IsValid() {
		return errors.New("Protobuf request and response must be non-nil")
	}
	data, err := protojson.Marshal(in)
	if err != nil {
		return err
	}
	var result json.RawMessage
	err = remote(ctx, "call", map[string]any{"package": pkg, "function": name, "input": json.RawMessage(data), "proto": Signature(method)}, &result)
	if err != nil {
		return err
	}
	return protojson.Unmarshal(result, out)
}
