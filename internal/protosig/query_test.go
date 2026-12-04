package protosig

import (
	"math"
	"net/url"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"openice/examples/presentation/lookupv1"
)

func TestQueryJSONAcceptsPartialInputAndPreservesUint64(t *testing.T) {
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	data, err := QueryJSON(method.Input(), url.Values{
		"vmId":      {"backup-node"},
		"requestId": {"18446744073709551615"},
	}, []string{"vm_id"})
	if err != nil {
		t.Fatal(err)
	}

	var got lookupv1.LookupRequest
	if err := protojson.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.GetVmId() != "backup-node" || got.GetRequestId() != math.MaxUint64 {
		t.Fatalf("unexpected query message: %v", &got)
	}

	data, err = QueryJSON(method.Input(), url.Values{"vmId": {"backup-node"}}, []string{"vm_id"})
	if err != nil {
		t.Fatal(err)
	}
	got = lookupv1.LookupRequest{}
	if err := protojson.Unmarshal(data, &got); err != nil || got.GetRequestId() != 0 {
		t.Fatalf("partial query did not preserve omitted field default: %v, %v", &got, err)
	}
}

func TestQueryJSONRejectsMissingRequiredUnknownAndDuplicateValues(t *testing.T) {
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	cases := []struct {
		name   string
		values url.Values
	}{
		{name: "missing required"},
		{name: "unknown field", values: url.Values{"vmId": {"node"}, "extra": {"x"}}},
		{name: "duplicate singular field", values: url.Values{"vmId": {"one", "two"}}},
		{name: "invalid uint64", values: url.Values{"vmId": {"node"}, "requestId": {"-1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := QueryJSON(method.Input(), tc.values, []string{"vm_id"}); err == nil {
				t.Fatal("invalid query was accepted")
			}
		})
	}
}

func TestCheckJSONRequiredChecksPresenceWithoutRequiringOptionalFields(t *testing.T) {
	message := (&lookupv1.LookupRequest{}).ProtoReflect().Descriptor()
	if err := CheckJSONRequired(message, []byte(`{"vmId":"node"}`), []string{"vm_id"}); err != nil {
		t.Fatalf("valid partial message was rejected: %v", err)
	}
	for _, body := range []string{`{}`, `{"vmId":null}`} {
		if err := CheckJSONRequired(message, []byte(body), []string{"vm_id"}); err == nil {
			t.Fatalf("body %s omitted a required value but was accepted", body)
		}
	}
	if err := CheckJSONRequired(message, []byte(`{"vmId":"node"}`), nil); err != nil {
		t.Fatalf("optional input was rejected: %v", err)
	}
	if err := CheckJSONRequired(message, []byte(`{"vmId":"node"}`), []string{"missing"}); err == nil {
		t.Fatal("unknown required field was accepted")
	}
}

func TestQueryJSONMapsRepeatedParametersToRepeatedFields(t *testing.T) {
	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    proto.String("query_test.proto"),
		Package: proto.String("querytest"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Input"),
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("tags"), JsonName: proto.String("tags"), Number: proto.Int32(1),
				Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
				Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			}},
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	message := file.Messages().ByName("Input")
	data, err := QueryJSON(message, url.Values{"tags": {"one", "two"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := dynamicpb.NewMessage(message)
	if err := protojson.Unmarshal(data, got); err != nil {
		t.Fatal(err)
	}
	field := message.Fields().ByNumber(protoreflect.FieldNumber(1))
	values := got.Get(field).List()
	if values.Len() != 2 || values.Get(0).String() != "one" || values.Get(1).String() != "two" {
		t.Fatalf("unexpected repeated values: %v", values)
	}
}
