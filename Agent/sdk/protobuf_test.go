package sdk

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"openice/examples/presentation/lookupv1"
)

func TestProtoRegistrationAndCall(t *testing.T) {
	const name = "lookup_vm"
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	sig := Signature(method)
	manifest := Manifest{Functions: []Function{{Name: name, Proto: &sig}}}
	newApp := func() *App { return &App{router: gin.New(), functions: make(map[string]Handler)} }
	untyped := newApp()
	if err := untyped.RegisterFunc(name, func(context.Context, json.RawMessage) (any, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if err := verify(untyped, manifest); err == nil {
		t.Fatal("ordinary registration passed a typed function declaration")
	}
	wrong := newApp()
	if err := RegisterProtoFunc(wrong, name, method, func(context.Context, *lookupv1.LookupResponse) (*lookupv1.LookupResponse, error) {
		return nil, nil
	}); err == nil {
		t.Fatal("wrong generated request was accepted")
	}
	provider := newApp()
	if err := RegisterProtoFunc(provider, name, method, func(_ context.Context, in *lookupv1.LookupRequest) (*lookupv1.LookupResponse, error) {
		return &lookupv1.LookupResponse{VmId: in.GetVmId(), RequestId: in.GetRequestId()}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := verify(provider, manifest); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), callbackKey{}, remoteCallback(func(ctx context.Context, op string, in, out any) error {
		data := in.(map[string]any)
		if op != "call" || data["function"] != name || data["proto"] != sig {
			t.Fatalf("unexpected call: %s %v", op, data)
		}
		v, err := provider.functions[name](ctx, data["input"].(json.RawMessage))
		if err == nil {
			*out.(*json.RawMessage) = v.(json.RawMessage)
		}
		return err
	}))
	var output lookupv1.LookupResponse
	in := &lookupv1.LookupRequest{VmId: "demo-vm", RequestId: math.MaxUint64}
	if err := newApp().CallProto(ctx, "com.demo.vm", name, method, in, &output); err != nil || output.GetVmId() != in.GetVmId() || output.GetRequestId() != in.GetRequestId() {
		t.Fatalf("incorrect typed reply %v: %v", &output, err)
	}
}

func TestProtoPOSTRequiresTypedRegistration(t *testing.T) {
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	sig := Signature(method)
	const path = "/vms/lookup"
	m := Manifest{Routes: []Route{{Method: "POST", Path: path, Proto: &sig}}}
	raw := &App{router: gin.New()}
	if err := raw.Handle("POST", path, func(*gin.Context) {}); err != nil {
		t.Fatal(err)
	}
	if err := verify(raw, m); err == nil {
		t.Fatal("ordinary Gin registration passed a typed route declaration")
	}
	typed := &App{router: gin.New()}
	if err := HandleProto(typed, path, method, func(context.Context, *lookupv1.LookupRequest) (*lookupv1.LookupResponse, error) {
		return &lookupv1.LookupResponse{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := verify(typed, m); err != nil {
		t.Fatal(err)
	}
}

func TestProtoQueryRouteBindsPartialQuery(t *testing.T) {
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	sig := Signature(method)
	const path = "/vms/lookup"
	manifest := Manifest{Routes: []Route{{
		Method: http.MethodGet, Path: path, Proto: &sig, InputLocation: "query",
	}}}
	app := &App{router: gin.New()}
	if err := HandleProtoQuery(app, http.MethodGet, path, method,
		func(_ context.Context, in *lookupv1.LookupRequest) (*lookupv1.LookupResponse, error) {
			return &lookupv1.LookupResponse{VmId: in.GetVmId(), RequestId: in.GetRequestId()}, nil
		}); err != nil {
		t.Fatal(err)
	}
	if err := verify(app, manifest); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, path+"?vmId=backup-node", nil)
	response := httptest.NewRecorder()
	app.router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != `{"vmId":"backup-node"}` {
		t.Fatalf("unexpected partial query response: %d %s", response.Code, response.Body)
	}

	request = httptest.NewRequest(http.MethodGet, path+"?requestId=1", nil)
	response = httptest.NewRecorder()
	app.router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != `{"requestId":"1"}` {
		t.Fatalf("unexpected partial query response: %d %s", response.Code, response.Body)
	}
}
