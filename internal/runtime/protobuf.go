package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/reflect/protoreflect"

	"openice/internal/protosig"
	"openice/sdk"
)

func findFunction(manifest sdk.Manifest, name string) (sdk.Function, bool) {
	index := slices.IndexFunc(manifest.Functions, func(f sdk.Function) bool { return f.Name == name })
	if index < 0 {
		return sdk.Function{}, false
	}
	return manifest.Functions[index], true
}

func (m *Manager) invokeFunction(ctx context.Context, pkg string, proc Process, fn sdk.Function, method protoreflect.MethodDescriptor, input json.RawMessage) (json.RawMessage, error) {
	if fn.Proto != nil {
		if method == nil {
			return nil, errors.New("Protobuf method unavailable")
		}
		if err := protosig.CheckJSON(method.Input(), input); err != nil {
			return nil, errors.New("input violates the Protobuf contract")
		}
	}
	output, err := proc.Call(ctx, fn.Name, input)
	if err == nil && method != nil && protosig.CheckJSON(method.Output(), output) != nil {
		m.Log.Write(pkg, "error", fn.Name+": output violates the Protobuf contract")
		return nil, errors.New("plugin output violates the Protobuf contract")
	}
	return output, err
}

func validProtoRequest(c *gin.Context, method protoreflect.MethodDescriptor, body []byte) bool {
	if method == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Protobuf method unavailable"})
		return false
	}
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if contentType != "application/json" {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "expected application/json"})
		return false
	}
	if err := protosig.CheckJSON(method.Input(), body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "request body violates the Protobuf contract"})
		return false
	}
	return true
}

func (m *Manager) validProtoReply(pkg string, method protoreflect.MethodDescriptor, res sdk.Response) bool {
	contentType, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if contentType == "application/json" && protosig.CheckJSON(method.Output(), res.Body) == nil {
		return true
	}
	m.Log.Write(pkg, "error", string(method.FullName())+": HTTP response violates the Protobuf contract")
	return false
}
