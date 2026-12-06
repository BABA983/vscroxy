package playground

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	reflectionv1 "google.golang.org/grpc/reflection/grpc_reflection_v1"
	reflectionv1alpha "google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// grpcFile is playground.proto, built at runtime so the service needs no
// generated code.
var grpcFile = sync.OnceValue(func() protoreflect.FileDescriptor {
	str := func(name string, number int32) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{
			Name: new(name), JsonName: new(name), Number: new(number),
			Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		}
	}
	method := func(name string, client, server bool) *descriptorpb.MethodDescriptorProto {
		return &descriptorpb.MethodDescriptorProto{
			Name: new(name), InputType: new(".playground.v1.HelloRequest"), OutputType: new(".playground.v1.HelloReply"),
			ClientStreaming: new(client), ServerStreaming: new(server),
		}
	}
	file := &descriptorpb.FileDescriptorProto{
		Name: new("playground.proto"), Package: new("playground.v1"), Syntax: new("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: new("HelloRequest"), Field: []*descriptorpb.FieldDescriptorProto{str("name", 1), str("language", 2)}},
			{Name: new("HelloReply"), Field: []*descriptorpb.FieldDescriptorProto{str("message", 1), str("at", 2)}},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{{Name: new("Greeter"), Method: []*descriptorpb.MethodDescriptorProto{
			method("SayHello", false, false),
			method("LotsOfReplies", false, true),
			method("LotsOfGreetings", true, false),
			method("Chat", true, true),
		}}},
	}
	fd, err := protodesc.NewFile(file, protoregistry.GlobalFiles)
	if err != nil {
		panic("playground.proto: " + err.Error())
	}
	return fd
})

// GRPCSchema is the FileDescriptorSet of the gRPC service, saved with each
// gRPC request. playground.proto imports nothing, so it is the whole set.
func GRPCSchema() []byte {
	data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(grpcFile())}})
	if err != nil {
		panic(err)
	}
	return data
}

// grpcResolver lets reflection describe playground.proto, which is not in
// the global registry, as well as the reflection service itself, which is.
type grpcResolver struct{ files *protoregistry.Files }

func (r grpcResolver) FindFileByPath(path string) (protoreflect.FileDescriptor, error) {
	if fd, err := r.files.FindFileByPath(path); err == nil {
		return fd, nil
	}
	return protoregistry.GlobalFiles.FindFileByPath(path)
}

func (r grpcResolver) FindDescriptorByName(name protoreflect.FullName) (protoreflect.Descriptor, error) {
	if d, err := r.files.FindDescriptorByName(name); err == nil {
		return d, nil
	}
	return protoregistry.GlobalFiles.FindDescriptorByName(name)
}

// startGRPC serves playground.v1.Greeter in plaintext, with reflection v1 and
// v1alpha, on a free loopback port.
func startGRPC() (string, func(), error) {
	fd := grpcFile()
	service := fd.Services().Get(0)
	request, reply := fd.Messages().ByName("HelloRequest"), fd.Messages().ByName("HelloReply")
	server := grpc.NewServer()
	desc := &grpc.ServiceDesc{ServiceName: string(service.FullName()), HandlerType: (*any)(nil), Metadata: fd.Path()}
	for i := range service.Methods().Len() {
		m := service.Methods().Get(i)
		name := string(m.Name())
		desc.Streams = append(desc.Streams, grpc.StreamDesc{StreamName: name, ClientStreams: m.IsStreamingClient(), ServerStreams: m.IsStreamingServer(),
			Handler: func(_ any, stream grpc.ServerStream) error {
				return greet(name, stream, request, reply)
			}})
	}
	server.RegisterService(desc, struct{}{})
	files := new(protoregistry.Files)
	if err := files.RegisterFile(fd); err != nil {
		return "", nil, err
	}
	resolver := grpcResolver{files}
	opts := reflection.ServerOptions{Services: server, DescriptorResolver: resolver}
	reflectionv1.RegisterServerReflectionServer(server, reflection.NewServerV1(opts))
	reflectionv1alpha.RegisterServerReflectionServer(server, reflection.NewServer(opts))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = server.Serve(ln)
	}()
	return ln.Addr().String(), func() {
		server.Stop()
		<-served
	}, nil
}

// greet runs one Greeter call. Every call sends x-playground: header and
// ends with x-playground-trailer: done, whatever its status.
func greet(method string, stream grpc.ServerStream, request, reply protoreflect.MessageDescriptor) error {
	if err := stream.SendHeader(metadata.Pairs("x-playground", "header")); err != nil {
		return err
	}
	stream.SetTrailer(metadata.Pairs("x-playground-trailer", "done"))
	recv := func() (name, language string, err error) {
		in := dynamicpb.NewMessage(request)
		if err := stream.RecvMsg(in); err != nil {
			return "", "", err
		}
		return in.Get(request.Fields().ByName("name")).String(), in.Get(request.Fields().ByName("language")).String(), nil
	}
	send := func(message string) error {
		out := dynamicpb.NewMessage(reply)
		out.Set(reply.Fields().ByName("message"), protoreflect.ValueOfString(message))
		out.Set(reply.Fields().ByName("at"), protoreflect.ValueOfString(time.Now().UTC().Format(time.RFC3339)))
		return stream.SendMsg(out)
	}
	switch method {
	case "LotsOfGreetings":
		var names []string
		for {
			name, _, err := recv()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			names = append(names, name)
		}
		if len(names) == 0 {
			return status.Error(codes.InvalidArgument, "send at least one HelloRequest")
		}
		return send("Hello, " + strings.Join(names, ", ") + "!")
	case "Chat":
		for {
			name, language, err := recv()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			message, err := hello(name, language)
			if err != nil {
				return err
			}
			if err := send(message); err != nil {
				return err
			}
		}
	}
	name, language, err := recv()
	if err != nil {
		return err
	}
	message, err := hello(name, language)
	if err != nil {
		return err
	}
	if method == "SayHello" {
		return send(message)
	}
	// LotsOfReplies: five replies 300 ms apart, until the client goes away.
	timer := time.NewTimer(0)
	defer timer.Stop()
	for i := range 5 {
		if i > 0 {
			timer.Reset(300 * time.Millisecond)
			select {
			case <-timer.C:
			case <-stream.Context().Done():
				return status.FromContextError(stream.Context().Err()).Err()
			}
		}
		if err := send(fmt.Sprintf("%s (%d/5)", message, i+1)); err != nil {
			return err
		}
	}
	return nil
}

func hello(name, language string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", status.Error(codes.InvalidArgument, "name is required")
	}
	switch language {
	case "zh":
		return "你好, " + name, nil
	case "es":
		return "Hola, " + name, nil
	}
	return "Hello, " + name, nil
}
