package rdp

import (
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// reply builds an X.224 Connection Confirm: TPKT header, X.224 header, body.
func reply(x224Code byte, neg []byte) []byte {
	x224 := []byte{0x0e, x224Code, 0x00, 0x00, 0x12, 0x34, 0x00}
	n := 4 + len(x224) + len(neg)
	out := []byte{0x03, 0x00, byte(n >> 8), byte(n)}
	return append(append(out, x224...), neg...)
}

func negRsp(proto byte) []byte { return []byte{0x02, 0x1f, 0x08, 0x00, proto, 0, 0, 0} }

// serve answers one connection: it records what the client sent, then writes resp.
func serve(t *testing.T, resp []byte) (c net.Conn, got chan []byte) {
	t.Helper()
	client, server := net.Pipe()
	got = make(chan []byte, 1)
	t.Cleanup(func() { _ = client.Close() })
	go func() {
		defer func() { _ = server.Close() }()
		buf := make([]byte, 19)
		if _, err := io.ReadFull(server, buf); err != nil {
			got <- nil
			return
		}
		got <- buf
		_, _ = server.Write(resp)
	}()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	return client, got
}

func TestNegotiate(t *testing.T) {
	cases := []struct {
		name    string
		resp    []byte
		wantErr string // "" = success
	}{
		{"TLS chosen", reply(0xd0, negRsp(0x01)), ""},
		{"CredSSP chosen", reply(0xd0, negRsp(0x02)), ""},
		{"legacy RDP security chosen", reply(0xd0, negRsp(0x00)), "legacy RDP security"},
		{"server refused TLS", reply(0xd0, []byte{0x03, 0, 0x08, 0, 0x02, 0, 0, 0}), "refused TLS (failure code 2)"},
		{"no negotiation block at all", reply(0xd0, nil)[:11], "legacy RDP security (no TLS)"},
		{"not a confirm", reply(0xe0, negRsp(0x01)), "did not confirm"},
		{"unknown negotiation type", reply(0xd0, []byte{0x09, 0, 0x08, 0, 0, 0, 0, 0}), "unexpected negotiation type 0x9"},
		{"not TPKT", append([]byte{0x16}, reply(0xd0, negRsp(1))[1:]...), "not a TPKT reply"},
		{"length too small", []byte{0x03, 0x00, 0x00, 0x05, 0x00}, "bad reply length 5"},
		{"length too big", []byte{0x03, 0x00, 0x04, 0x00}, "bad reply length 1024"},
		{"truncated body", reply(0xd0, negRsp(0x01))[:12], "short reply"},
		{"server hangs up", nil, "no reply"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := serve(t, tc.resp)
			err := Negotiate(c)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("want success, got %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

// The request must ask for TLS and CredSSP in a well formed TPKT, or real servers answer with legacy security.
func TestNegotiateSendsTLSRequest(t *testing.T) {
	c, got := serve(t, reply(0xd0, negRsp(0x01)))
	if err := Negotiate(c); err != nil {
		t.Fatal(err)
	}
	sent := <-got
	want := []byte{
		0x03, 0x00, 0x00, 0x13,
		0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00,
	}
	if !bytes.Equal(sent, want) {
		t.Fatalf("sent %x, want %x", sent, want)
	}
	if int(sent[2])<<8|int(sent[3]) != len(sent) {
		t.Fatal("TPKT length field does not match the bytes sent")
	}
}

func TestNegotiateWriteFailure(t *testing.T) {
	client, server := net.Pipe()
	_ = server.Close()
	defer func() { _ = client.Close() }()
	if err := Negotiate(client); err == nil || !strings.Contains(err.Error(), "RDP:") {
		t.Fatalf("got %v", err)
	}
}
