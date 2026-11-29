package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// LongConnClient maintains a persistent outbound WebSocket connection to Feishu Open Platform.
// No public IP, domain, or reverse proxy is needed!
type LongConnClient struct {
	client *Client
	bot    *BotHandler

	fragMu sync.Mutex
	frags  map[string]*fragBuffer
}

type fragBuffer struct {
	sum     int
	parts   [][]byte
	got     int
	created time.Time
}

// NewLongConnClient creates a Feishu WebSocket Long Connection client.
func NewLongConnClient(client *Client, bot *BotHandler) *LongConnClient {
	return &LongConnClient{
		client: client,
		bot:    bot,
		frags:  make(map[string]*fragBuffer),
	}
}

type wsEndpointResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		URL          string `json:"URL"`
		ClientConfig struct {
			ReconnectCount    int `json:"ReconnectCount"`
			ReconnectInterval int `json:"ReconnectInterval"`
			PingInterval      int `json:"PingInterval"`
		} `json:"ClientConfig"`
	} `json:"data"`
}

// Start runs the Feishu long-connection loop with automatic reconnection until ctx is cancelled.
func (l *LongConnClient) Start(ctx context.Context) {
	if !l.client.AppEnabled() {
		return
	}
	log.Printf("[feishu/ws] 正在启动飞书长连接模式（无需公网域名/Webhook）...")

	backoff := 3 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		err := l.connectAndServe(ctx)
		if ctx.Err() != nil {
			return
		}
		log.Printf("[feishu/ws] 连接断开 (%v)，%v 后自动重连...", err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff += 3 * time.Second
		}
	}
}

func (l *LongConnClient) fetchEndpoint(ctx context.Context) (*wsEndpointResp, error) {
	body, _ := json.Marshal(map[string]string{
		"AppID":     l.client.cfg.AppID,
		"AppSecret": l.client.cfg.AppSecret,
	})
	endpoint := l.client.apiBase + "/callback/ws/endpoint"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("locale", "zh")

	resp, err := l.client.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request ws endpoint: %w", err)
	}
	defer resp.Body.Close()

	var out wsEndpointResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode ws endpoint response: %w", err)
	}
	if out.Code != 0 || out.Data.URL == "" {
		return nil, fmt.Errorf("feishu ws endpoint error %d: %s", out.Code, out.Msg)
	}
	return &out, nil
}

func (l *LongConnClient) connectAndServe(ctx context.Context) error {
	ep, err := l.fetchEndpoint(ctx)
	if err != nil {
		return err
	}

	wsURL := ep.Data.URL
	serviceID := parseServiceID(wsURL)
	pingSec := ep.Data.ClientConfig.PingInterval
	if pingSec <= 0 {
		pingSec = 120
	}

	conn, err := dialWebSocket(ctx, wsURL)
	if err != nil {
		return fmt.Errorf("dial ws: %w", err)
	}
	defer conn.Close()

	log.Printf("[feishu/ws] 飞书长连接已建立（service_id=%d，心跳=%ds）", serviceID, pingSec)

	done := make(chan struct{})
	defer close(done)

	// Close connection promptly on context cancellation.
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	// Send periodic pbbp2 ping frames.
	go func() {
		ticker := time.NewTicker(time.Duration(pingSec) * time.Second)
		defer ticker.Stop()
		sendPing := func() error {
			f := &PBFrame{
				Service: serviceID,
				Method:  0, // control
				Headers: []PBHeader{{Key: "type", Value: "ping"}},
			}
			return conn.WriteFrame(wsOpBinary, f.MarshalPB())
		}
		_ = sendPing()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := sendPing(); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	for {
		opcode, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if opcode != wsOpBinary {
			continue
		}
		frame, err := UnmarshalPBFrame(data)
		if err != nil {
			log.Printf("[feishu/ws] 解析帧失败: %v", err)
			continue
		}
		l.handleFrame(conn, frame)
	}
}

func (l *LongConnClient) handleFrame(conn *wsConn, frame *PBFrame) {
	// Control frames (method == 0): pong, etc.
	if frame.Method == 0 {
		return
	}

	// Data frames (method == 1)
	if frame.Method != 1 {
		return
	}

	frameType := frame.HeaderValue("type")
	if frameType != "event" {
		return
	}

	start := time.Now()
	payload := frame.Payload

	// Reassemble fragmented payloads if sum > 1.
	sum, _ := strconv.Atoi(frame.HeaderValue("sum"))
	seq, _ := strconv.Atoi(frame.HeaderValue("seq"))
	msgID := frame.HeaderValue("message_id")
	if sum > 1 && msgID != "" {
		assembled, complete := l.appendFragment(msgID, sum, seq, payload)
		if !complete {
			return
		}
		payload = assembled
	}

	// Dispatch event to shared BotHandler.
	l.bot.HandleRawEvent(payload)

	// Immediately ACK so Feishu does not redeliver.
	rtMs := strconv.FormatInt(time.Since(start).Milliseconds(), 10)
	ackHeaders := make([]PBHeader, len(frame.Headers), len(frame.Headers)+1)
	copy(ackHeaders, frame.Headers)
	ackHeaders = append(ackHeaders, PBHeader{Key: "biz_rt", Value: rtMs})

	ack := &PBFrame{
		SeqID:           frame.SeqID,
		LogID:           frame.LogID,
		Service:         frame.Service,
		Method:          1,
		Headers:         ackHeaders,
		PayloadEncoding: frame.PayloadEncoding,
		PayloadType:     frame.PayloadType,
		Payload:         []byte(`{"code":200}`),
		LogIDNew:        frame.LogIDNew,
	}
	if err := conn.WriteFrame(wsOpBinary, ack.MarshalPB()); err != nil {
		log.Printf("[feishu/ws] 发送事件 ACK 失败: %v", err)
	}
}

func (l *LongConnClient) appendFragment(msgID string, sum, seq int, part []byte) ([]byte, bool) {
	if seq < 0 || seq >= sum || sum > 100 {
		return nil, false
	}
	l.fragMu.Lock()
	defer l.fragMu.Unlock()

	now := time.Now()
	for k, fb := range l.frags {
		if now.Sub(fb.created) > 2*time.Minute {
			delete(l.frags, k)
		}
	}

	fb, ok := l.frags[msgID]
	if !ok {
		fb = &fragBuffer{sum: sum, parts: make([][]byte, sum), created: now}
		l.frags[msgID] = fb
	}
	if fb.parts[seq] == nil {
		cp := make([]byte, len(part))
		copy(cp, part)
		fb.parts[seq] = cp
		fb.got++
	}
	if fb.got < fb.sum {
		return nil, false
	}

	var out []byte
	for _, p := range fb.parts {
		out = append(out, p...)
	}
	delete(l.frags, msgID)
	return out, true
}

func parseServiceID(wsURL string) int32 {
	u, err := url.Parse(wsURL)
	if err != nil {
		return 0
	}
	id, _ := strconv.Atoi(u.Query().Get("service_id"))
	return int32(id)
}
