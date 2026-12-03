package bundle

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	"openice/internal/protosig"
	"openice/sdk"
)

type protoMethods map[sdk.ProtoSignature]protoreflect.MethodDescriptor

// LoadProto compiles the descriptor before the contract is published.
func (c *Contract) LoadProto(dir string) error {
	c.methods = nil
	var requested []*sdk.ProtoSignature
	for _, route := range c.Routes {
		if route.Proto != nil {
			if route.Method != http.MethodPost {
				return errors.New("Protobuf body binding requires a POST route")
			}
			requested = append(requested, route.Proto)
		}
	}
	for name, signature := range c.ProtoFuncs {
		if signature == nil || !slices.Contains(c.Functions, name) {
			return fmt.Errorf("Protobuf function %s must be declared in functions", name)
		}
		requested = append(requested, signature)
	}
	if len(requested) == 0 && c.Descriptor == "" {
		return nil
	}
	base := strings.TrimSuffix(c.Descriptor, ".pb")
	if !strings.HasSuffix(c.Descriptor, ".pb") || !ident.MatchString(base) || !filepath.IsLocal(c.Descriptor) {
		return errors.New("proto_descriptor must name a .pb file in Interface/")
	}
	fd, err := os.Open(filepath.Join(dir, c.Descriptor))
	if err != nil {
		return err
	}
	defer fd.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(fd, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return errors.New("Protobuf descriptor exceeds 1 MiB")
	}
	set := new(descriptorpb.FileDescriptorSet)
	if err := proto.Unmarshal(data, set); err != nil {
		return err
	}
	files, err := protodesc.NewFiles(set)
	if err != nil {
		return err
	}
	c.methods = make(protoMethods, len(requested))
	for _, signature := range requested {
		if c.methods[*signature] != nil {
			continue
		}
		found, err := files.FindDescriptorByName(protoreflect.FullName(signature.Method))
		method, ok := found.(protoreflect.MethodDescriptor)
		if err != nil || !ok || method.IsStreamingClient() || method.IsStreamingServer() {
			return fmt.Errorf("unknown unary Protobuf method %s", signature.Method)
		}
		if signature.SHA256 != protosig.Digest(method) {
			return fmt.Errorf("Protobuf descriptor fingerprint differs for %s", signature.Method)
		}
		c.methods[*signature] = method
	}
	return nil
}

func (cs Contracts) ProtoMethod(types []string, signature *sdk.ProtoSignature) protoreflect.MethodDescriptor {
	if signature != nil {
		for _, name := range types {
			if method := cs[name].methods[*signature]; method != nil {
				return method
			}
		}
	}
	return nil
}

func validateProtoBindings(m sdk.Manifest, cs Contracts) error {
	routes := make(map[string]*sdk.ProtoSignature)
	functions := make(map[string]*sdk.ProtoSignature)
	assign := func(bindings map[string]*sdk.ProtoSignature, key string, signature *sdk.ProtoSignature) error {
		if signature == nil {
			return nil
		}
		if previous := bindings[key]; previous != nil && *previous != *signature {
			return fmt.Errorf("conflicting Protobuf signatures for %s", key)
		}
		bindings[key] = signature
		return nil
	}
	for _, name := range m.Types {
		c := cs[name]
		for _, r := range c.Routes {
			if err := assign(routes, r.Method+" "+r.Path, r.Proto); err != nil {
				return err
			}
		}
		for name, signature := range c.ProtoFuncs {
			if err := assign(functions, name, signature); err != nil {
				return err
			}
		}
	}
	match := func(key string, declared, expected *sdk.ProtoSignature) error {
		if declared == nil && expected == nil {
			return nil
		}
		if declared == nil || expected == nil || *declared != *expected || cs.ProtoMethod(m.Types, expected) == nil {
			return fmt.Errorf("%s must use the Protobuf signature declared by its contract", key)
		}
		return nil
	}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		if err := match(key, r.Proto, routes[key]); err != nil {
			return err
		}
	}
	for _, f := range m.Functions {
		if err := match(f.Name, f.Proto, functions[f.Name]); err != nil {
			return err
		}
	}
	return nil
}
