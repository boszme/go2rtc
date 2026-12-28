package hap

import (
	"bufio"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/hap/tlv8"
)

func testPair(t *testing.T, pin string, after func(client *Client)) (clientErr, serverErr error) {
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
	if after != nil {
		after(client)
	}
	if client.Conn != nil {
		_ = client.Conn.Close()
	}

	return clientErr, <-done
}

func TestPairSetup(t *testing.T) {
	clientErr, serverErr := testPair(t, "270-41-991", nil)
	if clientErr != nil || serverErr != nil {
		t.Fatalf("unexpected errors: client=%v server=%v", clientErr, serverErr)
	}
}

func TestPairSetupWrongPin(t *testing.T) {
	clientErr, serverErr := testPair(t, "195-50-224", func(client *Client) {
		// server should keep the connection and accept the next attempt
		res, err := client.Post(PathPairSetup, MimeTLV8, tlv8.MarshalReader(struct {
			Method byte `tlv8:"0"`
			State  byte `tlv8:"6"`
		}{State: StateM1}))
		if err != nil {
			t.Fatalf("connection closed after wrong PIN: %v", err)
		}

		var plainM2 struct {
			PublicKey string `tlv8:"3"`
			State     byte   `tlv8:"6"`
		}
		if err = tlv8.UnmarshalReader(res.Body, res.ContentLength, &plainM2); err != nil {
			t.Fatal(err)
		}
		if plainM2.State != StateM2 || plainM2.PublicKey == "" {
			t.Fatalf("unexpected response: %+v", plainM2)
		}
	})
	if serverErr == nil {
		t.Fatal("expected server error")
	}
	// client should get an authentication error, not a closed connection
	if want := newPairingError(2); clientErr == nil || !strings.Contains(clientErr.Error(), want.Error()) {
		t.Fatalf("unexpected client error: got %v want %v", clientErr, want)
	}
}
