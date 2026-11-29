package feishu

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"clipkb/internal/config"
	"clipkb/internal/obsidian"
)

func TestPBFrameRoundTrip(t *testing.T) {
	orig := &PBFrame{
		SeqID:           42,
		LogID:           999999,
		Service:         1001,
		Method:          1,
		Headers:         []PBHeader{{Key: "type", Value: "event"}, {Key: "message_id", Value: "m1"}},
		PayloadEncoding: "utf-8",
		PayloadType:     "json",
		Payload:         []byte(`{"hello":"world"}`),
		LogIDNew:        "log-abc-123",
	}

	raw := orig.MarshalPB()
	got, err := UnmarshalPBFrame(raw)
	if err != nil {
		t.Fatalf("UnmarshalPBFrame: %v", err)
	}
	if got.SeqID != orig.SeqID || got.LogID != orig.LogID || got.Service != orig.Service || got.Method != orig.Method {
		t.Fatalf("scalar mismatch: got %+v want %+v", got, orig)
	}
	if got.HeaderValue("type") != "event" || got.HeaderValue("message_id") != "m1" {
		t.Fatalf("header mismatch: %+v", got.Headers)
	}
	if string(got.Payload) != string(orig.Payload) || got.LogIDNew != orig.LogIDNew {
		t.Fatalf("payload/logIDNew mismatch: got %q / %q", got.Payload, got.LogIDNew)
	}
}

func TestLongConnEndToEndMockServer(t *testing.T) {
	var (
		mu         sync.Mutex
		gotPing    bool
		gotAckCode bool
		gotReply   bool
	)

	var srvURL string
	mux := http.NewServeMux()

	mux.HandleFunc("/callback/ws/endpoint", func(w http.ResponseWriter, r *http.Request) {
		wsURL := "ws" + strings.TrimPrefix(srvURL, "http") + "/ws?service_id=777"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"URL": wsURL,
				"ClientConfig": map[string]any{
					"PingInterval": 60,
				},
			},
		})
	})

	mux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok_ws","expire":7200}`))
	})

	mux.HandleFunc("/open-apis/im/v1/messages/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotReply = true
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0}`))
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		secKey := r.Header.Get("Sec-WebSocket-Key")
		accept := computeWSAccept(secKey)
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()

		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()

		// 1. Read client's initial ping PBFrame
		data, err := readServerWSFrame(rw.Reader)
		if err != nil {
			return
		}
		pingFrame, err := UnmarshalPBFrame(data)
		if err == nil && pingFrame.Method == 0 && pingFrame.HeaderValue("type") == "ping" && pingFrame.Service == 777 {
			mu.Lock()
			gotPing = true
			mu.Unlock()
		}

		// 2. Push an inbound Feishu text message event frame to client
		eventJSON := `{"header":{"event_type":"im.message.receive_v1"},"event":{"sender":{"sender_type":"user"},"message":{"message_id":"om_ws_1","message_type":"text","content":"{\"text\":\"通过飞书长连接记下一条灵感\"}"}}}`
		evFrame := &PBFrame{
			SeqID:   10,
			LogID:   20,
			Service: 777,
			Method:  1,
			Headers: []PBHeader{{Key: "type", Value: "event"}, {Key: "message_id", Value: "om_ws_1"}},
			Payload: []byte(eventJSON),
		}
		_ = writeServerWSBinary(conn, evFrame.MarshalPB())

		// 3. Read client's ACK frame
		ackData, err := readServerWSFrame(rw.Reader)
		if err != nil {
			return
		}
		ackFrame, err := UnmarshalPBFrame(ackData)
		if err == nil && strings.Contains(string(ackFrame.Payload), `"code":200`) && ackFrame.HeaderValue("biz_rt") != "" {
			mu.Lock()
			gotAckCode = true
			mu.Unlock()
		}

		time.Sleep(150 * time.Millisecond)
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()
	srvURL = ts.URL

	vault, err := obsidian.NewVault(t.TempDir(), "00-Inbox", []string{"01-Tech"}, false)
	if err != nil {
		t.Fatal(err)
	}
	cli := NewClient(config.FeishuConfig{
		Domain:         ts.URL,
		AppID:          "cli_ws",
		AppSecret:      "sec_ws",
		LongConnection: true,
	})
	bot := NewBotHandler(cli, vault, nil)
	lc := NewLongConnClient(cli, bot)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go lc.Start(ctx)

	deadline := time.Now().Add(1800 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := gotPing && gotAckCode && gotReply
		mu.Unlock()
		if ok {
			notes, err := vault.ListInbox()
			if err != nil || len(notes) != 1 || !strings.Contains(notes[0].Content, "通过飞书长连接记下一条灵感") {
				t.Fatalf("expected note saved to Obsidian Inbox, got %+v (err=%v)", notes, err)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	mu.Lock()
	t.Fatalf("long-connection flow incomplete: gotPing=%v gotAck=%v gotReply=%v", gotPing, gotAckCode, gotReply)
	mu.Unlock()
}

func readServerWSFrame(br *bufio.Reader) ([]byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(br, h[:]); err != nil {
		return nil, err
	}
	masked := (h[1] & 0x80) != 0
	plen := uint64(h[1] & 0x7F)
	if plen == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		plen = uint64(binary.BigEndian.Uint16(ext[:]))
	} else if plen == 127 {
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		plen = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(br, mask[:]); err != nil {
			return nil, err
		}
	}
	payload := make([]byte, plen)
	if _, err := io.ReadFull(br, payload); err != nil {
		return nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return payload, nil
}

func writeServerWSBinary(w io.Writer, payload []byte) error {
	var hdr []byte
	hdr = append(hdr, 0x80|wsOpBinary)
	n := len(payload)
	if n <= 125 {
		hdr = append(hdr, byte(n))
	} else if n <= 65535 {
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	} else {
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		hdr = append(hdr, 127)
		hdr = append(hdr, ext[:]...)
	}
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}
