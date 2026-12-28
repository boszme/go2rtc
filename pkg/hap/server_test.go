package hap

import (
	"bufio"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func testPair(t *testing.T, pin string) (clientErr, serverErr error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srv := &Server{Pin: "270-41-991", DeviceID: "AA:BB:CC:DD:EE:FF", DevicePrivate: GenerateKey()}
	done := make(chan error, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()

		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		req, err := http.ReadRequest(rw.Reader)
		if err == nil {
			_, _, err = srv.PairSetup(req, rw)
		}
		done <- err
	}()

	client := &Client{
		DeviceAddress: ln.Addr().String(),
		DeviceID:      srv.DeviceID,
		ClientID:      GenerateUUID(),
		ClientPrivate: GenerateKey(),
	}
	clientErr = client.Pair("0", pin)
	if client.Conn != nil {
		_ = client.Conn.Close()
	}

	return clientErr, <-done
}

func TestPairSetup(t *testing.T) {
	clientErr, serverErr := testPair(t, "270-41-991")
	if clientErr != nil || serverErr != nil {
		t.Fatalf("unexpected errors: client=%v server=%v", clientErr, serverErr)
	}
}

func TestPairSetupWrongPin(t *testing.T) {
	clientErr, serverErr := testPair(t, "195-50-224")
	if serverErr == nil {
		t.Fatal("expected server error")
	}
	// client should get an authentication error, not a closed connection
	if want := newPairingError(2); clientErr == nil || !strings.Contains(clientErr.Error(), want.Error()) {
		t.Fatalf("unexpected client error: got %v want %v", clientErr, want)
	}
}
