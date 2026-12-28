package mdns

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

type testPacketConn struct {
	net.PacketConn
	packets [][]byte
}

func (c *testPacketConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	c.packets = append(c.packets, append([]byte(nil), b...))
	return len(b), nil
}

func TestAnnounce(t *testing.T) {
	conn := &testPacketConn{}
	b := &Browser{
		Service: ServiceHAP,
		Nets:    []*net.IPNet{{IP: net.IPv4(192, 0, 2, 1).To4(), Mask: net.CIDRMask(24, 32)}},
		Sends:   []net.PacketConn{conn},
	}

	b.Announce(&ServiceEntry{Name: "Camera", Port: 1984, Info: map[string]string{"sf": "1"}})
	require.Len(t, conn.packets, 1)

	msg, err := unpackDNSMessage(conn.packets[0])
	require.NoError(t, err)
	require.Equal(t, uint16(dnsFlagQR|dnsFlagAA), msg.flags)
	require.Empty(t, msg.questions)
	require.Len(t, msg.answers, 1)
	require.Equal(t, "Camera._hap._tcp.local.", msg.answers[0].ptr)

	txt := findDNSRecord([][]dnsRecord{msg.extra}, dnsTypeTXT, "Camera._hap._tcp.local.")
	require.NotNil(t, txt)
	require.Equal(t, []string{"sf=1"}, txt.txt)
}
