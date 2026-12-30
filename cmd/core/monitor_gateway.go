package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Optional adapter for a local Messenger Mosquitto without JWT support.
// The desktop never gets the local account. Only a fixed state subscription
// is forwarded to the existing broker. No messages are cached or published.
type monitorGateway struct {
	Topic, Username, Password, CA string
	address, host                 string
	key                           *rsa.PrivateKey
	roots                         *x509.CertPool
}

func startMonitorGateway(ctx context.Context, host string, owner *tailnetOwner, cfg *tls.Config) *monitorGateway {
	data, err := os.ReadFile("/run/messenger/host-monitor.json")
	if err != nil {
		return nil
	}
	g := &monitorGateway{roots: x509.NewCertPool()}
	u, err := url.Parse("https://" + host)
	if err != nil || u.Hostname() == "" || json.Unmarshal(data, g) != nil || g.Username == "" || g.Password == "" || !strings.HasSuffix(g.Topic, "/state") || strings.ContainsAny(g.Topic, "+#$\x00\r\n") || len(g.Topic) > 512 || !g.roots.AppendCertsFromPEM([]byte(g.CA)) {
		return nil
	}
	g.host = u.Hostname()
	g.address = "mqtts://" + net.JoinHostPort(g.host, "9444")
	g.key, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil
	}
	ln, err := listenTailnet(ctx, ":9444")
	if err != nil {
		return nil
	}
	context.AfterFunc(ctx, func() { ln.Close() })
	slots := make(chan struct{}, 32)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				go func() {
					defer func() { <-slots }()
					defer conn.Close()
					if !owner.allows(&http.Request{RemoteAddr: conn.RemoteAddr().String()}) {
						return
					}
					g.handle(ctx, tls.Server(conn, cfg), g.dial)
				}()
			default:
				conn.Close()
			}
		}
	}()
	return g
}

// Bound the MQTT frame before passing it to the packet decoder.
func readMonitorPacket(r io.Reader, typ byte) (packets.ControlPacket, error) {
	var header [3]byte
	if _, err := io.ReadFull(r, header[:2]); err != nil || header[0] != typ {
		return nil, io.ErrUnexpectedEOF
	}
	size := int(header[1])
	n := 2
	if size >= 128 {
		if _, err := io.ReadFull(r, header[2:]); err != nil || header[2] >= 64 {
			return nil, io.ErrUnexpectedEOF
		}
		n = 3
		size = size - 128 + int(header[2])*128
	}
	frame := make([]byte, n+size)
	copy(frame, header[:n])
	if _, err := io.ReadFull(r, frame[n:]); err != nil {
		return nil, err
	}
	return packets.ReadPacket(bytes.NewReader(frame))
}

func (g *monitorGateway) auth(c *packets.ConnectPacket) (time.Time, bool) {
	if c.Validate() != 0 || c.ProtocolVersion != 4 || !c.CleanSession || c.WillFlag || !c.UsernameFlag || !c.PasswordFlag || c.Username == "" {
		return time.Time{}, false
	}
	token, err := jwt.Parse(string(c.Password), func(*jwt.Token) (any, error) { return &g.key.PublicKey, nil }, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("wumode-monitor"), jwt.WithAudience(g.host), jwt.WithSubject(c.Username), jwt.WithExpirationRequired())
	if err != nil || !token.Valid {
		return time.Time{}, false
	}
	exp, err := token.Claims.GetExpirationTime()
	if err != nil || exp == nil {
		return time.Time{}, false
	}
	return exp.Time, true
}

func (g *monitorGateway) dial(ctx context.Context) (net.Conn, error) {
	dial := tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second}, Config: &tls.Config{RootCAs: g.roots, MinVersion: tls.VersionTLS12}}
	return dial.DialContext(ctx, "tcp", "127.0.0.1:8883")
}
func (g *monitorGateway) handle(ctx context.Context, client net.Conn, dial func(context.Context) (net.Conn, error)) {
	client.SetDeadline(time.Now().Add(10 * time.Second))
	packet, err := readMonitorPacket(client, 0x10)
	if err != nil {
		return
	}
	c := packet.(*packets.ConnectPacket)
	exp, ok := g.auth(c)
	if !ok {
		client.Write([]byte{32, 2, 0, 5})
		return
	}
	upstream, err := dial(ctx)
	if err != nil {
		return
	}
	defer upstream.Close()
	upstream.SetDeadline(time.Now().Add(8 * time.Second))
	c.ClientIdentifier = "wu-" + uuid.NewString()
	c.Username = g.Username
	c.Password = []byte(g.Password)
	c.Keepalive = 30
	if c.Write(upstream) != nil {
		return
	}
	var ack [4]byte
	if _, err := io.ReadFull(upstream, ack[:]); err != nil || ack != [4]byte{32, 2, 0, 0} {
		return
	}
	if _, err := client.Write(ack[:]); err != nil {
		return
	}
	packet, err = readMonitorPacket(client, 0x82)
	if err != nil {
		return
	}
	sub := packet.(*packets.SubscribePacket)
	if len(sub.Topics) != 1 || sub.Topics[0] != g.Topic || len(sub.Qoss) != 1 || sub.Qoss[0] > 1 || sub.MessageID == 0 {
		client.Write([]byte{144, 3, byte(sub.MessageID >> 8), byte(sub.MessageID), 128})
		return
	}
	if sub.Write(upstream) != nil {
		return
	}
	client.SetDeadline(exp)
	upstream.SetDeadline(exp)
	stop := context.AfterFunc(ctx, func() { client.Close(); upstream.Close() })
	defer stop()
	go func() { io.Copy(client, upstream); client.Close() }()
	for {
		var h [2]byte
		if _, err := io.ReadFull(client, h[:]); err != nil {
			return
		}
		switch h {
		case [2]byte{192, 0}:
			if _, err := upstream.Write(h[:]); err != nil {
				return
			}
		case [2]byte{64, 2}:
			var id [2]byte
			if _, err := io.ReadFull(client, id[:]); err != nil || binary.BigEndian.Uint16(id[:]) == 0 {
				return
			}
			if _, err := upstream.Write(append(h[:], id[:]...)); err != nil {
				return
			}
		default:
			return
		}
	}
}
