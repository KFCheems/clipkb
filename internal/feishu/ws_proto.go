package feishu

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// --- Pure-Go Feishu pbbp2 Protobuf Frame Codec ---

// PBHeader matches pbbp2.Header (1: key, 2: value).
type PBHeader struct {
	Key   string
	Value string
}

// PBFrame matches pbbp2.Frame used by Feishu WebSocket Long Connection:
// 1: SeqID (uint64)
// 2: LogID (uint64)
// 3: service (int32)
// 4: method (int32: 0=control, 1=data)
// 5: headers (repeated Header)
// 6: payload_encoding (string)
// 7: payload_type (string)
// 8: payload (bytes)
// 9: LogIDNew (string)
type PBFrame struct {
	SeqID           uint64
	LogID           uint64
	Service         int32
	Method          int32
	Headers         []PBHeader
	PayloadEncoding string
	PayloadType     string
	Payload         []byte
	LogIDNew        string
}

func (f *PBFrame) HeaderValue(key string) string {
	for _, h := range f.Headers {
		if h.Key == key {
			return h.Value
		}
	}
	return ""
}

// MarshalPB encodes PBFrame into standard Protobuf wire format.
func (f *PBFrame) MarshalPB() []byte {
	var b []byte
	if f.SeqID != 0 {
		b = appendVarintField(b, 1, f.SeqID)
	}
	if f.LogID != 0 {
		b = appendVarintField(b, 2, f.LogID)
	}
	if f.Service != 0 {
		b = appendVarintField(b, 3, uint64(f.Service))
	}
	if f.Method != 0 {
		b = appendVarintField(b, 4, uint64(f.Method))
	}
	for _, h := range f.Headers {
		var hb []byte
		if h.Key != "" {
			hb = appendBytesField(hb, 1, []byte(h.Key))
		}
		if h.Value != "" {
			hb = appendBytesField(hb, 2, []byte(h.Value))
		}
		b = appendBytesField(b, 5, hb)
	}
	if f.PayloadEncoding != "" {
		b = appendBytesField(b, 6, []byte(f.PayloadEncoding))
	}
	if f.PayloadType != "" {
		b = appendBytesField(b, 7, []byte(f.PayloadType))
	}
	if len(f.Payload) > 0 {
		b = appendBytesField(b, 8, f.Payload)
	}
	if f.LogIDNew != "" {
		b = appendBytesField(b, 9, []byte(f.LogIDNew))
	}
	return b
}

// UnmarshalPBFrame decodes standard Protobuf wire bytes into a PBFrame.
func UnmarshalPBFrame(data []byte) (*PBFrame, error) {
	f := &PBFrame{}
	i := 0
	for i < len(data) {
		tag, n := binary.Uvarint(data[i:])
		if n <= 0 {
			return nil, fmt.Errorf("invalid protobuf tag at offset %d", i)
		}
		i += n
		fieldNum := tag >> 3
		wireType := tag & 7

		switch wireType {
		case 0: // varint
			v, m := binary.Uvarint(data[i:])
			if m <= 0 {
				return nil, fmt.Errorf("invalid varint for field %d", fieldNum)
			}
			i += m
			switch fieldNum {
			case 1:
				f.SeqID = v
			case 2:
				f.LogID = v
			case 3:
				f.Service = int32(v)
			case 4:
				f.Method = int32(v)
			}
		case 2: // length-delimited
			l, m := binary.Uvarint(data[i:])
			if m <= 0 || i+m+int(l) > len(data) {
				return nil, fmt.Errorf("invalid length-delimited field %d", fieldNum)
			}
			i += m
			chunk := data[i : i+int(l)]
			i += int(l)
			switch fieldNum {
			case 5:
				h, err := unmarshalPBHeader(chunk)
				if err != nil {
					return nil, err
				}
				f.Headers = append(f.Headers, h)
			case 6:
				f.PayloadEncoding = string(chunk)
			case 7:
				f.PayloadType = string(chunk)
			case 8:
				cp := make([]byte, len(chunk))
				copy(cp, chunk)
				f.Payload = cp
			case 9:
				f.LogIDNew = string(chunk)
			}
		case 1: // 64-bit fixed (skip)
			if i+8 > len(data) {
				return nil, fmt.Errorf("truncated 64-bit field %d", fieldNum)
			}
			i += 8
		case 5: // 32-bit fixed (skip)
			if i+4 > len(data) {
				return nil, fmt.Errorf("truncated 32-bit field %d", fieldNum)
			}
			i += 4
		default:
			return nil, fmt.Errorf("unsupported wire type %d", wireType)
		}
	}
	return f, nil
}

