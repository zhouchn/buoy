package mqttx

import (
	"bytes"
	"encoding/binary"
	"net"
	"sync"

	"github.com/eclipse/paho.golang/packets"
)

// willFixConn works around paho.golang (v0.23, still in v0.24) dropping
// will properties: it packs them with Properties.Pack(CONNECT), which only
// writes payload format, message expiry, content type, response topic and
// correlation data for PUBLISH. Only the will delay survives.
//
// 结构里有的字段不能静默失效（统一连接参数 spec 的反目标），所以在连接上
// 截下 paho 写出的第一个包（CONNECT），解开后用正确的遗嘱属性重新编码再
// 发出。之后的读写原样透传。只在遗嘱带了这些属性时才套上它。
type willFixConn struct {
	net.Conn
	props []byte // the will properties, encoded

	mu   sync.Mutex
	buf  []byte
	done bool
}

func newWillFixConn(c net.Conn, wp *packets.Properties) *willFixConn {
	return &willFixConn{Conn: c, props: encodeWillProperties(wp)}
}

func (c *willFixConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return c.Conn.Write(p)
	}
	c.buf = append(c.buf, p...)
	total, ok := packetLen(c.buf)
	if !ok || len(c.buf) < total {
		return len(p), nil // 还没攒够一整个 CONNECT
	}
	c.done = true
	first, rest := c.buf[:total], c.buf[total:]
	out, err := c.rewrite(first)
	if err != nil {
		return 0, err
	}
	if _, err := c.Conn.Write(append(out, rest...)); err != nil {
		return 0, err
	}
	c.buf = nil
	return len(p), nil
}

// rewrite re-encodes a CONNECT with c.props as its will properties.
func (c *willFixConn) rewrite(pkt []byte) ([]byte, error) {
	cp, err := packets.ReadPacket(bytes.NewReader(pkt))
	if err != nil {
		return nil, err
	}
	con, ok := cp.Content.(*packets.Connect)
	if !ok || !con.WillFlag {
		return pkt, nil
	}
	var body bytes.Buffer
	putString(&body, con.ProtocolName)
	body.WriteByte(con.ProtocolVersion)
	var flags byte
	if con.UsernameFlag {
		flags |= 0x80
	}
	if con.PasswordFlag {
		flags |= 0x40
	}
	if con.WillRetain {
		flags |= 0x20
	}
	flags |= con.WillQOS << 3
	flags |= 0x04 // will
	if con.CleanStart {
		flags |= 0x02
	}
	body.WriteByte(flags)
	_ = binary.Write(&body, binary.BigEndian, con.KeepAlive)
	props := con.Properties.Pack(packets.CONNECT) // CONNECT 自己的属性 paho 编得对
	putVBI(&body, len(props))
	body.Write(props)
	putString(&body, con.ClientID)
	putVBI(&body, len(c.props))
	body.Write(c.props)
	putString(&body, con.WillTopic)
	putBinary(&body, con.WillMessage)
	if con.UsernameFlag {
		putString(&body, con.Username)
	}
	if con.PasswordFlag {
		putBinary(&body, con.Password)
	}
	var out bytes.Buffer
	out.WriteByte(packets.CONNECT << 4)
	putVBI(&out, body.Len())
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// encodeWillProperties is the property block of a will (MQTT 5 §3.1.3.2).
func encodeWillProperties(p *packets.Properties) []byte {
	var b bytes.Buffer
	if p == nil {
		return nil
	}
	if p.WillDelayInterval != nil {
		b.WriteByte(packets.PropWillDelayInterval)
		_ = binary.Write(&b, binary.BigEndian, *p.WillDelayInterval)
	}
	if p.PayloadFormat != nil {
		b.WriteByte(packets.PropPayloadFormat)
		b.WriteByte(*p.PayloadFormat)
	}
	if p.MessageExpiry != nil {
		b.WriteByte(packets.PropMessageExpiry)
		_ = binary.Write(&b, binary.BigEndian, *p.MessageExpiry)
	}
	if p.ContentType != "" {
		b.WriteByte(packets.PropContentType)
		putString(&b, p.ContentType)
	}
	if p.ResponseTopic != "" {
		b.WriteByte(packets.PropResponseTopic)
		putString(&b, p.ResponseTopic)
	}
	if len(p.CorrelationData) > 0 {
		b.WriteByte(packets.PropCorrelationData)
		putBinary(&b, p.CorrelationData)
	}
	for _, u := range p.User {
		b.WriteByte(packets.PropUser)
		putString(&b, u.Key)
		putString(&b, u.Value)
	}
	return b.Bytes()
}

// packetLen is the full length of the MQTT packet at the start of b, once
// its fixed header is all there.
func packetLen(b []byte) (int, bool) {
	n, mult := 0, 1
	for i := 1; i < len(b) && i <= 4; i++ {
		n += int(b[i]&0x7f) * mult
		if b[i]&0x80 == 0 {
			return 1 + i + n, true
		}
		mult *= 128
	}
	return 0, false
}

func putVBI(b *bytes.Buffer, n int) {
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		b.WriteByte(d)
		if n == 0 {
			return
		}
	}
}

func putString(b *bytes.Buffer, s string) { putBinary(b, []byte(s)) }

func putBinary(b *bytes.Buffer, d []byte) {
	_ = binary.Write(b, binary.BigEndian, uint16(len(d)))
	b.Write(d)
}
