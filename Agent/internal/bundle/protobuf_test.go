package bundle

import (
	"net/http"
	"testing"

	"openice/examples/presentation/lookupv1"
	"openice/sdk"
)

func TestLoadProtoValidatesQueryLocationAndRequiredFields(t *testing.T) {
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	signature := sdk.Signature(method)
	contract := Contract{
		Name: "query_lookup", Descriptor: "vm_lookup.pb",
		Routes: []sdk.Route{{
			Method: http.MethodGet, Path: "/lookup", Proto: &signature,
			InputLocation: "query", RequiredFields: []string{"vm_id"},
		}},
	}
	if err := contract.LoadProto("../../Interface"); err != nil {
		t.Fatal(err)
	}

	contract.Routes[0].RequiredFields = []string{"missing"}
	if err := contract.LoadProto("../../Interface"); err == nil {
		t.Fatal("unknown required field was accepted")
	}

	contract.Routes[0].RequiredFields = nil
	contract.Routes[0].InputLocation = "body"
	if err := contract.LoadProto("../../Interface"); err == nil {
		t.Fatal("GET route accepted Protobuf body input")
	}
}