func unmarshalPBHeader(data []byte) (PBHeader, error) {
	var h PBHeader
	i := 0
	for i < len(data) {
		tag, n := binary.Uvarint(data[i:])
		if n <= 0 {
			return h, fmt.Errorf("invalid header tag")
		}
		i += n
		fieldNum := tag >> 3
		wireType := tag & 7
		if wireType != 2 {
			return h, fmt.Errorf("unexpected header wire type %d", wireType)
		}
		l, m := binary.Uvarint(data[i:])
		if m <= 0 || i+m+int(l) > len(data) {
			return h, fmt.Errorf("invalid header length")
		}
		i += m
		val := string(data[i : i+int(l)])
		i += int(l)
		if fieldNum == 1 {
			h.Key = val
		} else if fieldNum == 2 {
			h.Value = val
		}
	}
	return h, nil
}

func appendVarintField(dst []byte, fieldNum uint64, val uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], (fieldNum<<3)|0)
	dst = append(dst, buf[:n]...)
	n = binary.PutUvarint(buf[:], val)
	dst = append(dst, buf[:n]...)
	return dst
}

func appendBytesField(dst []byte, fieldNum uint64, val []byte) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], (fieldNum<<3)|2)
	dst = append(dst, buf[:n]...)
	n = binary.PutUvarint(buf[:], uint64(len(val)))
	dst = append(dst, buf[:n]...)
	return append(dst, val...)
}

// --- Pure-Go RFC 6455 Minimal WebSocket Client ---

const (
	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA
)

type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
}

func dialWebSocket(ctx context.Context, rawURL string) (*wsConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}

	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if u.Scheme == "wss" {
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: u.Hostname()},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", host)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, err
	}

	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	secKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	reqStr := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, u.Host, secKey)
	if _, err := conn.Write([]byte(reqStr)); err != nil {
		_ = conn.Close()
		return nil, err
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket handshake read: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket handshake failed: HTTP %d", resp.StatusCode)
	}

	expectedAccept := computeWSAccept(secKey)
	if got := strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")); got != expectedAccept {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket invalid Sec-WebSocket-Accept")
	}

	return &wsConn{conn: conn, br: br}, nil
}

func computeWSAccept(secKey string) string {
	h := sha1.New()
	_, _ = h.Write([]byte(secKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func (c *wsConn) Close() error {
	return c.conn.Close()
}

func (c *wsConn) WriteFrame(opcode byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()

	var hdr []byte
	hdr = append(hdr, 0x80|opcode) // FIN=1
	n := len(payload)
	switch {
	case n <= 125:
		hdr = append(hdr, 0x80|byte(n)) // MASK=1
	case n <= 65535:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(n))
		hdr = append(hdr, 0x80|127)
		hdr = append(hdr, lenBuf[:]...)
	}

	var mask [4]byte
	_, _ = rand.Read(mask[:])
	hdr = append(hdr, mask[:]...)

	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}

	if _, err := c.conn.Write(hdr); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(masked); err != nil {
			return err
		}
	}
	return nil
}

func (c *wsConn) ReadMessage() (byte, []byte, error) {
	var (
		msgOpcode byte
		buf       []byte
	)
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.br, h[:]); err != nil {
			return 0, nil, err
		}
		fin := (h[0] & 0x80) != 0
		opcode := h[0] & 0x0F
		masked := (h[1] & 0x80) != 0
		plen := uint64(h[1] & 0x7F)

		switch plen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return 0, nil, err
			}
			plen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return 0, nil, err
			}
			plen = binary.BigEndian.Uint64(ext[:])
		}

		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return 0, nil, err
			}
		}

		if plen > 16<<20 {
			return 0, nil, fmt.Errorf("websocket frame too large: %d", plen)
		}
		payload := make([]byte, plen)
		if plen > 0 {
			if _, err := io.ReadFull(c.br, payload); err != nil {
				return 0, nil, err
			}
			if masked {
				for i := range payload {
					payload[i] ^= mask[i%4]
				}
			}
		}

		if opcode == wsOpPing {
			_ = c.WriteFrame(wsOpPong, payload)
			continue
		}
		if opcode == wsOpPong {
			continue
		}
		if opcode == wsOpClose {
			return wsOpClose, payload, io.EOF
		}

		if opcode != wsOpContinuation {
			msgOpcode = opcode
		}
		buf = append(buf, payload...)
		if fin {
			return msgOpcode, buf, nil
		}
	}
}
