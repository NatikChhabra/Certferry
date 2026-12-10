// Package rdp does the RDP connection request that comes before TLS, so the
// certificate on port 3389 can be read like any other TLS certificate.
package rdp

import (
	"errors"
	"fmt"
	"io"
	"net"
)

// Negotiate sends an X.224 Connection Request asking for TLS (and
// CredSSP, which also starts with TLS) and reads the server's choice.
func Negotiate(c net.Conn) error {
	req := []byte{
		0x03, 0x00, 0x00, 0x13, // TPKT, length 19
		0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00, // X.224 Connection Request
		0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00, // RDP_NEG_REQ: SSL | HYBRID
	}
	if _, err := c.Write(req); err != nil {
		return fmt.Errorf("RDP: %w", err)
	}
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return fmt.Errorf("RDP: no reply: %w", err)
	}
	if hdr[0] != 0x03 {
		return errors.New("RDP: not a TPKT reply")
	}
	n := int(hdr[2])<<8 | int(hdr[3])
	if n < 11 || n > 512 {
		return fmt.Errorf("RDP: bad reply length %d", n)
	}
	body := make([]byte, n-4)
	if _, err := io.ReadFull(c, body); err != nil {
		return fmt.Errorf("RDP: short reply: %w", err)
	}
	if body[1]&0xf0 != 0xd0 {
		return errors.New("RDP: server did not confirm the connection")
	}
	neg := body[7:]
	if len(neg) < 8 {
		return errors.New("RDP: server only offers legacy RDP security (no TLS)")
	}
	switch neg[0] {
	case 0x02: // RDP_NEG_RSP
		proto := uint32(neg[4]) | uint32(neg[5])<<8 | uint32(neg[6])<<16 | uint32(neg[7])<<24
		if proto == 0 {
			return errors.New("RDP: server chose legacy RDP security (no TLS)")
		}
		return nil
	case 0x03:
		return fmt.Errorf("RDP: server refused TLS (failure code %d)", neg[4])
	}
	return fmt.Errorf("RDP: unexpected negotiation type %#x", neg[0])
}
