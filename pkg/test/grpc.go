package test

import (
	"context"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

// StartGRPCServerLocally create a grpc server and serves it over a bufconn
// (in-memory connection) that is returned to the caller. The server is shutdown
// when the provided context is cancelled.
func StartGRPCServerLocally(ctx context.Context, oninit func(server *grpc.Server)) (*grpc.ClientConn, error) {
	buffer := 1024 * 1024 * 10
	listener := bufconn.Listen(buffer)

	server := grpc.NewServer()
	oninit(server)

	go func() {
		if err := server.Serve(listener); err != nil {
			log.Printf("error serving locally: %s", err.Error())
		}
		listener.Close()
		server.Stop()
	}()

	conn, err := grpc.DialContext(ctx, "", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return listener.Dial()
	}), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return conn, nil
}
